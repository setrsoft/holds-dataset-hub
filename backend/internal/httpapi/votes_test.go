package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/database"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/database/dbtest"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/hold"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/login"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/vote"
)

// newVoteAPI returns an API on a real database: holds 1-6, one known manufacturer and one hold
// type. The login handlers are always registered, with an empty provider map.
func newVoteAPI(t *testing.T) (http.Handler, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO hold (id, metadata) VALUES
		(1, '{}'), (2, '{}'), (3, '{}'), (4, '{}'), (5, '{}'), (6, '{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO manufacturer (name) VALUES ('Flathold')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO hold_type (name) VALUES ('jug')`); err != nil {
		t.Fatal(err)
	}
	loginStore := login.NewStore(pool, nil)
	loginHandlers := login.NewHandlers(loginStore, map[string]login.Provider{}, "http://localhost:5176", slog.New(slog.DiscardHandler))
	h := New(fakeDB{}, fakeCatalogue(hold.Catalogue{}, nil), Votes{
		Store:      vote.NewStore(pool),
		LoginStore: loginStore,
		Limiter:    vote.NewAddressLimiter(time.Now),
		PublicURL:  "http://localhost:5176",
	}, Login{Handlers: loginHandlers}, nil, slog.New(slog.DiscardHandler))
	return h, pool
}

func doRequest(t *testing.T, h http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, target, reader)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func bodyOf(rec *httptest.ResponseRecorder) string {
	return strings.TrimSpace(rec.Body.String())
}

// visitorCookie returns the visitor cookie of a response, for sending it back.
func visitorCookie(rec *httptest.ResponseRecorder) string {
	for _, c := range rec.Result().Cookies() {
		if c.Name == vote.CookieName {
			return c.Name + "=" + c.Value
		}
	}
	return ""
}

func TestVoteAPIErrors(t *testing.T) {
	h, _ := newVoteAPI(t)
	tests := []struct {
		name, method, target, body string
		status                     int
		want                       string
	}{
		{"no value", "PUT", "/api/holds/1/vote", `{}`, 400, `{"error":"invalid_vote"}`},
		{"unknown field", "PUT", "/api/holds/1/vote", `{"color":"red"}`, 400, `{"error":"invalid_vote"}`},
		{"not a string", "PUT", "/api/holds/1/vote", `{"manufacturer":5}`, 400, `{"error":"invalid_vote"}`},
		{"trailing data", "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"} {}`, 400, `{"error":"invalid_vote"}`},
		{"unknown hold", "PUT", "/api/holds/99/vote", `{"manufacturer":"Aix"}`, 404, `{"error":"not_found"}`},
		{"malformed id", "GET", "/api/holds/abc/votes", "", 404, `{"error":"not_found"}`},
		{"unknown hold GET", "GET", "/api/holds/99/votes", "", 404, `{"error":"not_found"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequest(t, h, tt.method, tt.target, tt.body, nil)
			if rec.Code != tt.status || bodyOf(rec) != tt.want {
				t.Errorf("got %d %s, want %d %s", rec.Code, bodyOf(rec), tt.status, tt.want)
			}
		})
	}
}

