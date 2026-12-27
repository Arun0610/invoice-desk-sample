# Invoice Desk

> **Sample project, not client work.** All companies, people and amounts are invented.

A small SaaS dashboard for invoices, with a Vue 3 front end and a Go API that ship as one binary.

**Live demo:** not deployed yet

![The invoices page: filters, totals, a monthly chart and the invoice table](docs/dashboard.png)

## What it does

| | Viewer | Manager | Admin |
|---|:-:|:-:|:-:|
| Browse, search, filter and sort invoices | ✓ | ✓ | ✓ |
| See totals and the monthly chart | ✓ | ✓ | ✓ |
| Change an invoice's status | | ✓ | ✓ |
| Export CSV | | ✓ | ✓ |
| Change people's roles | | | ✓ |

The sign-in page has a button for each role. The accounts are `viewer@example.com`, `manager@example.com` and `admin@example.com`, all with the password `sample-only`. The sample data resets every hour.

## Run it

You need Go 1.25 or later, a C compiler (for SQLite) and Node 22.

```sh
npm --prefix web ci
npm --prefix web run build
go run .                    # http://localhost:8080
```

To work on the front end with live reload, keep `go run .` running and start `npm --prefix web run dev`.

With Docker: `docker build -t invoice-desk . && docker run -p 8080:8080 invoice-desk`

Run the tests with `go test ./...`.

## Deploy it

`render.yaml` sets up a free web service on [Render](https://render.com):

1. Push this folder to a GitHub repository.
2. In Render, choose **New > Blueprint** and pick the repository.
3. Put the address it gives you under "Live demo" above.

Free services on Render sleep after 15 minutes without visitors, and the next visit takes about a minute to load. They also lose local files on restart, which is fine here because the app recreates its sample data.

| Variable | Default | Purpose |
|---|---|---|
| `PORT` | `8080` | Port to listen on |
| `DB_PATH` | `sample.db` | SQLite file |
| `CLIENT_IP_HEADER` | empty | Proxy header holding the visitor's address, for the sign-in limit. Set it only behind a proxy that controls the header. |

## Design choices

- **The server enforces roles.** The page hides what you can't use, but every API route checks the role itself, on every request. A role change applies at once.
- **One filter function feeds the table, chart and CSV.** They can't disagree, and a test checks that they don't.
- **Filters live in the address.** You can reload, bookmark or share a filtered view.
- **Sessions are server-side.** The cookie is `HttpOnly` and `SameSite=Lax`, and the database stores only a hash of the token. Requests that would change data are rejected if they come from another site.
- **CSV cells can't run as formulas.** Text starting with `=`, `+`, `-` or `@` gets a leading quote mark.
- **SQLite keeps the demo free and simple.** I would use PostgreSQL for a real product with several servers.

## What a real product would still need

Sign-up and password reset, separate data for each customer organisation, an audit log, and a sign-in limit shared between servers.

## Layout

```
main.go                 starts the server
internal/app/           API, sign-in, roles, data, tests
web/src/                Vue app
Dockerfile, render.yaml deployment
```
