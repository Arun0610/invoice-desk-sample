package app

import (
	"context"
	"fmt"
	"log"
	"math/rand/v2"
	"time"
)

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	email TEXT NOT NULL UNIQUE,
	role TEXT NOT NULL CHECK (role IN ('viewer','manager','admin')),
	password_hash TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS invoices (
	id INTEGER PRIMARY KEY,
	number TEXT NOT NULL UNIQUE,
	customer TEXT NOT NULL,
	plan TEXT NOT NULL CHECK (plan IN ('Starter','Team','Business')),
	status TEXT NOT NULL CHECK (status IN ('paid','open','overdue','refunded')),
	amount_cents INTEGER NOT NULL,
	issued_on TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS invoices_issued_idx ON invoices (issued_on, id);
`

// SamplePassword is public on purpose: it opens the three demo accounts,
// and is printed on the sign-in page.
const SamplePassword = "sample-only"

// ResetEvery undoes visitors' changes on a schedule, because anyone can sign
// in to the public demo as an admin.
func (a *App) ResetEvery(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := a.Reset(ctx); err != nil {
				log.Printf("reset: %v", err)
			}
		}
	}
}

// Reset puts the sample data back. People who are signed in stay signed in.
func (a *App) Reset(ctx context.Context) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var users int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
		return err
	}
	hash := ""
	if users == 0 {
		if hash, err = hashPassword(SamplePassword); err != nil {
			return err
		}
	}
	for i, u := range []User{
		{Name: "Meera Nair", Email: "admin@example.com", Role: admin},
		{Name: "Tomás Reyes", Email: "manager@example.com", Role: manager},
		{Name: "Ruth Adler", Email: "viewer@example.com", Role: viewer},
		{Name: "Kofi Mensah", Email: "kofi@example.com", Role: manager},
		{Name: "Lena Vogt", Email: "lena@example.com", Role: viewer},
	} {
		h := hash
		if i >= 3 {
			h = "" // listed on the People page only, can't sign in
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, name, email, role, password_hash) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET role = excluded.role`, i+1, u.Name, u.Email, u.Role, h); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", time.Now().Unix()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM invoices"); err != nil {
		return err
	}
	ins, err := tx.PrepareContext(ctx, "INSERT INTO invoices ("+columns+") VALUES (?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer ins.Close()
	for _, v := range sampleInvoices(time.Now().UTC()) {
		if _, err := ins.ExecContext(ctx, v.ID, v.Number, v.Customer, v.Plan, v.Status, v.AmountCents, v.IssuedOn); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// sampleInvoices bills invented companies monthly for the 18 months up to
// now. The random seed is fixed, so the same day always gives the same data.
func sampleInvoices(now time.Time) []Invoice {
	rnd := rand.New(rand.NewPCG(7, 11))
	first := []string{"Alder", "Birch", "Cobalt", "Dune", "Ember", "Fjord", "Garnet", "Harbour", "Indigo", "Juniper", "Kestrel", "Lumen", "Maple", "Nimbus", "Orchard", "Pebble", "Quarry", "Rowan", "Saffron", "Tundra"}
	second := []string{"Bakery", "Clinic", "Cycles", "Freight", "Studio"}
	price := map[string]int64{"Starter": 2900, "Team": 9900, "Business": 34900}

	type customer struct {
		name, plan string
		seats      int64
		start, day int
	}
	var customers []customer
	for i := range len(first) * len(second) {
		c := customer{name: "Sample " + first[i%len(first)] + " " + second[i/len(first)], seats: 1 + rnd.Int64N(6), day: 1 + rnd.IntN(28)}
		switch p := rnd.Float64(); {
		case p < 0.5:
			c.plan = "Starter"
		case p < 0.85:
			c.plan = "Team"
		default:
			c.plan = "Business"
		}
		if i%5 > 1 {
			c.start = rnd.IntN(18) // joined later, so the chart grows
		}
		customers = append(customers, c)
	}

	start := time.Date(now.Year(), now.Month()-17, 1, 0, 0, 0, 0, time.UTC)
	var out []Invoice
	for m := range 18 {
		month := start.AddDate(0, m, 0)
		for _, c := range customers {
			roll := rnd.Float64()
			issued := month.AddDate(0, 0, c.day-1)
			if m < c.start || issued.After(now) {
				continue
			}
			age := now.Sub(issued).Hours() / 24
			status := "paid"
			switch {
			case age < 30 && roll < 0.55:
				status = "open"
			case age >= 30 && age < 120 && roll < 0.10:
				status = "overdue"
			case roll > 0.98:
				status = "refunded"
			}
			id := int64(len(out) + 1)
			out = append(out, Invoice{id, fmt.Sprintf("INV-%05d", id), c.name, c.plan, status, price[c.plan] * c.seats, issued.Format(time.DateOnly)})
		}
	}
	return out
}
