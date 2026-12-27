package app

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func newTestApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	a, err := New(t.Context(), Config{
		DBPath: filepath.Join(t.TempDir(), "test.db"),
		Static: fstest.MapFS{"index.html": {Data: []byte("<title>app</title>")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a, a.Handler()
}

func call(h http.Handler, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func signIn(t *testing.T, h http.Handler, who string) *http.Cookie {
	t.Helper()
	w := call(h, "POST", "/api/login", `{"email":"`+who+`@example.com","password":"`+SamplePassword+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("login %s: %d %s", who, w.Code, w.Body)
	}
	return w.Result().Cookies()[0]
}

func TestRolesAreEnforcedByTheServer(t *testing.T) {
	_, h := newTestApp(t)
	cookies := map[string]*http.Cookie{"nobody": nil}
	for _, who := range []string{"viewer", "manager", "admin"} {
		cookies[who] = signIn(t, h, who)
	}
	for _, c := range []struct {
		method, path, body string
		want               map[string]int
	}{
		{"GET", "/api/invoices", "", map[string]int{"nobody": 401, "viewer": 200, "manager": 200, "admin": 200}},
		{"GET", "/api/summary", "", map[string]int{"nobody": 401, "viewer": 200, "manager": 200, "admin": 200}},
		{"GET", "/api/invoices.csv", "", map[string]int{"nobody": 401, "viewer": 403, "manager": 200, "admin": 200}},
		{"PATCH", "/api/invoices/1", `{"status":"open"}`, map[string]int{"nobody": 401, "viewer": 403, "manager": 200, "admin": 200}},
		{"GET", "/api/users", "", map[string]int{"nobody": 401, "viewer": 403, "manager": 403, "admin": 200}},
		{"PATCH", "/api/users/5", `{"role":"manager"}`, map[string]int{"nobody": 401, "viewer": 403, "manager": 403, "admin": 200}},
	} {
		for who, want := range c.want {
			if got := call(h, c.method, c.path, c.body, cookies[who]).Code; got != want {
				t.Errorf("%s %s as %s: got %d, want %d", c.method, c.path, who, got, want)
			}
		}
	}
}

func TestLoginFailures(t *testing.T) {
	_, h := newTestApp(t)
	for _, body := range []string{
		`{"email":"admin@example.com","password":"wrong"}`,
		`{"email":"kofi@example.com","password":""}`,
		`{"email":"nobody@example.com","password":"x"}`,
	} {
		if w := call(h, "POST", "/api/login", body, nil); w.Code != 401 {
			t.Errorf("%s: got %d", body, w.Code)
		}
	}
	last := 0
	for range 8 {
		last = call(h, "POST", "/api/login", `{"email":"x","password":"x"}`, nil).Code
	}
	if last != 429 {
		t.Errorf("11th attempt: got %d, want 429", last)
	}
}

func TestSignOutEndsTheSession(t *testing.T) {
	_, h := newTestApp(t)
	c := signIn(t, h, "viewer")
	call(h, "POST", "/api/logout", "", c)
	if got := call(h, "GET", "/api/me", "", c).Code; got != 401 {
		t.Errorf("got %d, want 401", got)
	}
}

func TestCrossSiteWritesAreBlocked(t *testing.T) {
	_, h := newTestApp(t)
	r := httptest.NewRequest("PATCH", "/api/invoices/1", strings.NewReader(`{"status":"paid"}`))
	r.AddCookie(signIn(t, h, "admin"))
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Errorf("got %d, want 403", w.Code)
	}
}

// The table, chart and export must agree for the same filters.
func TestTableChartAndExportAgree(t *testing.T) {
	a, h := newTestApp(t)
	if _, err := a.db.Exec(`UPDATE invoices SET customer = '=HYPERLINK("x"), é' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	c := signIn(t, h, "manager")
	for _, q := range []string{"", "status=overdue", "plan=Team&q=juniper", "q=HYPERLINK", "q=%25", "from=2020-01-01&to=2020-01-31"} {
		var list struct{ Total int }
		var sum struct{ Totals map[string]int64 }
		_ = json.Unmarshal(call(h, "GET", "/api/invoices?"+q, "", c).Body.Bytes(), &list)
		_ = json.Unmarshal(call(h, "GET", "/api/summary?"+q, "", c).Body.Bytes(), &sum)
		var want, got int64
		for _, v := range sum.Totals {
			want += v
		}
		body, _ := io.ReadAll(call(h, "GET", "/api/invoices.csv?"+q, "", c).Body)
		recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(body), "\ufeff"))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs[1:] {
			var cents int64
			for _, d := range strings.ReplaceAll(r[4], ".", "") {
				cents = cents*10 + int64(d-'0')
			}
			got += cents
			if strings.HasPrefix(r[1], "=") {
				t.Errorf("formula not escaped: %q", r[1])
			}
		}
		if len(recs)-1 != list.Total || got != want {
			t.Errorf("%q: table %d rows, csv %d rows; chart %d, csv %d", q, list.Total, len(recs)-1, want, got)
		}
	}
	for _, q := range []string{"status=x", "plan=x", "from=x"} {
		if got := call(h, "GET", "/api/invoices?"+q, "", c).Code; got != 400 {
			t.Errorf("%s: got %d, want 400", q, got)
		}
	}
}

func TestLastAdminCannotBeRemoved(t *testing.T) {
	_, h := newTestApp(t)
	c := signIn(t, h, "admin")
	if got := call(h, "PATCH", "/api/users/1", `{"role":"viewer"}`, c).Code; got != 409 {
		t.Errorf("got %d, want 409", got)
	}
	if got := call(h, "GET", "/api/users", "", c).Code; got != 200 {
		t.Errorf("admin lost access: %d", got)
	}
}

func TestResetRestoresSampleData(t *testing.T) {
	a, h := newTestApp(t)
	c := signIn(t, h, "admin")
	call(h, "PATCH", "/api/users/3", `{"role":"admin"}`, c)
	if _, err := a.db.Exec("DELETE FROM invoices WHERE id > 5"); err != nil {
		t.Fatal(err)
	}
	if err := a.Reset(t.Context()); err != nil {
		t.Fatal(err)
	}
	var role string
	var n int
	_ = a.db.QueryRow("SELECT role FROM users WHERE id = 3").Scan(&role)
	_ = a.db.QueryRow("SELECT count(*) FROM invoices").Scan(&n)
	if role != "viewer" || n != len(sampleInvoices(time.Now().UTC())) {
		t.Errorf("role %s, %d invoices", role, n)
	}
	if got := call(h, "GET", "/api/me", "", c).Code; got != 200 {
		t.Errorf("reset signed people out: %d", got)
	}
}

func TestPageAddressesServeTheApp(t *testing.T) {
	_, h := newTestApp(t)
	for path, want := range map[string]int{"/": 200, "/people": 200, "/index.html": 200, "/assets/gone.js": 404, "/api/nope": 404} {
		if got := call(h, "GET", path, "", nil).Code; got != want {
			t.Errorf("%s: got %d, want %d", path, got, want)
		}
	}
}