func TestVoteAPIRoundTrip(t *testing.T) {
	h, pool := newVoteAPI(t)

	// A first vote creates the visitor and sets the cookie.
	rec := doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"flathold","size":"M"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("first vote: %d %s", rec.Code, bodyOf(rec))
	}
	cookie := visitorCookie(rec)
	if cookie == "" {
		t.Fatal("no visitor cookie set")
	}
	var resp struct {
		Results struct {
			Manufacturer []vote.Count `json:"manufacturer"`
		} `json:"results"`
		Mine      *vote.Values `json:"mine"`
		VotesLeft *int         `json:"votes_left"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Mine == nil || resp.Mine.Manufacturer == nil || *resp.Mine.Manufacturer != "Flathold" {
		t.Errorf("mine = %+v, want the known spelling Flathold", resp.Mine)
	}
	if resp.VotesLeft == nil || *resp.VotesLeft != 4 {
		t.Errorf("votes left = %v, want 4", resp.VotesLeft)
	}
	if len(resp.Results.Manufacturer) != 1 || resp.Results.Manufacturer[0].Value != "Flathold" || resp.Results.Manufacturer[0].Votes != 1 {
		t.Errorf("results = %+v", resp.Results.Manufacturer)
	}
	// The cookie is not Secure on http.
	for _, c := range rec.Result().Cookies() {
		if c.Name == vote.CookieName && c.Secure {
			t.Error("cookie is Secure on http")
		}
	}

	// The GET with the cookie returns the own vote.
	rec = doRequest(t, h, "GET", "/api/holds/1/votes", "", map[string]string{"Cookie": cookie})
	if rec.Code != 200 {
		t.Fatalf("GET: %d %s", rec.Code, bodyOf(rec))
	}
	// A malformed or unknown cookie is treated as no cookie.
	unknown, err := vote.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"!!!!", unknown} {
		rec = doRequest(t, h, "GET", "/api/holds/1/votes", "", map[string]string{"Cookie": vote.CookieName + "=" + value})
		if rec.Code != 200 {
			t.Fatalf("GET with cookie %q: %d %s", value, rec.Code, bodyOf(rec))
		}
		var got struct {
			Mine *vote.Values `json:"mine"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Mine != nil {
			t.Errorf("mine = %+v, want nil for cookie %q", got.Mine, value)
		}
	}

	// Changing the vote keeps one vote on the hold.
	rec = doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"}`, map[string]string{"Cookie": cookie})
	if rec.Code != 200 {
		t.Fatalf("change: %d %s", rec.Code, bodyOf(rec))
	}
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM vote WHERE hold_id = 1`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("got %d votes on hold 1, want 1", count)
	}
}

func TestVoteAPILimitOfFive(t *testing.T) {
	h, _ := newVoteAPI(t)
	cookie := ""
	for id := 1; id <= 5; id++ {
		rec := doRequest(t, h, "PUT", fmt.Sprintf("/api/holds/%d/vote", id), `{"manufacturer":"Aix"}`, map[string]string{"Cookie": cookie})
		if rec.Code != 200 {
			t.Fatalf("hold %d: %d %s", id, rec.Code, bodyOf(rec))
		}
		if c := visitorCookie(rec); c != "" {
			cookie = c
		}
	}
	rec := doRequest(t, h, "PUT", "/api/holds/6/vote", `{"manufacturer":"Aix"}`, map[string]string{"Cookie": cookie})
	if rec.Code != 403 || bodyOf(rec) != `{"error":"login_required"}` {
		t.Errorf("6th hold: got %d %s, want 403 login_required", rec.Code, bodyOf(rec))
	}
	// Changing one of the 5 stays possible.
	rec = doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Flathold"}`, map[string]string{"Cookie": cookie})
	if rec.Code != 200 {
		t.Errorf("change: got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestVoteAPITooManyVisitors(t *testing.T) {
	h, _ := newVoteAPI(t)
	headers := map[string]string{"X-Real-IP": "203.0.113.7"}
	for i := 0; i < 20; i++ {
		rec := doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"}`, headers)
		if rec.Code != 200 {
			t.Fatalf("visitor %d: %d %s", i+1, rec.Code, bodyOf(rec))
		}
	}
	rec := doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"}`, headers)
	if rec.Code != 429 || bodyOf(rec) != `{"error":"too_many_visitors"}` {
		t.Errorf("21st visitor: got %d %s, want 429 too_many_visitors", rec.Code, bodyOf(rec))
	}
	// Another address is not affected.
	rec = doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"}`, map[string]string{"X-Real-IP": "203.0.113.8"})
	if rec.Code != 200 {
		t.Errorf("other address: got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestVoteAPICrossOrigin(t *testing.T) {
	h, _ := newVoteAPI(t)
	// A cross-site request is refused with a JSON 403.
	rec := doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"}`, map[string]string{
		"Sec-Fetch-Site": "cross-site",
		"Origin":         "https://evil.example",
	})
	if rec.Code != 403 || bodyOf(rec) != `{"error":"cross_origin"}` {
		t.Errorf("cross-site: got %d %s, want 403 cross_origin", rec.Code, bodyOf(rec))
	}
	// Without Sec-Fetch-Site, a foreign Origin is refused too.
	rec = doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"}`, map[string]string{
		"Origin": "https://evil.example",
	})
	if rec.Code != 403 || bodyOf(rec) != `{"error":"cross_origin"}` {
		t.Errorf("foreign origin: got %d %s, want 403 cross_origin", rec.Code, bodyOf(rec))
	}
	// The website itself may write (in development it is on another port than the API).
	rec = doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"}`, map[string]string{
		"Origin": "http://localhost:5176",
	})
	if rec.Code != 200 {
		t.Errorf("trusted origin: got %d %s, want 200", rec.Code, bodyOf(rec))
	}
	// Safe methods are always allowed.
	rec = doRequest(t, h, "GET", "/api/holds/1/votes", "", map[string]string{
		"Sec-Fetch-Site": "cross-site",
		"Origin":         "https://evil.example",
	})
	if rec.Code == 403 {
		t.Errorf("GET refused: %d %s", rec.Code, bodyOf(rec))
	}
}

