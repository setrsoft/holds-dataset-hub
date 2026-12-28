// Package httpapi is the HTTP API under /api.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/identify"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/login"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/vote"
)

const (
	healthPath     = "/api/health"
	publicPath     = "/api/v1"
	votesPath      = "/api/holds/{id}/votes"
	votePath       = "/api/holds/{id}/vote"
	mePath         = "/api/me"
	logoutPath     = "/api/logout"
	loginPath      = "/api/login/{provider}"
	callbackPath   = "/api/login/{provider}/callback"
	maintainerPath = "/api/maintainer"
	maxBodyBytes   = 1 << 20
)

// Database is what the API needs from the database.
type Database interface {
	Ping(ctx context.Context) error
}

// Votes configures the voting endpoints.
type Votes struct {
	Store      *vote.Store
	LoginStore *login.Store
	Limiter    *vote.AddressLimiter
	// PublicURL is the address of the website. It is the one origin allowed to write from
	// another origin, and https makes the visitor cookie Secure.
	PublicURL string
}

// Login configures the login endpoints.
type Login struct {
	Handlers *login.Handlers
}

// New returns the handler for all API requests.
func New(db Database, readCatalogue CatalogueReader, votes Votes, loginCfg Login, identifications *identify.Store, log *slog.Logger) http.Handler {
	// Writing requests from another origin are refused, unless it is the website itself. This
	// matters in development, where the website is on another port than the API.
	protection := http.NewCrossOriginProtection()
	if votes.PublicURL != "" {
		// PUBLIC_URL is validated by the config package, so this cannot fail.
		_ = protection.AddTrustedOrigin(votes.PublicURL)
	}
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "cross_origin")
	}))

	r := chi.NewRouter()
	r.Use(logRequests(log), recoverPanics(log), middleware.RequestSize(maxBodyBytes))
	r.Use(func(next http.Handler) http.Handler { return protection.Handler(next) })
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
	})
	r.Get(healthPath, health(db, log))
	r.Route(publicPath, publicAPI(readCatalogue, log))
	r.Get(votesPath, getVotes(votes, log))
	r.Put(votePath, putVote(votes, log))
	// The login endpoints are always registered. When no provider is configured, Start and
	// Callback answer 404 and Me returns an empty logins list.
	h := loginCfg.Handlers
	r.Get(mePath, h.Me)
	r.Post(logoutPath, h.Logout)
	r.Get(loginPath, h.Start)
	r.Get(callbackPath, h.Callback)

	r.Route(maintainerPath, func(r chi.Router) {
		r.Use(maintainerOnly(votes.LoginStore, log))
		r.Get("/holds", maintainerHolds(identifications, log))
		r.Put("/holds/{id}", confirmHold(identifications, log))
		r.Put("/hidden-answers", hideAnswer(identifications, log))
	})
	return r
}

func health(db Database, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			log.ErrorContext(ctx, "database does not answer", "error", err)
			writeError(w, http.StatusServiceUnavailable, "database_unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

func getVotes(votes Votes, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		holdID, ok := pathHoldID(r)
		if !ok {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		voter, err := requestVoter(ctx, votes, r)
		if err != nil {
			log.ErrorContext(ctx, "cannot find the voter", "error", err)
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		resp, err := votes.Store.HoldState(ctx, holdID, voter)
		if err != nil {
			writeVoteError(ctx, w, err, log)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

func putVote(votes Votes, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		holdID, ok := pathHoldID(r)
		if !ok {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		values, err := parseBody[vote.Values](r)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_vote")
			return
		}
		voter, err := requestVoter(ctx, votes, r)
		if err != nil {
			log.ErrorContext(ctx, "cannot find the voter", "error", err)
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		var token string
		var tokenHash []byte
		if voter.ID == 0 {
			// A new visitor. One address creates at most 20 visitors a day; the limit is kept
			// in memory only. An account has no limit.
			if err := votes.Limiter.Allow(vote.AddressKey(vote.ClientAddress(r))); err != nil {
				writeVoteError(ctx, w, err, log)
				return
			}
			token, err = vote.NewToken()
			if err != nil {
				log.ErrorContext(ctx, "cannot create a visitor token", "error", err)
				writeError(w, http.StatusInternalServerError, "internal_error")
				return
			}
			tokenHash = vote.HashToken(token)
		}
		resp, err := votes.Store.Cast(ctx, holdID, voter, tokenHash, values)
		if err != nil {
			writeVoteError(ctx, w, err, log)
			return
		}
		if token != "" {
			// The cookie is set only when the first vote is saved.
			vote.WriteCookie(w, token, strings.HasPrefix(votes.PublicURL, "https://"))
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// requestVoter returns who casts the vote: the account of the session cookie when there is a
// valid one, otherwise the visitor of the visitor cookie. A missing, malformed or unknown cookie
// is treated as no cookie.
func requestVoter(ctx context.Context, votes Votes, r *http.Request) (vote.Voter, error) {
	if votes.LoginStore != nil {
		if hash, ok := login.ReadSessionToken(r); ok {
			accountID, _, found, err := votes.LoginStore.AccountBySession(ctx, hash)
			if err != nil {
				return vote.Voter{}, err
			}
			if found {
				return vote.Voter{ID: accountID, IsAccount: true}, nil
			}
		}
	}
	hash, ok := vote.ReadToken(r)
	if !ok {
		return vote.Voter{}, nil
	}
	id, found, err := votes.Store.VisitorByHash(ctx, hash)
	if err != nil {
		return vote.Voter{}, err
	}
	if !found {
		return vote.Voter{}, nil
	}
	return vote.Voter{ID: id}, nil
}

// pathHoldID reads the hold id of the path. A malformed id is not found.
func pathHoldID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// parseBody decodes a JSON body. Unknown fields are refused.
func parseBody[T any](r *http.Request) (T, error) {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var body T
	if err := dec.Decode(&body); err != nil {
		return body, err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return body, errors.New("trailing data after the body")
	}
	return body, nil
}

func writeVoteError(ctx context.Context, w http.ResponseWriter, err error, log *slog.Logger) {
	switch {
	case errors.Is(err, vote.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_vote")
	case errors.Is(err, vote.ErrLoginRequired):
		writeError(w, http.StatusForbidden, "login_required")
	case errors.Is(err, vote.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, vote.ErrTooMany):
		writeError(w, http.StatusTooManyRequests, "too_many_visitors")
	default:
		log.ErrorContext(ctx, "cannot save the vote", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error")
	}
}

// logRequests writes one line per request. It leaves out the visitor's address and the query string:
// they are personal data or may hold secrets such as login codes.
func logRequests(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			level := slog.LevelInfo
			if r.URL.Path == healthPath && status == http.StatusOK {
				level = slog.LevelDebug // Docker asks every few seconds
			}
			log.Log(r.Context(), level, "request",
				"method", r.Method, "path", r.URL.Path, "status", status, "duration", time.Since(start))
		})
	}
}

func recoverPanics(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				switch v := recover(); v {
				case nil:
				case http.ErrAbortHandler:
					panic(v) // the documented way to drop a connection
				default:
					log.ErrorContext(r.Context(), "panic", "value", v, "path", r.URL.Path)
					writeError(w, http.StatusInternalServerError, "internal_error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // fails only when the visitor is gone
}
