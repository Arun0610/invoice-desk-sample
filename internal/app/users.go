package app

import (
	"net/http"
	"strconv"
)

func (a *App) listUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), "SELECT id, name, email, role FROM users ORDER BY id")
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Role); err != nil {
			fail(w, err)
			return
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) setUserRole(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, errNotFound)
		return
	}
	var in struct{ Role Role }
	if err := readJSON(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	if rank[in.Role] == 0 {
		fail(w, badRequest("Unknown role."))
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, err)
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(r.Context(), "UPDATE users SET role = ? WHERE id = ?", in.Role, id)
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, errNotFound)
		return
	}
	var admins int
	var u User
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM users WHERE role = 'admin'").Scan(&admins); err != nil {
		fail(w, err)
		return
	}
	if admins == 0 {
		fail(w, apiError{http.StatusConflict, "At least one person must stay an admin."})
		return
	}
	if err := tx.QueryRowContext(r.Context(), "SELECT id, name, email, role FROM users WHERE id = ?", id).
		Scan(&u.ID, &u.Name, &u.Email, &u.Role); err != nil {
		fail(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}