func TestVoteAPILogHasNoPersonalData(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO hold (id, metadata) VALUES (1, '{}')`); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	loginStore := login.NewStore(pool, nil)
	loginHandlers := login.NewHandlers(loginStore, map[string]login.Provider{}, "http://localhost:5176", slog.New(slog.DiscardHandler))
	h := New(fakeDB{}, fakeCatalogue(hold.Catalogue{}, nil), Votes{
		Store:      vote.NewStore(pool),
		LoginStore: loginStore,
		Limiter:    vote.NewAddressLimiter(time.Now),
		PublicURL:  "http://localhost:5176",
	}, Login{Handlers: loginHandlers}, nil, slog.New(slog.NewTextHandler(&out, nil)))

	token, err := vote.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	rec := doRequest(t, h, "PUT", "/api/holds/1/vote", `{"manufacturer":"Aix"}`, map[string]string{
		"X-Real-IP": "203.0.113.7",
		"Cookie":    vote.CookieName + "=" + token,
	})
	if rec.Code != 200 {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
	line := out.String()
	if !strings.Contains(line, "path=/api/holds/1/vote") {
		t.Errorf("request is not logged: %q", line)
	}
	if strings.Contains(line, "203.0.113.7") || strings.Contains(line, token) {
		t.Errorf("log holds the visitor's address or cookie: %q", line)
	}
}

func TestLoginEndpointsAlwaysRegistered(t *testing.T) {
	h, _ := newVoteAPI(t)
	// /api/me and /api/logout exist even with no provider configured.
	rec := doRequest(t, h, "GET", "/api/me", "", nil)
	if rec.Code != 200 {
		t.Errorf("GET /api/me: got %d, want 200", rec.Code)
	}
	var me struct {
		Account *struct {
			Name string `json:"name"`
		} `json:"account"`
		Logins []string `json:"logins"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me.Account != nil {
		t.Errorf("account = %+v, want null", me.Account)
	}
	if len(me.Logins) != 0 {
		t.Errorf("logins = %v, want []", me.Logins)
	}
	rec = doRequest(t, h, "POST", "/api/logout", "", nil)
	if rec.Code != 204 {
		t.Errorf("POST /api/logout: got %d, want 204", rec.Code)
	}
	// /api/login/{provider} returns 404 when the provider is not configured.
	rec = doRequest(t, h, "GET", "/api/login/huggingface", "", nil)
	if rec.Code != 404 {
		t.Errorf("GET /api/login/huggingface: got %d, want 404", rec.Code)
	}
}
