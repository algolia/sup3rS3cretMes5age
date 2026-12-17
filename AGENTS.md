# sup3rS3cretMes5age Agent Instructions

Always reference these instructions first and fall back to search or shell commands only when information is missing or inconsistent.

## Project Overview

This is a secure, self-destructing message service built with Go and HashiCorp Vault. Messages are stored in Vault's cubbyhole backend with one-time tokens (2 uses: create + retrieve) and are deleted on first read. The frontend is vanilla JavaScript (ES modules) with self-hosted assets and multi-language support.

Core security guarantee: **one-time secret retrieval**. Any change that weakens it at any layer (crypto, HTTP semantics, caching, logging) must be flagged or rejected.

## Working Effectively

### Bootstrap and Dependencies

- Install Go 1.27.3+ (`go version` must show `go1.27.3` or later; see `go.mod`).
- Install Docker: required for the Vault development server and docker-compose workflows.
- Install Node.js/npm: required for JavaScript linting and the Docker web-asset minification stage.
- Install CLI tools for validation:

```bash
# Ubuntu/Debian
sudo apt-get update && sudo apt-get install -y curl jq

# Check installations
go version
docker --version
node --version
npm --version
curl --version
jq --version
```

- Download Go modules: `go mod download` (1-2 minutes). NEVER CANCEL. Set timeout to 180+ seconds.
- Build local binary: `go build -o sup3rs3cret cmd/sup3rS3cretMes5age/main.go`.
- Install Go linter (pinned to match CI): `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`. The upstream `install.sh` fails checksum verification for v2.15.0 because its pattern also matches the release's `.sbom.json` entry; CI downloads the binary directly with an exact-filename checksum match.
- Install JavaScript linter (repo uses flat ESLint config; pinned to match CI):

```bash
npm install --no-save eslint@9.39.2
```

### Testing and Validation

- Run unit tests: `make test` (2-3 minutes). NEVER CANCEL. Set timeout to 300+ seconds.
- Run Go linting:

```bash
export PATH="$PATH:$(go env GOPATH)/bin"
golangci-lint run --timeout 300s
```

  Takes up to ~300 seconds. NEVER CANCEL. Set timeout to 600+ seconds.

- Run JavaScript linting: `npx eslint --config eslint.config.mjs`.
- Check formatting: `gofmt -s -l .` (must return no output).
- Run static analysis: `go vet ./...`.

Pre-commit validation — run all before committing:

```bash
gofmt -s -l .
go vet ./...
golangci-lint run --timeout 300s
npx eslint --config eslint.config.mjs
make test
```

Browser smoke tests (optional; need Node 20+, npm, Chrome, curl):

```bash
npm ci --prefix tests
go test -tags browser -run '^TestBrowser$' -count=1 ./internal
```

The test starts a loopback HTTP server with disposable in-process Vault and exercises desktop and mobile layouts. Use only synthetic data; browser traces can contain one-time links.

## Running the Application

### Docker Compose (Recommended Local Stack)

```bash
make run      # Vault + app (HTTP on :8082)
make logs
make stop
make clean
```

`make run` rebuilds first and generates an ephemeral Vault dev token when `VAULT_DEV_ROOT_TOKEN_ID` is unset. Vault dev storage is in memory, so rerunning without an explicit token rotates the token and loses stored messages. Never use dev mode or root tokens in production.

