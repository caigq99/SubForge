# SubForge

SubForge is a single-binary subscription manager and converter written in Go,
with an embedded Vue 3 administration UI. It imports text subscriptions, builds
ordered collections, runs a versioned four-operator pipeline, and publishes
compatible Clash YAML and V2rayN Base64 outputs from the same node snapshot.
Share links are revocable; management APIs require an administrator session and
CSRF protection.

## Build and run

Requirements for a source build are Go (version from `go.mod`), Node.js 22+, and
npm. Build the frontend first so its production assets are embedded in the Go
binary:

```sh
npm ci --prefix web
npm --prefix web run build
go build -o bin/subforge ./cmd/subforge
```

On the first startup, set `SUBFORGE_ADMIN_PASSWORD` to a password of at least
eight characters. The application hashes it with Argon2id and stores only the
hash. This value is used only when the database has no administrator; it does
not replace a password on an existing database. Keep it out of shell history
and process listings where possible, for example by supplying it through a
secrets manager. The variable is not logged.

```sh
export SUBFORGE_ADMIN_PASSWORD='replace-with-a-private-password'
export SUBFORGE_DATA_DIR='./data'
export SUBFORGE_LISTEN='127.0.0.1:8080'
./bin/subforge
```

Configuration environment variables:

| Variable | Default | Purpose |
| --- | --- | --- |
| `SUBFORGE_LISTEN` | `:8080` | HTTP listen address (`host:port`) |
| `PORT` | unset | Port fallback when `SUBFORGE_LISTEN` is unset |
| `SUBFORGE_DATA_DIR` | `./data` | Directory containing the SQLite database |
| `SUBFORGE_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |
| `SUBFORGE_BASE_PATH` | unset | Optional URL base path |
| `SUBFORGE_COOKIE_SECURE` | `true` | Secure session-cookie flag; disable only for local HTTP development |
| `SUBFORGE_ADMIN_PASSWORD` | unset | First-start administrator password; required for a new database |

The database is created and migrated on startup. With an existing database, the
bootstrap password is ignored and the configured administrator remains
unchanged. Open the server URL in a browser to use the embedded UI.

## Development and acceptance

```sh
go test ./...
go vet ./...
npm --prefix web test
npm --prefix web run build
npm --prefix web run test:e2e
```

Run the complete local acceptance sequence with:

```sh
./scripts/acceptance.sh
```

It runs `go vet ./...`, `go test ./...` (including all checked-in golden
compatibility comparisons), frontend unit tests, the production asset build,
all Playwright E2E projects (including a pinned public synthetic remote fixture), and the performance gate. It prints a pass/fail
summary and benchmark measurements and exits nonzero if any suite fails. The
benchmark thresholds are cold start P95 <= 500 ms, idle RSS <= 80 MiB, 1000-node
collection build P95 <= 1 s, snapshot-hit P95 <= 100 ms, and 20-concurrent
request P95 <= 250 ms with zero errors. GitHub Actions runs this acceptance gate (`.github/workflows/ci.yml`) and the
performance benchmark (`.github/workflows/perf.yml`, two CPU workers) on
every push to `main`. Run the same gate locally with `./scripts/acceptance.sh`;
local measurements
include the detected host/container limits and may not be directly comparable.

## License

SubForge is licensed under the GNU Affero General Public License, version 3.0
(AGPL-3.0). See [`LICENSE`](LICENSE) for the license text and [`NOTICE.md`](NOTICE.md)
for project provenance and third-party dependency notices.
