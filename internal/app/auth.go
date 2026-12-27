package app

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Role string

const (
	viewer  Role = "viewer"  // read
	manager Role = "manager" // + change invoice status, export CSV
	admin   Role = "admin"   // + change people's roles
)

var rank = map[Role]int{viewer: 1, manager: 2, admin: 3}

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  Role   `json:"role"`
}

const (
	cookieName  = "session"
	sessionLife = 12 * time.Hour
	iterations  = 600_000
)

// hashPassword uses PBKDF2-SHA256 from the standard library.
func hashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, pw, salt, iterations, 32)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return enc.EncodeToString(salt) + "$" + enc.EncodeToString(key), nil
}

func checkPassword(hash, pw string) bool {
	s, k, ok := strings.Cut(hash, "$")
	salt, err1 := base64.RawStdEncoding.DecodeString(s)
	want, err2 := base64.RawStdEncoding.DecodeString(k)
	valid := ok && err1 == nil && err2 == nil && len(want) == 32
	// Do the work even with no usable hash, so that response time doesn't
	// reveal which email addresses exist.
	got, err := pbkdf2.Key(sha256.New, pw, salt, iterations, 32)
	return err == nil && valid && subtle.ConstantTimeCompare(got, want) == 1
}

// Only a hash of the session token is stored, so a leaked database
// doesn't contain usable sessions.
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	if len(in.Password) > 200 {
		fail(w, badRequest("That password is too long."))
		return
	}
	ip := a.clientIP(r)
	if !a.logins.take(ip) {
		fail(w, apiError{http.StatusTooManyRequests, "Too many sign-in attempts. Try again in 15 minutes."})
		return
	}
	select {
	case a.hashes <- struct{}{}:
		defer func() { <-a.hashes }()
	case <-r.Context().Done():
		return
	}

	var u User
	var hash string
	err := a.db.QueryRowContext(r.Context(),
		"SELECT id, name, email, role, password_hash FROM users WHERE email = ?",
		strings.ToLower(strings.TrimSpace(in.Email))).Scan(&u.ID, &u.Name, &u.Email, &u.Role, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		fail(w, err)
		return
	}
	if !checkPassword(hash, in.Password) {
		fail(w, apiError{http.StatusUnauthorized, "That email and password don't match."})
		return
	}
	a.logins.clear(ip)

	token := rand.Text()
	expires := time.Now().Add(sessionLife)
	if _, err := a.db.ExecContext(r.Context(),
		"INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)",
		tokenHash(token), u.ID, expires.Unix()); err != nil {
		fail(w, err)
		return
	}
	http.SetCookie(w, sessionCookie(r, token, int(sessionLife.Seconds())))
	writeJSON(w, http.StatusOK, u)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if _, err := a.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token_hash = ?", tokenHash(c.Value)); err != nil {
			fail(w, err)
			return
		}
	}
	http.SetCookie(w, sessionCookie(r, "", -1))
	w.WriteHeader(http.StatusNoContent)
}

func sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	}
}

type userKey struct{}

func currentUser(r *http.Request) User { return r.Context().Value(userKey{}).(User) }

// allow lets a request through only if the user's role is at least min.
// The role is read on every request, so a change applies at once.
func (a *App) allow(min Role, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			fail(w, errSignIn)
			return
		}
		var u User
		err = a.db.QueryRowContext(r.Context(), `SELECT u.id, u.name, u.email, u.role
			FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE s.token_hash = ? AND s.expires_at > ?`,
			tokenHash(c.Value), time.Now().Unix()).Scan(&u.ID, &u.Name, &u.Email, &u.Role)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			fail(w, errSignIn)
		case err != nil:
			fail(w, err)
		case rank[u.Role] < rank[min]:
			fail(w, errForbidden)
		default:
			next(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
		}
	}
}

func (a *App) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, currentUser(r))
}

func (a *App) clientIP(r *http.Request) string {
	if h := a.cfg.ClientIPHeader; h != "" {
		first, _, _ := strings.Cut(r.Header.Get(h), ",")
		if ip := net.ParseIP(strings.TrimSpace(first)); ip != nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limiter allows max attempts per key in each window. It lives in memory,
// which is enough for a single server.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	seen   map[string]*attempts
}

type attempts struct {
	n     int
	until time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, seen: map[string]*attempts{}}
}

func (l *limiter) take(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.seen) > 10_000 {
		for k, v := range l.seen {
			if now.After(v.until) {
				delete(l.seen, k)
			}
		}
	}
	v := l.seen[key]
	if v == nil || now.After(v.until) {
		v = &attempts{until: now.Add(l.window)}
		l.seen[key] = v
	}
	v.n++
	return v.n <= l.max
}

func (l *limiter) clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.seen, key)
}
