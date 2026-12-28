package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/hold"
)

type fakeDB struct{ err error }

func (db fakeDB) Ping(context.Context) error { return db.err }

func fakeCatalogue(c hold.Catalogue, err error) CatalogueReader {
	return func(context.Context) (hold.Catalogue, error) { return c, err }
}

func request(t *testing.T, h http.Handler, method, target string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, nil))
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("%s %s: Content-Type = %q", method, target, got)
	}
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func TestResponses(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	notReady := fakeCatalogue(hold.Catalogue{}, nil)
	tests := []struct {
		name, method, path string
		db                 fakeDB
		catalogue          CatalogueReader
		status             int
		body               string
	}{
		{"healthy", "GET", "/api/health", fakeDB{}, notReady, 200, `{"status":"ok"}`},
		{"database down", "GET", "/api/health", fakeDB{errors.New("password wrong for hub")}, notReady, 503, `{"error":"database_unavailable"}`},
		{"catalogue not ready", "GET", "/api/v1/holds", fakeDB{}, notReady, 503, `{"error":"catalogue_not_ready"}`},
		{"catalogue read error", "GET", "/api/v1/holds", fakeDB{}, fakeCatalogue(hold.Catalogue{}, errors.New("connection lost")), 500, `{"error":"internal_error"}`},
		{"unknown path", "GET", "/api/nothing", fakeDB{}, notReady, 404, `{"error":"not_found"}`},
		{"wrong method", "POST", "/api/health", fakeDB{}, notReady, 405, `{"error":"method_not_allowed"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := request(t, New(tt.db, tt.catalogue, Votes{}, Login{}, nil, quiet), tt.method, tt.path)
			if status != tt.status || body != tt.body {
				t.Errorf("got %d %s, want %d %s", status, body, tt.status, tt.body)
			}
		})
	}
}

func TestPanicBecomesError(t *testing.T) {
	h := recoverPanics(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("details that must stay in the log")
	}))
	status, body := request(t, h, "GET", "/")
	if status != 500 || body != `{"error":"internal_error"}` {
		t.Errorf("got %d %s", status, body)
	}
}

func TestLogHasNoPersonalData(t *testing.T) {
	var out bytes.Buffer
	h := New(fakeDB{}, fakeCatalogue(hold.Catalogue{}, nil), Votes{}, Login{}, nil, slog.New(slog.NewTextHandler(&out, nil)))
	request(t, h, "GET", "/api/nothing?code=secret-login-code") // httptest sends from 192.0.2.1

	line := out.String()
	if !strings.Contains(line, "path=/api/nothing") || !strings.Contains(line, "status=404") {
		t.Errorf("request is not logged: %q", line)
	}
	if strings.Contains(line, "secret-login-code") || strings.Contains(line, "192.0.2.1") {
		t.Errorf("log holds the query string or the visitor's address: %q", line)
	}
}
