package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/hold"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/vote"
)

func publicTestAPI() http.Handler {
	return New(fakeDB{}, fakeCatalogue(hold.Catalogue{
		Holds: []hold.Hold{
			{ID: 1, Values: vote.Values{Manufacturer: new("Flathold"), Type: new("jug")}, NeedsAttention: true},
			{ID: 2, Values: vote.Values{Type: new("Jug")}, Votes: vote.Results{Size: []vote.Count{{Value: "M", Votes: 2}}}},
			{ID: 12, NeedsAttention: true},
		},
		Manufacturers: []string{"Flathold"},
		Types:         []string{"jug"},
	}, nil), Votes{}, Login{}, nil, slog.New(slog.DiscardHandler))
}

func TestListHolds(t *testing.T) {
	h := publicTestAPI()
	for query, want := range map[string]struct {
		ids   []int64
		total int
	}{
		"":                                 {[]int64{1, 2, 12}, 3},
		"?needs_attention=true":            {[]int64{1, 12}, 2},
		"?needs_attention=false":           {[]int64{2}, 1},
		"?type=JUG":                        {[]int64{1, 2}, 2},
		"?type=jug&manufacturer=flathold":  {[]int64{1}, 1},
		"?manufacturer=nobody":             {[]int64{}, 0},
		"?limit=1&offset=1":                {[]int64{2}, 3},
		"?limit=9223372036854775807":       {[]int64{1, 2, 12}, 3},
		"?offset=50":                       {[]int64{}, 3},
		"?needs_attention=true&limit=1":    {[]int64{1}, 2},
		"?something_unknown=is+not+read":   {[]int64{1, 2, 12}, 3},
		"?offset=2&limit=5&type=&unknown=": {[]int64{12}, 3},
	} {
		status, body := request(t, h, "GET", "/api/v1/holds"+query)
		var got struct {
			Total int
			Holds []struct{ ID int64 }
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil || got.Holds == nil {
			t.Fatalf("%s: %d %s", query, status, body)
		}
		ids := []int64{}
		for _, h := range got.Holds {
			ids = append(ids, h.ID)
		}
		if !slices.Equal(ids, want.ids) || got.Total != want.total {
			t.Errorf("%s: got %v of %d, want %v of %d", query, ids, got.Total, want.ids, want.total)
		}
	}
	for _, query := range []string{"needs_attention=yes", "limit=0", "limit=-1", "limit=x", "offset=-1", "limit=99999999999999999999"} {
		if status, body := request(t, h, "GET", "/api/v1/holds?"+query); status != 400 || body != `{"error":"invalid_query"}` {
			t.Errorf("%s: got %d %s", query, status, body)
		}
	}
}

func TestPublicAPI(t *testing.T) {
	h := publicTestAPI()
	for path, want := range map[string]string{
		"/api/v1/manufacturers": `{"manufacturers":["Flathold"]}`,
		"/api/v1/types":         `{"types":["jug"]}`,
		"/api/v1/stats":         `{"holds":3,"needs_attention":2,"votes":2}`,
		"/api/v1/holds/3":       `{"error":"not_found"}`,
		"/api/v1/holds/x":       `{"error":"not_found"}`,
		"/api/v1/nothing":       `{"error":"not_found"}`,
	} {
		if _, body := request(t, h, "GET", path); body != want {
			t.Errorf("%s: got %s, want %s", path, body, want)
		}
	}
	// The number and the name of the folder both work.
	for _, id := range []string{"12", "0000000012"} {
		_, body := request(t, h, "GET", "/api/v1/holds/"+id)
		var got struct{ ID int64 }
		if err := json.Unmarshal([]byte(body), &got); err != nil || got.ID != 12 {
			t.Errorf("hold %s: got %s", id, body)
		}
	}
}

// Other websites can read the public API, but nothing that belongs to a person.
func TestOtherWebsites(t *testing.T) {
	h := publicTestAPI()
	for _, tt := range []struct {
		method, path string
		status       int
		origin       string
	}{
		{"GET", "/api/v1/holds", 200, "*"},
		{"GET", "/api/v1/holds/3", 404, "*"},
		{"OPTIONS", "/api/v1/holds", 204, "*"},
		{"POST", "/api/v1/holds", 403, ""},
		{"GET", "/api/health", 200, ""},
	} {
		req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, nil)
		req.Header.Set("Origin", "https://example.com")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); rec.Code != tt.status || got != tt.origin {
			t.Errorf("%s %s: got %d and %q, want %d and %q", tt.method, tt.path, rec.Code, got, tt.status, tt.origin)
		}
		if rec.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Errorf("%s allows credentials", tt.path)
		}
	}
}
