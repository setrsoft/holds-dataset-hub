package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/hold"
)

// CatalogueReader reads all holds. It is a function value so tests can fake it without a database.
type CatalogueReader func(ctx context.Context) (hold.Catalogue, error)

// publicAPI is the API for everyone, described in docs/api.md. The website uses it too.
func publicAPI(read CatalogueReader, log *slog.Logger) func(chi.Router) {
	// get answers with what a handler makes of the catalogue, or with an error code.
	get := func(answer func(r *http.Request, c hold.Catalogue) (body any, status int, code string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			c, err := read(ctx)
			if err != nil {
				log.ErrorContext(ctx, "cannot read the catalogue", "error", err)
				writeError(w, http.StatusInternalServerError, "internal_error")
				return
			}
			if len(c.Holds) == 0 {
				writeError(w, http.StatusServiceUnavailable, "catalogue_not_ready")
				return
			}
			body, status, code := answer(r, c)
			if code != "" {
				writeError(w, status, code)
				return
			}
			writeJSON(w, http.StatusOK, body)
		}
	}
	return func(r chi.Router) {
		r.Use(allowAllWebsites)
		r.Get("/holds", get(listHolds))
		r.Get("/holds/{id}", get(oneHold))
		r.Get("/manufacturers", get(func(_ *http.Request, c hold.Catalogue) (any, int, string) {
			return map[string]any{"manufacturers": c.Manufacturers}, 0, ""
		}))
		r.Get("/types", get(func(_ *http.Request, c hold.Catalogue) (any, int, string) {
			return map[string]any{"types": c.Types}, 0, ""
		}))
		r.Get("/stats", get(stats))
	}
}

// allowAllWebsites lets the pages of other websites read the answers. Without Access-Control-Allow-Credentials the
// browser hides answers to requests with cookies, and these answers are the same for everybody anyway.
func allowAllWebsites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET")
			w.Header().Set("Access-Control-Allow-Headers", "*")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func listHolds(r *http.Request, c hold.Catalogue) (any, int, string) {
	filter, ok := parseHoldFilter(r.URL.Query())
	if !ok {
		return nil, http.StatusBadRequest, "invalid_query"
	}
	matching := []hold.Hold{}
	for _, h := range c.Holds {
		if filter.matches(h) {
			matching = append(matching, h)
		}
	}
	total := len(matching)
	matching = matching[min(filter.offset, total):]
	if filter.limit > 0 {
		matching = matching[:min(filter.limit, len(matching))]
	}
	return map[string]any{"total": total, "holds": matching}, 0, ""
}

type holdFilter struct {
	needsAttention     *bool
	manufacturer, kind string
	limit, offset      int // limit 0 means all
}

func parseHoldFilter(query url.Values) (holdFilter, bool) {
	f := holdFilter{manufacturer: query.Get("manufacturer"), kind: query.Get("type")}
	switch query.Get("needs_attention") {
	case "":
	case "true":
		f.needsAttention = new(true)
	case "false":
		f.needsAttention = new(false)
	default:
		return f, false
	}
	var err error
	if raw := query.Get("limit"); raw != "" {
		if f.limit, err = strconv.Atoi(raw); err != nil || f.limit < 1 {
			return f, false
		}
	}
	if raw := query.Get("offset"); raw != "" {
		if f.offset, err = strconv.Atoi(raw); err != nil || f.offset < 0 {
			return f, false
		}
	}
	return f, true
}

func (f holdFilter) matches(h hold.Hold) bool {
	return (f.needsAttention == nil || *f.needsAttention == h.NeedsAttention) &&
		matchesText(f.manufacturer, h.Manufacturer) && matchesText(f.kind, h.Type)
}

func matchesText(want string, value *string) bool {
	return want == "" || value != nil && strings.EqualFold(want, *value)
}

func oneHold(r *http.Request, c hold.Catalogue) (any, int, string) {
	if id, ok := pathHoldID(r); ok {
		for _, h := range c.Holds {
			if h.ID == id {
				return h, 0, ""
			}
		}
	}
	return nil, http.StatusNotFound, "not_found"
}

func stats(_ *http.Request, c hold.Catalogue) (any, int, string) {
	needAttention, votes := 0, 0
	for _, h := range c.Holds {
		votes += h.VoteCount()
		if h.NeedsAttention {
			needAttention++
		}
	}
	return map[string]int{"holds": len(c.Holds), "needs_attention": needAttention, "votes": votes}, 0, ""
}