Equivalent direct command (prefer `make build` for builds — it passes VERSION/BUILD_DATE/VCS_REF, which a bare compose build leaves empty in the image's OCI labels):

```bash
export VAULT_DEV_ROOT_TOKEN_ID="$(openssl rand -hex 24)"
docker compose -f deploy/docker-compose.yml up --build -d
```

### Local Binary + Vault Dev

1. Start the Vault dev server:

```bash
export VAULT_DEV_TOKEN="$(openssl rand -hex 24)"
docker run -d --name vault-dev -p 127.0.0.1:8200:8200 \
  -e VAULT_DEV_ROOT_TOKEN_ID="$VAULT_DEV_TOKEN" \
  -e VAULT_DEV_LISTEN_ADDRESS=0.0.0.0:8200 \
  hashicorp/vault:1.21.4@sha256:4e33b126a59c0c333b76fb4e894722462659a6bec7c48c9ee8cea56fccfd2569
```

2. Wait 3-5 seconds and verify: `curl -s http://localhost:8200/v1/sys/health`.
3. Build and run the app **from `web/`** so the `static/` directory (pages, locales, assets) resolves; the server fails to start otherwise:

```bash
go build -o sup3rs3cret cmd/sup3rS3cretMes5age/main.go
cd web
VAULT_ADDR=http://localhost:8200 \
VAULT_TOKEN="$VAULT_DEV_TOKEN" \
SUPERSECRETMESSAGE_HTTP_BINDING_ADDRESS=":8080" \
../sup3rs3cret
```

4. Cleanup: `docker stop vault-dev && docker rm vault-dev`.

Production requires an existing TLS Vault and a dedicated least-privilege periodic token with the built-in `default` policy and `deploy/vault-policy.hcl`.

### Manual End-to-End Scenarios

1. Basic message flow (create → first read OK → second read 404):

```bash
TOKEN=$(curl -s -X POST -F 'msg=test secret message' http://localhost:8082/secret | jq -r .token)
curl -s "http://localhost:8082/secret?token=$TOKEN"       # {"msg":"test secret message"}
curl -s -o /dev/null -w "%{http_code}\n" "http://localhost:8082/secret?token=$TOKEN"  # 404
```

2. CLI-style flow:

```bash
echo "test CLI message" | curl -sF 'msg=<-' http://localhost:8082/secret | \
  jq -r .token | awk '{print "http://localhost:8082/getmsg?token="$1}'
```

3. Health check: `curl -s http://localhost:8082/health` → `OK`.

4. Language and cache headers:

```bash
curl -sI 'http://localhost:8082/msg?lang=fr' | grep -i 'Content-Language\|Vary\|Cache-Control'
curl -sI 'http://localhost:8082/getmsg?token=dummy' | grep -i 'Cache-Control\|Content-Language'
```

## Architecture and Behavior

### Backend

- `cmd/sup3rS3cretMes5age/main.go`: entry point; loads config and starts the server.
- `internal/config.go`: env-based configuration and validation.
- `internal/handlers.go`: create/retrieve/redeem handlers, validation, i18n resolution, HTML rendering.
- `internal/server.go`: Echo setup, middleware, routes, caching, security headers, graceful shutdown.
- `internal/redact.go`: redaction primitives for one-time tokens in logs and errors.
- `internal/vault.go`: Vault client, one-time token creation (2 uses), retrieval/deletion, renewal.

API endpoints:

- `POST /secret` — create a secret (multipart/form-data: `msg`, optional `ttl`, optional `file`).
- `GET /secret?token=<token>` — retrieve and delete a secret.
- `POST /secret/redeem` — retrieve via JSON body token (max body 4 KiB).
- `GET /config` — client config (`maxFileBytes`, `fragmentLinks`), `no-store`.
- `GET /health` — health check (`OK`).
- `GET /msg`, `GET /getmsg` — HTML pages.
- `GET /static/*` — tiered-cache static assets.
- `GET /` → 308 redirect to `/msg`.

### Frontend, i18n, and Static Caching

- `web/static/utils.js`, `index.js`, `getmsg.js`, `theme.js` are vanilla JavaScript ES modules (CSP-compliant; no inline scripts or styles).
- Supported languages come from `web/static/locales/*.json` (single source of truth). Adding a language: add `<code>.json` and regenerate `web/static/locales-manifest.json`; server, client validation, and language selector follow automatically (a Go test enforces manifest/directory consistency).
- Language selection order: `?lang=xx`, then `Accept-Language` (q-values case-insensitive, region subtags normalized), then fallback `en`. Unsupported `?lang` falls through to `Accept-Language`; language switching is async and guarded with request IDs.
- HTML pages set `Content-Language` and `Vary: Accept-Language`.
- `getmsg` with a token uses `Cache-Control: no-store, private`.
- Static cache tiers:
  - `/static/fonts/*`: 7-day cache (no `immutable`; filenames are unversioned)
  - `/static/icons/*`: 24-hour cache
  - `/static/locales/*`: 5-minute short cache (matches HTML pages so fresh HTML never pairs with stale locale JSON)
  - other `/static/*`: 5-minute short cache
- Gzip middleware is enabled globally (skipping `Range` requests) and is what adds `Vary: Accept-Encoding`; handlers must not set it manually.

### Security Invariants

- **One-time retrieval**: Vault child tokens use `NumUses: 2`; retrieval deletes the message. Do not add a second read path or extend token uses.
- **Token validation**: strict regex (`^hv[sb]\.(?:[A-Za-z0-9]{24}|[A-Za-z0-9_-]{91,})$`) runs **before** any Vault lookup; the token is concatenated into a Vault path, so the regex is the path-injection guard. Format errors use a constant message and never echo the token.
- **Cache-Control**: one-time responses must carry `no-store` (plus `private` where set).
- **Log redaction**: access logs and error logs must never contain one-time tokens. Any query parameter whose name contains `token` (`token`, `filetoken`, …) is redacted; malformed query strings must still be handled without leaking token values.
- **CSP**: `style-src` is `'self'` with no `'unsafe-inline'`. Pages carry no `<style>` elements or `style` attributes; initial hidden state lives in the `.hidden` CSS utility, and scripts reveal elements via `element.style` (JS property, not inline-style CSP).
- **Input bounds**:
  - message ≤ 1 MiB
  - TTL duration between 1 minute and 7 days
  - upload hard ceiling 50 MiB, optionally lowered by `SUPERSECRETMESSAGE_MAX_FILE_BYTES` (0/unset disables the lower cap)
  - uploaded filename rejects `..`, `/`, `\`
  - request body hard limit 50 MiB (`middleware.BodyLimit("50M")`)
- **Error hygiene**: client-facing errors must not embed raw Vault errors or echo untrusted input.
- **Rate limiting**: 10 requests/second, burst 20 per client IP (`rateLimitRate`/`rateLimitBurst` constants). There is no authentication; every path is unauthenticated. `X-Forwarded-For` is honored only when the peer is in `SUPERSECRETMESSAGE_TRUSTED_PROXIES`; otherwise headers are ignored.
- **File uploads**: base64-encoded before Vault storage; path-traversal checks apply to both parsed and raw filenames.
- **Fragment links**: optional `SUPERSECRETMESSAGE_FRAGMENT_LINKS=true`; fragments stay client-side and are not sent to the server/logs.

### Docker Build Pipeline

- `deploy/Dockerfile` is multi-stage:
  - Go builder stage (`golang:1.27`): module files copied before sources for layer caching.
  - Node web-builder stage (`node:25.8.1-alpine`): regenerates `locales-manifest.json` and minifies JS/HTML/CSS/locale JSON with pinned `NODE_MINIFY_VERSION`; fails the build on minify errors.
  - Final Alpine runtime image (`alpine:3.22`) with non-root user (UID 1001).
- Image labels include OCI metadata (`version`, `created`, `revision`).
- `.dockerignore` excludes VCS/CI/docs/agent files, deployment config, tests, and local artifacts/secrets. Build context still needs `go.mod`, `go.sum`, `cmd/`, `internal/`, and `web/`.

## CI and Deployment

### GitHub Actions Pipeline

The CI workflow is `.github/workflows/ci.yml` (runs on pull requests and pushes to `master`). Jobs:

1. **lint**: `gofmt -s -l .`, golangci-lint (pinned 2.15.0, checksum-verified download)
2. **test**: `make test` (runs after `lint`)
3. **jslint**: ESLint 9.39.2 via Node 25.8
4. **deploy-check**: hadolint 2.12.0 on `deploy/Dockerfile`, `docker compose config -q`, `helm lint` + `helm template` for every chart under `deploy/charts/`

Actions are pinned to commit SHAs; tool versions are pinned for reproducibility. Keep CI pins in sync when bumping local tool versions.

### Makefile Targets

```bash
make test          # Run all unit tests (go test ./... -v)
make image         # Build multi-platform Docker image with attestations
make build         # Build Docker image via docker-compose (passes build metadata)
make run           # Start docker-compose stack (builds first)
make run-local     # Clean and start docker-compose
make logs          # Tail docker-compose logs
make stop          # Stop docker-compose services
make clean         # Remove docker-compose containers
```

### Helm Deployment

- Chart path: `deploy/charts/supersecretmessage/` (Deployment, Service, Ingress, HPA, ServiceAccount).
- See `deploy/charts/README.md` for values and configuration.
- Basic install:

```bash
helm install supersecret ./deploy/charts/supersecretmessage \
  --set config.vault.address=http://vault.default.svc.cluster.local:8200 \
  --set config.vault.token_secret.name=vault-token
```

- Update with `helm upgrade --install ...` or edit `values.yaml` / `--set`.

## PR Code Review Instructions

When performing code reviews on pull requests, apply the checklists below in addition to the general validation steps. Flag anything that weakens one-time secret retrieval at any layer.

### Security Review Checklist

- **One-time token semantics**: Vault one-time tokens use exactly 2 uses (1 create, 1 read) and messages are deleted on retrieval. Flag anything that adds a second read path, extends token uses, or turns retrieval into a get without delete.
- **Token validation**: retrieval tokens are validated against the strict format regex **before** any Vault lookup — the token is concatenated into a Vault path, so the regex is the path-injection guard. Flag regex relaxations, lookups before validation, or tokens accepted from request bodies/headers without validation.
- **Cache-Control on one-time responses**: `/secret?token=…` and `/getmsg?token=…` responses must carry `no-store` (plus `private` where set). A cacheable one-time response lets a second reader get a cached copy after the first read consumed the token.
- **Access logs must not contain one-time tokens**: request logging must redact token-bearing query parameters (any param whose name contains `token` — `token`, `filetoken`). A token in the access log is a second copy of the secret, readable before the first retrieval.
- **Content-Security-Policy**: `style-src` must not include `'unsafe-inline'`. Pages carry no `<style>` elements or `style` attributes — initial hidden state lives in the stylesheet (`.hidden` utility), and scripts reveal elements by assigning `element.style`. Flag new inline styles or CSP relaxations.
- **Input validation bounds**: message ≤ 1 MiB, TTL parsed duration within 1 min–7 days, file ≤ 50 MiB (and any lower `SUPERSECRETMESSAGE_MAX_FILE_BYTES` cap enforced), filenames reject `..`, `/`, `\`. Flag removed bounds or validation applied after use.
- **Error hygiene**: client-facing errors must not embed raw Vault errors or echo untrusted input (e.g. token format errors carry a constant message). Flag `err` passed straight into `echo.NewHTTPError(5xx, err)`.
- **Rate limiting and body limits**: 10 RPS/burst 20 per client IP and 50 MiB body limit must stay in place. Flag skipper additions for authenticated-looking paths (there is no auth — every path is unauthenticated). Also flag trusting `X-Forwarded-For` outside `SUPERSECRETMESSAGE_TRUSTED_PROXIES`.

### RFC Compliance Checklist

- **RFC 9110 — Range requests**: gzip must skip requests carrying a `Range` header. A gzipped 206 would pair a gzip body with identity `Content-Range`/`Content-Length`, corrupting any range-capable client's download. Flag gzip-skipper removals and handlers that mutate bodies on 206 responses.
- **RFC 9110 — Accept-Language**: q-values are case-insensitive (`en;Q=0` is valid), restricted to 0–1, out-of-range/malformed weights default to 1.0, region subtags normalize (`fr-CA` → `fr`). Flag parsers that treat `Q=` as invalid or accept q > 1.
- **RFC 9110 — caching semantics**: `Vary` must list every header the response varies on — `Accept-Language` is set by handlers because `Content-Language` depends on it; `Vary: Accept-Encoding` belongs to the gzip middleware. Cache tiers use named constants (HTML/JS/CSS/locales 5 min, icons 24 h, fonts 7 days `must-revalidate`, no `immutable` — filenames are not content-hashed). Flag hardcoded `Vary` values in generic handlers and `immutable` on unhashed filenames.
- **RFC 9110 — Content-Language negotiation**: an unsupported `?lang` value must fall through to the `Accept-Language` header order (not shadow it); the language state (`<html lang>`, selector, `Content-Language`) must always reflect what is actually rendered.

### Using Reviews as an Agent

Other agents (Claude Code, or any coding agent with GitHub access) triage Copilot reviews on this repository as follows:

1. **Fetch the review**: `gh api repos/algolia/sup3rS3cretMes5age/pulls/<PR>/reviews` (list), then `/reviews/<review-id>/comments` (inline findings), or the GitHub MCP equivalent. Agent reviews also surface as `pullrequestreview` events.
2. **Verify against code, never the description**: check each finding's `path`/`line` against the actual file content before agreeing — findings routinely cite the right concept with the wrong location, or a condition that no longer exists after later commits.
3. **Triage protocol**: classify each finding as *valid* (implement), *wontfix* (document the rationale in the thread — e.g. the `Object.entries().find()` lookup in `lookupTranslation` is intentional: it avoids computed member access, which scanners flag as a generic-object-injection sink), or *superseded* (already fixed by a later commit). Quantify any performance claim before accepting it (e.g. a 25-key translations object with ~20–40 lookups per interaction is not perf-relevant).
4. **Security findings are never closed silently**: a wontfix on a security or RFC checklist item requires the documented reasoning above to stay in the thread, so the next reviewer (human or agent) sees why.
5. **Regression pins**: every accepted finding on a security/RFC checklist item should land with a test (`internal/*_test.go`) that fails if the behavior regresses — e.g. `TestServerSecurityHeaders` asserts the CSP carries no `'unsafe-inline'`.
6. **Re-request review** after fixes land so the next Copilot pass verifies the thread resolutions.

## Repository Structure

```text
.
├── AGENTS.md                          # Agent instructions (this file; read by Copilot)
├── cmd/sup3rS3cretMes5age/
│   └── main.go                        # Application entry point
├── internal/                          # Core application logic
│   ├── config.go / config_test.go     # Environment configuration and validation
│   ├── handlers.go / handlers_test.go # HTTP handlers, validation, i18n
│   ├── redact.go                      # Token redaction for logs/errors
│   ├── redeem_test.go                 # Redeem endpoint tests
│   ├── server.go / server_test.go     # Echo setup, middleware, routes, headers, caching
│   ├── upload_limit_test.go           # Configurable upload-limit tests
│   ├── vault.go / vault_test.go       # Vault integration, one-time tokens, renewal
│   ├── vault_benchmark_test.go        # Vault benchmarks
│   ├── e2e_test.go                    # End-to-end tests
│   └── browser_test.go                # Browser smoke tests (build tag: browser)
├── web/static/                        # Frontend assets
│   ├── index.html, getmsg.html        # Creation and retrieval pages
│   ├── index.js, getmsg.js, theme.js, utils.js  # ES modules (utils.js defines $/$$ helpers)
│   ├── application.css, composer.css, recipient.css, montserrat.css
│   ├── locales/                       # Translation JSON files (ar, de, en, es, fr, he, it, pl)
│   ├── locales-manifest.json          # Generated language manifest
│   ├── fonts/                         # Self-hosted Montserrat font files
│   ├── icons/                         # Favicon, app icons, PWA manifest
│   └── robots.txt                     # Search engine rules
├── deploy/                            # Docker and deployment configs
│   ├── Dockerfile                     # Multi-stage build (Go + web minify + Alpine runtime)
│   ├── docker-compose.yml             # Local development stack (Vault + App)
│   ├── vault-policy.hcl               # Vault policy for production service token
│   └── charts/supersecretmessage/     # Helm chart for Kubernetes
├── tests/                             # Node-based browser smoke tests
│   └── package.json                   # Browser-test Node dependencies
├── .github/workflows/ci.yml           # GitHub Actions CI (lint, test, jslint, deploy-check)
├── .github/CODEOWNERS                 # Repository code owners
├── .dockerignore                      # Build-context exclusions
├── eslint.config.mjs                  # ESLint flat config
├── Makefile                           # Build and local-stack automation
├── README.md                          # Project overview and usage
├── CONTRIBUTING.md                    # Contribution workflow and commit conventions
└── go.mod / go.sum                    # Go module definition and checksums
```

Direct Go requirements (verify exact versions in `go.mod` — they move):

```go
module github.com/algolia/sup3rS3cretMes5age

go 1.27.3

require (
    github.com/hashicorp/vault v1.21.4
    github.com/hashicorp/vault/api v1.23.0
    github.com/labstack/echo/v4 v4.16.6
    github.com/labstack/gommon v0.5.0
    github.com/stretchr/testify v1.12.1
    golang.org/x/crypto v0.61.0
)
```

## Conventions

- Use Conventional Commits (`type(scope): description`), e.g. `fix(vault): delete secret after successful read`.
- Keep changes focused; add or update tests for behavior changes.
- Update documentation when behavior, configuration, or deployment files change.
- Do not introduce hardcoded credentials or root Vault tokens; tests and local dev must generate ephemeral tokens.

## Troubleshooting

- **`go: ... tls: failed to verify certificate`**: may occur in Docker builds in some CI environments; use a local Go build instead.
- **`jq: command not found`**: install via `sudo apt-get install jq` (Debian/Ubuntu) or `brew install jq` (macOS).
- **Vault connection refused**: confirm `docker ps | grep vault`, check `curl http://localhost:8200/v1/sys/health`, restart with `docker restart vault-dev`.
- **Test failures with Vault errors**: tests create their own Vault instances; verbose logging is normal (200+ lines per test). NEVER CANCEL tests — they clean up automatically.
- **Port 8082 in use**: inspect with `sudo lsof -i :8082` or `sudo netstat -tulpn | grep 8082`; stop Compose with `make stop`.
- **Build fails with "cannot find package"**: run `go clean -modcache && go mod download`.
- **CLI shell helpers**: see `CLI.md` for Bash/Zsh/Fish snippets.
