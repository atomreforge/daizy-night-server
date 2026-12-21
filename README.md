# Daizy Night

**daizy-night-server** is the backend server for online acitivities of ATOM Reforge Community.

The project name **_Daizy Night_** is a homophone of **_The Hazy Night_**.

> Note: the server is at an early stage; the API surface is still evolving. See the repository tags / releases for the current version. The complete API specification lives in [docs/api.v1.md](docs/api.v1.md).

## Tech Stack

- [Go](https://go.dev) 1.26
- [Echo](https://echo.labstack.com) v5 — HTTP framework
- [GORM](https://gorm.io) + SQLite — ORM and storage; the `mattn/go-sqlite3` driver requires CGO
- [confx](https://github.com/atomreforge/confx) (viper-based) — configuration loading
- [argon2id](https://github.com/alexedwards/argon2id) — password hashing
- [golang-jwt v5](https://github.com/golang-jwt/jwt) + [echo-jwt v5](https://github.com/labstack/echo-jwt) — JWT signing and verification
- `crypto/ed25519` — key pairs for JWTs and registercodes

## Repo

- **Server** (this repository) <https://github.com/atomreforge/daizy-night-server>
- **Android App** <https://github.com/atomreforge/nilset>
- **CLI test client** <https://github.com/Syerain/dnappcli>

## Structure

```
cmd/                     entry point & server assembly
config.example.yaml     configuration template
docs/                    API specification (api.v1.md)
internal/
  abstract/interface/    provider contracts (crypto, db, repo, service)
  api/v1/                request / response DTOs (user, public user & notification)
  config/                config struct & loader (confx)
  consts/                roles, register/login ways, domains, levels, log expressions
  crypto/                Ed25519, JWT & registercode providers
  dbware/                GORM connection & repositories
  errs/                  centralized error system
  handler/               HTTP handlers (thin layer)
  middleware/            injector, rate limiter, JWT auth, role control, domain marking
  model/                 GORM models & shared DTOs (NotificationDTO conversions live in model/markdown.go)
  router/                Echo route wiring
  service/               business logic
  utils/                 hash, hex, logger, rand, trace
etc/                     internal notes
i18n/                    localized README files
```

## Quick Start

### 1. Prerequisites

- Go 1.26 or later
- A C toolchain (`gcc` or `clang`); the SQLite driver `mattn/go-sqlite3` requires CGO

### 2. Get the code

```bash
git clone https://github.com/atomreforge/daizy-night-server.git
cd daizy-night-server
```

### 3. Configure


```bash
cp config.example.yaml config.yaml
```

The `security` section is **required**; the server refuses to start if any key is missing. All keys are hex-encoded Ed25519 keys:

| Key | Purpose |
| --- | --- |
| `registercodeEnckey` / `registercodeDeckey` | Sign / verify registercodes |
| `passwordEnckey` / `passwordDeckey` | Reserved password-layer keys (required by validation, currently unused at runtime) |
| `jwtAccessTokenEnckey` / `jwtAccessTokenDeckey` | Sign / verify access tokens |
| `jwtRefreshTokenEnckey` / `jwtRefreshTokenDeckey` | Sign / verify refresh tokens |


**TLS** — `config.example.yaml` enables HTTPS (`security.tlsEnabled: true`) and expects `cert.pem` / `key.pem` (paths from `tlsCertFile` / `tlsKeyFile`). For local development either provide a certificate:

```bash
openssl req -x509 -newkey rsa:2048 -nodes -keyout key.pem -out cert.pem \
  -days 365 -subj "/CN=localhost" -addext "subjectAltName=IP:127.0.0.1"
```

or set `security.tlsEnabled: false` to serve plain HTTP.

> **Test profile** — if a `config.test.yaml` exists next to the working directory or the executable, it takes precedence over `config.yaml`. This is intended for local development.

### 4. Run

```bash
go mod tidy
go run ./cmd/main.go
```

By default the server listens on `127.0.0.1:4703` (HTTPS when `tlsEnabled` is true, HTTP otherwise). The SQLite database file is created and migrated automatically on first start.

### 5. Tests

```bash
# Unit and repository-level tests
go test ./...

# Race detector on the packages that touch storage and concurrency
go test -race ./internal/dbware ./internal/service
```

Tests use isolated in-memory SQLite databases (`mode=memory&cache=shared`); notification tests cover the publish/visibility lifecycle, DTO field/JSON contracts and nid allocation, calendar tests cover full replacement and delete-then-recreate.

### 6. Helper scripts

`run`, `setup` and `build` are shell scripts written for Windows / Git Bash environments:

| Script | Purpose |
| --- | --- |
| `run` | Starts the server via `go run` |
| `setup` | Frees port 4703, removes `./data.db`, then starts the server |
| `build` | Cross-compilation script; see the notes inside and the section below regarding CGO limitations |




Layering: `router` → `handler` → `service` → `dbware` → `model`, with `middleware`, `crypto`, `errs` and `utils` as cross-cutting packages. Unit tests are located next to the packages they cover (`*_test.go`).

## License

This project is licensed under the **Server Side Public License, version 1 (SSPL-1.0)**. See [LICENSE](LICENSE) for the full text.

## Changelog
- **v0.8.5** - first available release for production; optimized sqlite queries; fixed security issues; updated documents; added tests;
- **v0.8.4** - chores; use DTO for notif model
- **v0.8.3** — notification create endpoint; posted-only reads (drafts/withdrawn hidden with 404 or omitted; delta upper bound = latest posted nid); SSPL-1.0 license
- **v0.8.2** — notification subsystem restored with tests; HTTP status-code fixes; docs
- **v0.8.1** — notification subsystem refactor
- **v0.8.0** — HTTPS/TLS support; README updates
- **v0.7.2** — calendar model & PUT logic fixes
- **v0.7.1** — maintenance; notification endpoints temporarily withdrawn from the router
- **v0.7.0** — notification & event subsystems (initial); severity levels; API and router refactor; public read-only domain
- **v0.6.3** — automatic creation of `calendar_items`; AutoMigrate fix for has-many children
- **v0.6.2** — database health-check service; request-body limit; token-pruning and error-code fixes
- **v0.6.1** — API documentation; directory structure update; configuration field transfer
- **v0.6.0** — router reorganization; calendar CRUD
- **v0.5.6** — refresh-access-token endpoint (rotation, multi-device support); single-device signout; session placeholder field; standalone API documentation
- **v0.5.5** — registercode claim fixes; UID generation; error-message rework; default rate-limit values; launch scripts
- **v0.5.4** — random `UserID` identity; atomic registercode claim; adaptive chores
- **v0.5.3** — registercode logic fixes
- **v0.5.2** — config dependency-injection hotfix
- **v0.5.0** — exception system; trace system
- **v0.4.1** — auth middleware & `echo-jwt`
- **v0.4.0** — migration to Echo v5; error-handling rework
- **v0.3.x** — login flow
- **v0.1.0** — initial structure
