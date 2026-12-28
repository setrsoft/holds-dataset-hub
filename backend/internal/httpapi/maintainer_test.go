package httpapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/database"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/database/dbtest"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/hold"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/identify"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/login"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/vote"
)

// newMaintainerAPI returns the API and the cookies of three logged-in people, by account name.
func newMaintainerAPI(t *testing.T) (http.Handler, map[string]string) {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO hold (id, metadata) VALUES (1, '{"id":1,"manufacturer":"Flathold","type":"jug"}');
		INSERT INTO hold_type (name) VALUES ('jug');
		INSERT INTO vote (hold_id, manufacturer, imported) VALUES (1, 'Insult', true);
		INSERT INTO account (name) VALUES ('maintainer'), ('other'), ('google');
		INSERT INTO account_login (provider, subject, account_id) VALUES
			('huggingface', 'maintainer-id', 1), ('huggingface', 'other-id', 2), ('google', 'maintainer-id', 3)`); err != nil {
		t.Fatal(err)
	}
	cookies := map[string]string{}
	for i, name := range []string{"maintainer", "other", "google"} {
		token, err := vote.NewToken()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO session (token_hash, account_id, expires_at)
			VALUES ($1, $2, now() + interval '1 day')`, vote.HashToken(token), i+1); err != nil {
			t.Fatal(err)
		}
		cookies[name] = login.SessionCookieName + "=" + token
	}
	quiet := slog.New(slog.DiscardHandler)
	loginStore := login.NewStore(pool, []string{"maintainer-id"})
	return New(fakeDB{}, fakeCatalogue(hold.Catalogue{}, nil), Votes{
		Store: vote.NewStore(pool), LoginStore: loginStore, Limiter: vote.NewAddressLimiter(time.Now),
	}, Login{Handlers: login.NewHandlers(loginStore, nil, "http://localhost:5176", quiet)}, identify.NewStore(pool), quiet), cookies
}

func requestAs(t *testing.T, h http.Handler, cookie, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Cookie", cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func TestMaintainersOnly(t *testing.T) {
	h, cookies := newMaintainerAPI(t)
	for _, cookie := range []string{"", vote.CookieName + "=x", login.SessionCookieName + "=x", cookies["other"], cookies["google"]} {
		for _, endpoint := range [][3]string{
			{"GET", "/api/maintainer/holds", ""},
			{"PUT", "/api/maintainer/holds/1", `{"type":"jug"}`},
			{"PUT", "/api/maintainer/hidden-answers", `{"field":"model","value":"x","hidden":true}`},
		} {
			if status, body := requestAs(t, h, cookie, endpoint[0], endpoint[1], endpoint[2]); status != 403 || body != `{"error":"maintainer_required"}` {
				t.Errorf("%s with cookie %q: got %d %s", endpoint[1], cookie, status, body)
			}
		}
	}
	for name, want := range map[string]string{"maintainer": "true", "other": "false", "google": "false"} {
		if _, body := requestAs(t, h, cookies[name], "GET", "/api/me", ""); body != `{"account":{"is_maintainer":`+want+`,"name":"`+name+`"},"logins":[]}` {
			t.Errorf("me of %s: %s", name, body)
		}
	}
}

func TestMaintainerAPI(t *testing.T) {
	h, cookies := newMaintainerAPI(t)
	const results = `"results":{"manufacturer":[{"value":"Insult","votes":1,"hidden":true}],"model":[],"type":[],"size":[]}`
	for _, step := range []struct {
		method, path, body string
		status             int
		want               string
	}{
		{"PUT", "/api/maintainer/hidden-answers", `{"field":"manufacturer","value":" INSULT ","hidden":true}`, 204, ``},
		{"GET", "/api/maintainer/holds", ``, 200, `{"holds":[{"id":1,"values":{"manufacturer":"Flathold","model":null,"type":"jug","size":null},` + results + `,"has_new_answers":false,"is_confirmed":false,"is_published":true}]}`},
		{"GET", "/api/holds/1/votes", ``, 200, `{"results":{"manufacturer":[],"model":[],"type":[],"size":[]},"mine":null,"votes_left":null}`},
		{"PUT", "/api/maintainer/holds/1", `{"manufacturer":"ArtLine","model":null,"type":"jug","size":null}`, 200, `{"id":1,"values":{"manufacturer":"ArtLine","model":null,"type":"jug","size":null},` + results + `,"has_new_answers":false,"is_confirmed":true,"is_published":false}`},
		{"PUT", "/api/maintainer/holds/2", `{}`, 404, `{"error":"not_found"}`},
		{"PUT", "/api/maintainer/holds/x", `{}`, 404, `{"error":"not_found"}`},
		{"PUT", "/api/maintainer/holds/1", `{"type":"nonsense"}`, 400, `{"error":"invalid_request"}`},
		{"PUT", "/api/maintainer/holds/1", `{"color":"red"}`, 400, `{"error":"invalid_request"}`},
		{"PUT", "/api/maintainer/hidden-answers", `{"field":"color","value":"red","hidden":true}`, 400, `{"error":"invalid_request"}`},
		{"PUT", "/api/maintainer/hidden-answers", `{"field":"model","value":" ","hidden":true}`, 400, `{"error":"invalid_request"}`},
	} {
		if status, body := requestAs(t, h, cookies["maintainer"], step.method, step.path, step.body); status != step.status || body != step.want {
			t.Errorf("%s %s %s:\n got %d %s\nwant %d %s", step.method, step.path, step.body, status, body, step.status, step.want)
		}
	}
}
