// Package app is the HTTP API, the data layer and the static file server.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Config struct {
	DBPath string
	// ClientIPHeader names the header the host's proxy puts the visitor's
	// address in. Leave it empty when nothing sits in front of the app.
	ClientIPHeader string
	Static         fs.FS
}

type App struct {
	cfg    Config
	db     *sql.DB
	logins *limiter
	hashes chan struct{} // caps password checks running at once
}

func New(ctx context.Context, cfg Config) (*App, error) {
	db, err := sql.Open("sqlite3", "file:"+cfg.DBPath+"?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=1&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, err
	}
	a := &App{cfg: cfg, db: db, logins: newLimiter(10, 15*time.Minute), hashes: make(chan struct{}, 2)}
	if err := a.Reset(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

func (a *App) Close() error { return a.db.Close() }

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := a.db.PingContext(r.Context()); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/login", a.login)
	mux.HandleFunc("POST /api/logout", a.logout)
	mux.HandleFunc("GET /api/me", a.allow(viewer, a.me))
	mux.HandleFunc("GET /api/invoices", a.allow(viewer, a.listInvoices))
	mux.HandleFunc("GET /api/summary", a.allow(viewer, a.summary))
	mux.HandleFunc("GET /api/invoices.csv", a.allow(manager, a.exportCSV))
	mux.HandleFunc("PATCH /api/invoices/{id}", a.allow(manager, a.setInvoiceStatus))
	mux.HandleFunc("GET /api/users", a.allow(admin, a.listUsers))
	mux.HandleFunc("PATCH /api/users/{id}", a.allow(admin, a.setUserRole))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, errNotFound) })
	mux.HandleFunc("/", a.static)

	// Rejects state-changing requests that come from another site (CSRF).
	return secureHeaders(http.NewCrossOriginProtection().Handler(mux))
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// static serves the built app. Unknown paths get index.html so that a page
// address like /people still works after a refresh.
func (a *App) static(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if info, err := fs.Stat(a.cfg.Static, name); name == "" || err != nil || info.IsDir() {
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		name = "index.html"
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // hashed names
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if name == "index.html" {
		page, err := fs.ReadFile(a.cfg.Static, name)
		if err != nil {
			http.Error(w, "The web app isn't built yet. Run: npm --prefix web run build", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
		return
	}
	http.ServeFileFS(w, r, a.cfg.Static, name)
}

// apiError is an error whose text is safe to show to the user.
type apiError struct {
	code int
	msg  string
}

func (e apiError) Error() string { return e.msg }

var (
	errNotFound  = apiError{http.StatusNotFound, "Not found."}
	errSignIn    = apiError{http.StatusUnauthorized, "Sign in to continue."}
	errForbidden = apiError{http.StatusForbidden, "Your role doesn't allow this."}
)

func badRequest(msg string) error { return apiError{http.StatusBadRequest, msg} }

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, err error) {
	var e apiError
	if !errors.As(err, &e) {
		if !errors.Is(err, context.Canceled) {
			log.Print(err)
		}
		e = apiError{http.StatusInternalServerError, "Something failed on the server. Try again."}
	}
	writeJSON(w, e.code, map[string]string{"error": e.msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(dst); err != nil {
		return badRequest("The request body isn't valid JSON.")
	}
	return nil
}
