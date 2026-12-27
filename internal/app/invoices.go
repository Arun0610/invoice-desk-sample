package app

import (
	"encoding/csv"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	statuses = []string{"paid", "open", "overdue", "refunded"}
	plans    = []string{"Starter", "Team", "Business"}
)

type Invoice struct {
	ID          int64  `json:"id"`
	Number      string `json:"number"`
	Customer    string `json:"customer"`
	Plan        string `json:"plan"`
	Status      string `json:"status"`
	AmountCents int64  `json:"amount_cents"`
	IssuedOn    string `json:"issued_on"` // YYYY-MM-DD
}

const columns = "id, number, customer, plan, status, amount_cents, issued_on"

// where turns the filters in the query string into SQL. The table, the chart
// and the CSV export all use it, so they always agree.
func where(q url.Values) (string, []any, error) {
	conds, args := []string{"1 = 1"}, []any{}
	add := func(cond string, v ...any) {
		conds = append(conds, cond)
		args = append(args, v...)
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v) + "%"
		add(`(customer LIKE ? ESCAPE '\' OR number LIKE ? ESCAPE '\')`, like, like)
	}
	if v := q.Get("status"); v != "" {
		if !slices.Contains(statuses, v) {
			return "", nil, badRequest("Unknown status.")
		}
		add("status = ?", v)
	}
	if v := q.Get("plan"); v != "" {
		if !slices.Contains(plans, v) {
			return "", nil, badRequest("Unknown plan.")
		}
		add("plan = ?", v)
	}
	for param, cond := range map[string]string{"from": "issued_on >= ?", "to": "issued_on <= ?"} {
		if v := q.Get(param); v != "" {
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				return "", nil, badRequest("Dates must look like 2026-01-31.")
			}
			add(cond, v)
		}
	}
	return strings.Join(conds, " AND "), args, nil
}

// orderBy maps the sort key to a fixed column, so user input never reaches
// the SQL text. The id keeps the order stable between pages.
func orderBy(q url.Values) string {
	col, ok := map[string]string{
		"number": "number", "customer": "customer COLLATE NOCASE", "plan": "plan",
		"status": "status", "amount": "amount_cents", "issued": "issued_on",
	}[q.Get("sort")]
	if !ok {
		return "issued_on DESC, id DESC"
	}
	dir := "ASC"
	if q.Get("dir") == "desc" {
		dir = "DESC"
	}
	return fmt.Sprintf("%s %s, id %s", col, dir, dir)
}

const perPage = 25

func (a *App) listInvoices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cond, args, err := where(q)
	if err != nil {
		fail(w, err)
		return
	}
	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 || page > 1_000_000 {
		page = 1
	}
	out := struct {
		Rows    []Invoice `json:"rows"`
		Total   int       `json:"total"`
		Page    int       `json:"page"`
		PerPage int       `json:"per_page"`
	}{Rows: []Invoice{}, Page: page, PerPage: perPage}

	if err := a.db.QueryRowContext(r.Context(), "SELECT count(*) FROM invoices WHERE "+cond, args...).Scan(&out.Total); err != nil {
		fail(w, err)
		return
	}
	rows, err := a.db.QueryContext(r.Context(), fmt.Sprintf("SELECT %s FROM invoices WHERE %s ORDER BY %s LIMIT %d OFFSET %d",
		columns, cond, orderBy(q), perPage, (page-1)*perPage), args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var v Invoice
		if err := rows.Scan(&v.ID, &v.Number, &v.Customer, &v.Plan, &v.Status, &v.AmountCents, &v.IssuedOn); err != nil {
			fail(w, err)
			return
		}
		out.Rows = append(out.Rows, v)
	}
	if err := rows.Err(); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type Month struct {
	Month string           `json:"month"` // YYYY-MM
	Plans map[string]int64 `json:"plans"` // cents
}

func (a *App) summary(w http.ResponseWriter, r *http.Request) {
	cond, args, err := where(r.URL.Query())
	if err != nil {
		fail(w, err)
		return
	}
	out := struct {
		Totals map[string]int64 `json:"totals"` // status -> cents
		Months []Month          `json:"months"`
	}{map[string]int64{}, []Month{}}
	for _, s := range statuses {
		out.Totals[s] = 0
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT substr(issued_on, 1, 7), plan, status, sum(amount_cents)
		FROM invoices WHERE `+cond+` GROUP BY 1, 2, 3 ORDER BY 1`, args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var month, plan, status string
		var cents int64
		if err := rows.Scan(&month, &plan, &status, &cents); err != nil {
			fail(w, err)
			return
		}
		out.Totals[status] += cents
		// Fill months without invoices, so the time axis has no gaps.
		for len(out.Months) == 0 || out.Months[len(out.Months)-1].Month < month {
			next := month
			if n := len(out.Months); n > 0 {
				t, err := time.Parse("2006-01", out.Months[n-1].Month)
				if err != nil {
					fail(w, err)
					return
				}
				next = t.AddDate(0, 1, 0).Format("2006-01")
			}
			out.Months = append(out.Months, Month{next, map[string]int64{}})
		}
		out.Months[len(out.Months)-1].Plans[plan] += cents
	}
	if err := rows.Err(); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) setInvoiceStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, errNotFound)
		return
	}
	var in struct{ Status string }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	if !slices.Contains(statuses, in.Status) {
		fail(w, badRequest("Unknown status."))
		return
	}
	var v Invoice
	res, err := a.db.ExecContext(r.Context(), "UPDATE invoices SET status = ? WHERE id = ?", in.Status, id)
	if err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			err = errNotFound
		}
	}
	if err == nil {
		err = a.db.QueryRowContext(r.Context(), "SELECT "+columns+" FROM invoices WHERE id = ?", id).
			Scan(&v.ID, &v.Number, &v.Customer, &v.Plan, &v.Status, &v.AmountCents, &v.IssuedOn)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// exportCSV streams every row that matches the filters, not only one page.
func (a *App) exportCSV(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cond, args, err := where(q)
	if err != nil {
		fail(w, err)
		return
	}
	rows, err := a.db.QueryContext(r.Context(), fmt.Sprintf("SELECT %s FROM invoices WHERE %s ORDER BY %s", columns, cond, orderBy(q)), args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="invoices-`+time.Now().UTC().Format(time.DateOnly)+`.csv"`)
	_, _ = w.Write([]byte("\ufeff")) // lets Excel read accented names correctly
	out := csv.NewWriter(w)
	_ = out.Write([]string{"Invoice", "Customer", "Plan", "Status", "Amount (USD)", "Issued"})
	for rows.Next() {
		var v Invoice
		if err = rows.Scan(&v.ID, &v.Number, &v.Customer, &v.Plan, &v.Status, &v.AmountCents, &v.IssuedOn); err != nil {
			break
		}
		_ = out.Write([]string{safeCell(v.Number), safeCell(v.Customer), v.Plan, v.Status,
			fmt.Sprintf("%d.%02d", v.AmountCents/100, v.AmountCents%100), v.IssuedOn})
	}
	if err == nil {
		err = rows.Err()
	}
	out.Flush()
	if err != nil && r.Context().Err() == nil {
		log.Print(err)
		// The headers are gone, so break the connection. A cut-off file
		// must not look like a finished download.
		panic(http.ErrAbortHandler)
	}
}

// safeCell stops spreadsheet programs from running a cell as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
