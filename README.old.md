# Daizy Night

[English](README.md) | [中文](i18n/README.zh-CN.md)

**Daizy Night** is the account, authentication and notification backend service of the ATOM Reforge community.

The project name _Daizy Night_ is a homophone of _The Hazy Night_.

> Note: the server is at an early stage; the API surface is still evolving. See the repository tags / releases for the current version. The complete API specification lives in [docs/api.v1.md](docs/api.v1.md).

## Features

### Accounts & authentication

- **Registercode-based registration** — every sign-up requires a *registercode*: an Ed25519-signed, expiry-checked token that is claimed atomically on first use. Every claim is recorded for audit.
- **Legacy password login** — passwords are hashed with **argon2id**; plaintext passwords are never stored.
- **Dual JWT** — a login issues an *access token* and a *refresh token*, both signed with Ed25519 (EdDSA). Refresh tokens are persisted server-side (SHA-256 lookup hash only) and support revocation.
- **Token rotation** — `POST /api/v1/refresh-access-token` exchanges a refresh token for an entirely new token pair. The presented refresh token is revoked on success; replaying it yields `401`. Each device holds an independent refresh token, so refreshing on one device does not affect other sessions.
- **Single-device signout** — `POST /api/v1/user/signout` revokes the refresh token of the current session. The operation is idempotent. Access tokens have no blacklist and stay valid until their own expiry (≤15m).
- **Authentication & authorization** — `echo-jwt` middleware performs authentication; role control distinguishes `user` and `admin`. Self-access routes under `/api/v1/user/{username}/...` verify that the path segment matches the authenticated identity (`403` otherwise); the acting `uid` is always taken from JWT claims.
- **Admin accounts (manual by design)** — every registered user gets role `user`; there is no API to create or promote an `admin`. Administrator provisioning is an operational step performed out-of-band (e.g. directly in the database) before calling `/api/v1/admin/*`.

### Profile & calendar

- **Self profile** — `GET /api/v1/user/{username}/info` returns the full profile of the authenticated user.
- **Public read-only domain** — any authenticated user may read the *sanitized* profile (without `email`, `github_id`, `github_login`) and the calendar of any user under `/api/v1/public/user/{username}/...`. Ownership checks apply to self-access routes only.
- **Calendar** — a per-user weekly schedule (`0` = Sunday, minutes-of-day slots) with full-replacement semantics, available through `GET`, `PUT` and `DELETE` on `/api/v1/user/{username}/calendar`. `PUT` creates the calendar on first use and is idempotent; `DELETE` is idempotent and a later `PUT` recreates the calendar with a fresh `calendar_id`.
- **Health check** — `GET /api/v1/public/health/db` reports database connectivity (requires authentication).
- **Ping / heartbeat** — `GET /api/v1/ping` (authenticated, any role) returns `server ok version <Version>`; the version string comes from `consts.Version` and can be overridden at build time via `-ldflags "-X github.com/atomreforge/daizy-night-server/internal/consts.Version=vX.Y.Z"`.

### Notification system

- **Server-assigned `nid`** — strictly positive, monotonically increasing (`1, 2, 3, ...`), never zero and never reused; soft-deleted nids stay retired.
- **Draft / publish lifecycle** — admins create a draft (`POST /api/v1/admin/notif/create`, returns the allocated `nid`), then publish it (`post`), optionally replace its content (`update`), unpublish it (`withdraw`) or soft-delete it (`delete`).
- **Posted-only reads** — read endpoints under `/api/v1/public/notif/get/{single,batch,update}` only expose **posted** notifications. Drafts, withdrawn and deleted notifications are invisible: batch/delta results simply omit them (leaving possible nid gaps), single reads answer `404`.
- **Delta sync** — `GET /api/v1/public/notif/get/update` returns every posted notification strictly after `client_latest_nid`, bounded by the latest *posted* nid; a client already up to date receives `400` (`unnecessary business; details::nid already latest`).
- **API boundary DTO** — responses use a dedicated DTO: `md_title` / `md_content` are inlined at the top level of the notification object, alongside `nid`, `title_preview`, `post_by`, `post_at` and `levels` (`Emergence` A–D, `Importance` 0–9, `Postfix`). Internal GORM bookkeeping columns are never exposed.
- **GET with JSON body** — the notification read endpoints pass parameters in a JSON request body (`Content-Type: application/json`), not in the query string.

### Platform & security

- **Rate limiting** — a per-client-IP, in-memory token bucket; `enabled`, `rate`, `burst` and `expiresIn` are configurable. Exceeding the limit yields `429`. By default the client IP is the TCP peer address (`X-Forwarded-For` / `X-Real-IP` are ignored so clients cannot spoof their IP); set `http.trustProxyHeaders: true` only behind a trusted reverse proxy.
- **Security headers** — every response carries `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer` and `Cache-Control: no-store`.
- **Request body limit** — request bodies are capped at 1 MiB; larger requests are rejected with `413`.
- **HTTPS / TLS** — the server can serve HTTPS directly (`security.tlsEnabled` plus certificate/key files); plain HTTP remains available when disabled.
- **Reserved / not implemented** — GitHub OAuth (constants defined, requests return `FeatureUnsupported`), session-based signout (`session` placeholder), `POST /api/v1/admin/sudo` placeholder, event subsystem (`model.Event` / `consts.EventType`, no persistence or routes yet).

## Tech Stack

- [Go](https://go.dev) 1.26
- [Echo](https://echo.labstack.com) v5 — HTTP framework
- [GORM](https://gorm.io) + SQLite — ORM and storage; the `mattn/go-sqlite3` driver requires CGO
- [confx](https://github.com/atomreforge/confx) (viper-based) — configuration loading
- [argon2id](https://github.com/alexedwards/argon2id) — password hashing
- [golang-jwt v5](https://github.com/golang-jwt/jwt) + [echo-jwt v5](https://github.com/labstack/echo-jwt) — JWT signing and verification
- `crypto/ed25519` — key pairs for JWTs and registercodes

## Repositories

- **Server** (this repository): <https://github.com/atomreforge/daizy-night-server>
- **Android App**: <https://github.com/atomreforge/nilset>
- **CLI test client**: <https://github.com/Syerain/dnappcli>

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

An Ed25519 key pair may be generated as follows:

```go
package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
)

func main() {
	pub, priv, _ := ed25519.GenerateKey(nil)
	fmt.Println("private (seed):", hex.EncodeToString(priv.Seed()))
	fmt.Println("private (full):", hex.EncodeToString(priv))
	fmt.Println("public:         ", hex.EncodeToString(pub))
}
```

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

## SQLite driver & CGO

The storage layer uses GORM with `gorm.io/driver/sqlite`, which wraps the **CGO-based `mattn/go-sqlite3` driver**. This has concrete build/deployment implications, and there are two ways to handle them:

| | Keep `mattn/go-sqlite3` (CGO, current) | Switch to a pure-Go driver (e.g. `glebarez/sqlite` / `modernc.org/sqlite`) |
| --- | --- | --- |
| Build toolchain | Requires a C compiler (`gcc`/`clang`) on the build machine | No C compiler; `CGO_ENABLED=0` works |
| Cross-compilation | Needs a CGO toolchain per target OS/arch (build on the target, in a container, or with a cross toolchain) | Plain `GOOS`/`GOARCH` cross-compilation, single static binary |
| Binary / runtime | Links the C runtime; `CGO_ENABLED=0` builds **compile but link a stub driver** that fails at runtime when opening the database | Pure Go; no libc dependency |
| Behavior | Mature, widely used, full SQLite features, good performance | Different SQLite engine/version, larger binary, somewhat different performance and DSN/pragma/error semantics; requires re-validating migrations, pragmas and GORM error translation |
| Code impact | None (current) | Replace the dialector import and re-run the full test suite and staging checks |

The repository currently uses the CGO driver. The `CGO_ENABLED=0` Linux/Darwin lines in `build` are therefore only compile checks — **do not ship those binaries**. Either build with CGO enabled for the target platform (for example in a Linux container with `gcc`) or switch to a pure-Go driver before cross-compiling.

At startup the server configures SQLite for concurrent API traffic: `journal_mode=WAL`, `busy_timeout=5000`, `foreign_keys=ON`, `synchronous=NORMAL`, `_txlock=immediate`. Writes and transactions use a dedicated **single-connection write handle** (SQLite has one writer; serializing in Go avoids busy-lock spinning), while read-only queries go through a separate **16-connection read pool** so SELECTs run concurrently under WAL.

## Configuration Reference

| Section | Field | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `main` | `isDebugMode` | `true` | no | Debug logging and behavior |
| `http` | `port` | `4703` | no | Listening port |
| `http` | `address` | `127.0.0.1` | no | Bind address |
| `http` | `trustProxyHeaders` | `false` | no | Use `X-Forwarded-For` for client IP (only behind a trusted proxy); default uses the TCP peer address |
| `http.rateLimit` | `enabled` | `true` | no | Enables rate limiting |
| `http.rateLimit` | `rate` | `2` | no | Tokens refilled per second |
| `http.rateLimit` | `burst` | `7` | no | Bucket capacity |
| `http.rateLimit` | `expiresIn` | `3m` | no | Entry expiry |
| `database` | `isDebugMode` | `false` | no | Verbose GORM logging |
| `database` | `DSN` | `./data.db` | **yes** | SQLite file path |
| `log` | `isColored` | `false` | no | Colored log output |
| `security` | `*Enckey` / `*Deckey` | — | **yes** | Hex Ed25519 key pairs (see above) |
| `security` | `jwtAccessTokenExpireTime` | `15m` | **yes** | Access-token lifetime |
| `security` | `jwtRefreshTokenExpireTime` | `168h` | **yes** | Refresh-token lifetime |
| `security` | `jwtRevokedTokensRetainTime` | `72h` | **yes** | Retention period of revoked-token records |
| `security` | `tlsEnabled` | `false` (`true` in `config.example.yaml`) | no | Serve HTTPS instead of HTTP |
| `security` | `tlsCertFile` | `cert.pem` | when TLS enabled | Certificate file path |
| `security` | `tlsKeyFile` | `key.pem` | when TLS enabled | Private key file path |

Supported duration units: `h`, `m`, `s`, `ms`, `us`, `ns`.

## API

All routes are prefixed with `/api/v1`; request and response bodies are JSON (`Content-Type: application/json`). The complete specification, including field constraints and error semantics, is maintained in [docs/api.v1.md](docs/api.v1.md).

### Authentication model

- Public endpoints (`register`, `login`, `refresh-access-token`) require no authentication.
- All other endpoints require the header `Authorization: Bearer <access_token>`.
- Self-access routes under `/api/v1/user/{username}/...` enforce an ownership check: the `{username}` path segment must equal the authenticated identity from JWT claims, otherwise `403` is returned. The acting `uid` is always taken from JWT claims and is never accepted from a request body.
- Routes under `/api/v1/public/user/{username}/...` and `/api/v1/public/notif/get/...` form the authenticated public domain: any authenticated user may read them without an ownership check. Public responses are sanitized where applicable.
- Routes under `/api/v1/admin` require the `admin` role.

### Endpoints

| Method | Path | Access | Description |
| --- | --- | --- | --- |
| `POST` | `/api/v1/register` | public | Creates an account; a valid registercode is required |
| `POST` | `/api/v1/login` | public | Exchanges credentials for a token pair |
| `POST` | `/api/v1/refresh-access-token` | public | Exchanges a refresh token for a new token pair (rotation) |
| `POST` | `/api/v1/user/signout` | authenticated | Revokes the current session's refresh token; idempotent |
| `GET` | `/api/v1/user/{username}/info` | authenticated (self) | Full profile of the authenticated user |
| `GET` | `/api/v1/user/{username}/calendar` | authenticated (self) | The user's calendar with all records |
| `PUT` | `/api/v1/user/{username}/calendar` | authenticated (self) | Full replacement; creates the calendar on first use; recreates after delete; idempotent |
| `DELETE` | `/api/v1/user/{username}/calendar` | authenticated (self) | Deletes the calendar with all records; idempotent |
| `GET` | `/api/v1/public/user/{username}/info` | authenticated | Sanitized profile of any user |
| `GET` | `/api/v1/public/user/{username}/calendar` | authenticated | Calendar of any user, `roaming` fields stripped |
| `GET` | `/api/v1/ping` | authenticated | Heartbeat (`server ok version <Version>`), any role |
| `GET` | `/api/v1/public/health/db` | authenticated | Database connectivity check |
| `GET` | `/api/v1/public/notif/get/single` | authenticated | A single posted notification by `nid` (JSON body) |
| `GET` | `/api/v1/public/notif/get/batch` | authenticated | Posted notifications in the closed `[nid_begin, nid_end]` range, ascending (JSON body) |
| `GET` | `/api/v1/public/notif/get/update` | authenticated | Delta of posted notifications strictly after `client_latest_nid` (JSON body) |
| `POST` | `/api/v1/admin/notif/create` | `admin` | Creates an unposted draft and returns the allocated `nid` |
| `POST` | `/api/v1/admin/notif/post` | `admin` | Publishes a notification (stamps `post_by` with the acting admin's uid and `post_at`) |
| `POST` | `/api/v1/admin/notif/update` | `admin` | Replaces content fields; preserves `post_by` / `post_at` |
| `DELETE` | `/api/v1/admin/notif/delete` | `admin` | Soft-deletes a notification (JSON body); its `nid` is never reused |
| `POST` | `/api/v1/admin/notif/withdraw` | `admin` | Unpublishes a posted notification (clears the post stamp) |
| `POST` | `/api/v1/admin/sudo` | `admin` | Placeholder administrative operation (empty 200) |

### Notification semantics (summary)

1. `create` stores an unposted draft (`post_by = post_at = 0`) and returns `{"message":"ok","nid":N}`. Drafts are not readable by clients.
2. `post` stamps `post_by` (admin uid) and `post_at` (unix seconds). Posted notifications become visible to every authenticated user.
3. `update` replaces `md_title`, `md_content`, `title_preview` and `levels`; the post stamp and timestamps are preserved, so a posted notification stays posted.
4. `withdraw` clears the post stamp and hides the notification from clients; the row stays in the repo and can be published again later with the same `nid`. Already-synced clients are not notified of the withdrawal.
5. `delete` is a soft delete; the nid is never reused and reads answer `404` (or omit it from ranges).

### Error responses

Every error response has the form `{"message": string}`. Business errors carry a readable description; non-business failures fall back to the generic text `internal server error` (this includes middleware rejections such as `401`/`403`, so rely on the HTTP status code in those cases). Rate-limit exceedance yields `429`; request bodies exceeding 1 MiB are rejected with `413`.

### Examples

Registration (`POST /api/v1/register`):

```json
{
  "registerway": "legacy",
  "username": "alice",
  "nickname": "Alice",
  "password": "secret123",
  "registercode": "<payload_hex>.<sig_hex>"
}
```

Login (`POST /api/v1/login`):

```json
{
  "loginway": "legacy",
  "username": "alice",
  "password": "secret123"
}
```

`200 OK`:

```json
{
  "access_token": "<jwt>",
  "refresh_token": "<jwt>"
}
```

Notification read (`GET /api/v1/public/notif/get/single`, JSON body):

```json
{ "nid": 1 }
```

`200 OK`:

```json
{
  "payload": {
    "md_title": "Maintenance notice",
    "md_content": "Service window Sunday 02:00-04:00",
    "nid": 1,
    "title_preview": "Maintenance notice",
    "post_by": 1527277,
    "post_at": 1797652122,
    "levels": { "Emergence": "B", "Importance": 5, "Postfix": "" }
  },
  "message": "ok"
}
```

Notification create (`POST /api/v1/admin/notif/create`):

```json
{
  "Md": { "md_title": "Maintenance notice", "md_content": "Service window Sunday 02:00-04:00" },
  "TitlePreview": "Maintenance notice",
  "Levels": { "Emergence": "B", "Importance": 5, "Postfix": "" }
}
```

`200 OK`:

```json
{ "message": "ok", "nid": 1 }
```

> The admin `create` / `update` request structs have no JSON tags: outer keys follow the Go field names (`Md`, `TitlePreview`, `Levels`, `Nid`) and are matched case-insensitively, while the nested `Md` object uses `md_title` / `md_content` (its own JSON tags).

## Project Structure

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

Layering: `router` → `handler` → `service` → `dbware` → `model`, with `middleware`, `crypto`, `errs` and `utils` as cross-cutting packages. Unit tests are located next to the packages they cover (`*_test.go`).

## License

This project is licensed under the **Server Side Public License, version 1 (SSPL-1.0)**. See [LICENSE](LICENSE) for the full text.

## Changelog

- **Unreleased** — `GET /api/v1/ping` authenticated heartbeat (reports `consts.Version`); notification API boundary hardened with a dedicated `NotificationDTO` (inlined `md_title` / `md_content`, numeric `nid`, no GORM internals); `POST /api/v1/admin/notif/create` now returns the allocated `nid`; `update` preserves `post_by` / `post_at`; calendar delete-then-recreate fixed (stale soft-deleted calendar purged before create); rate-limit client-IP hardening (direct peer by default, optional trusted-proxy XFF) and security response headers; SQLite WAL/busy_timeout pragmas with a single-writer connection plus multi-connection read pool (hot token pruning shortened to one DELETE + one transaction); regression & race tests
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
