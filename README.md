# sup3rS3cretMes5age

[![Go Version](https://img.shields.io/github/go-mod/go-version/algolia/sup3rS3cretMes5age.svg)](https://golang.org/)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![CircleCI](https://img.shields.io/circleci/build/github/algolia/sup3rS3cretMes5age/master)](https://circleci.com/gh/algolia/sup3rS3cretMes5age)
[![Go Report Card](https://goreportcard.com/badge/github.com/algolia/sup3rS3cretMes5age)](https://goreportcard.com/report/github.com/algolia/sup3rS3cretMes5age)  

[![Awesome F/OSS](https://awsmfoss.com/content/images/2024/02/awsm-foss-badge.600x128.rounded.png)](https://awsmfoss.com/sup3rs3cretmes5age)

A simple, secure, **self-destructing message service** that uses HashiCorp Vault as a backend for temporary secret storage. Share sensitive information with confidence knowing it will be automatically deleted after being read once.

![self-destruct](https://media.giphy.com/media/LBlyAAFJ71eMw/giphy.gif)

> 🔐 **Security First**: Messages are stored in Vault's cubbyhole backend with one-time tokens and automatic expiration.

Read more about the reasoning behind this project in the [relevant blog post](https://blog.algolia.com/secure-tool-for-one-time-self-destructing-messages/).

## ✨ Features

- **🔥 Self-Destructing Messages**: Messages are automatically deleted after first read
- **⏰ Configurable TTL**: Set custom expiration times (default 48h, max 7 days)
- **📎 File Upload Support**: Share files with a deployment-configurable size limit
- **🔐 Vault-Backed Security**: Uses HashiCorp Vault's cubbyhole for tamper-proof storage
- **🎫 One-Time Tokens**: Vault tokens with exactly 2 uses (create + retrieve)
- **🚦 Rate Limiting**: Built-in protection (10 requests/second, burst 20)
- **🌍 Multi-Language Support**: Interface available in 8 languages (AR, EN, FR, DE, HE, IT, PL, ES)
  - Automatic language detection from browser preferences
  - URL-based language selection (`?lang=fr`)
  - Dynamic switching without page reload
- **🔒 TLS/HTTPS Support**: 
  - Automatic TLS via [Let's Encrypt](https://letsencrypt.org/)
  - Manual certificate configuration
  - HTTP to HTTPS redirection
- **🌐 No External Dependencies**: All assets self-hosted for privacy
- **📦 Lightweight**: Only 8.9KB JavaScript (no jQuery)
- **🐳 Docker Ready**: Multi-platform images (amd64, arm64) with SBOM
- **☸️ Kubernetes Support**: Helm chart included
- **🖥️ CLI Integration**: Shell functions for Bash, Zsh, and Fish

## 📋 Table of Contents

- [Features](#-features)
- [Frontend Dependencies](#frontend-dependencies)
- [Quick Start](#-quick-start)
- [Deployment](#deployment)
- [Configuration](#configuration-options)
- [Multi-Language Support](#-multi-language-support)
- [Command Line Usage](#command-line-usage)
- [Helm Chart](#helm)
- [API Reference](#-api-reference)
- [Development](#-development)
- [Contributing](#contributing)
- [License](#license)

## Frontend Dependencies

The web interface is built with modern **vanilla JavaScript** (ES6 modules) and has minimal external dependencies:

| Dependency | Size | Purpose |
|------------|------|----------|
| ClipboardJS v2.0.11 | 8.9KB | Copy to clipboard functionality |
| Montserrat Font | 46KB | Self-hosted typography |
| Custom CSS | 3.3KB | Application styling (minified) |
| Translation files | ~1KB each | i18n support (loaded on-demand) |

✅ **No external CDNs or tracking** - All dependencies are self-hosted for privacy and security.

📦 **Total JavaScript bundle size**: 8.9KB (previously 98KB with jQuery)

🌍 **Internationalization**: 8 languages supported (Arabic, English, French, German, Hebrew, Italian, Polish, Spanish)
- Translations loaded asynchronously on-demand
- Browser language auto-detection
- Seamless language switching without page reload

## 🚀 Quick Start

Get up and running in less than 2 minutes:

```bash
# Clone the repository
git clone https://github.com/algolia/sup3rS3cretMes5age.git
cd sup3rS3cretMes5age

# Start with Docker Compose (recommended)
make run

# Access the application
open http://localhost:8082
```

The service will start with:
- **Application**: http://localhost:8082
- **Vault dev server**: In-memory storage with an ephemeral randomly generated token (never use dev mode or root tokens in production — see [`deploy/vault-policy.hcl`](deploy/vault-policy.hcl))

`make run` generates a fresh token when `VAULT_DEV_ROOT_TOKEN_ID` is unset. Vault dev mode keeps data only in memory, so rerunning `make run` with no explicit token rotates the token and loses previously stored messages.

### Alternative: Local Build

```bash
# Generate an ephemeral local dev token
export VAULT_DEV_TOKEN="$(openssl rand -hex 24)"

# Start Vault dev server
docker run -d --name vault-dev -p 127.0.0.1:8200:8200 \
  -e VAULT_DEV_ROOT_TOKEN_ID="$VAULT_DEV_TOKEN" \
  -e VAULT_DEV_LISTEN_ADDRESS=0.0.0.0:8200 \
  hashicorp/vault:1.21.4@sha256:4e33b126a59c0c333b76fb4e894722462659a6bec7c48c9ee8cea56fccfd2569

# Build and run the application
go build -o sup3rs3cret cmd/sup3rS3cretMes5age/main.go

# Run from web/ so the static/ directory (pages, locales, assets) resolves
cd web
VAULT_ADDR=http://localhost:8200 \
VAULT_TOKEN="$VAULT_DEV_TOKEN" \
SUPERSECRETMESSAGE_HTTP_BINDING_ADDRESS=":8080" \
../sup3rs3cret
```

## Deployment

### Local Development

#### Using Make (Recommended)

```bash
make run         # Start services (Vault + App)
make logs        # View logs
make stop        # Stop services
make clean       # Remove containers
```

#### Using Docker Compose Directly

```bash
export VAULT_DEV_ROOT_TOKEN_ID="$(openssl rand -hex 24)"
docker compose -f deploy/docker-compose.yml up --build -d
```

The [Compose stack](deploy/docker-compose.yml) uses the same dev token for both containers and ignores the host’s `VAULT_TOKEN`. It defaults to an attachment limit of 786,432 bytes (768 KiB). Set `SUPERSECRETMESSAGE_MAX_FILE_BYTES` to override it, or set it to `0` to disable the attachment limit.

By default, the application runs on **port 8082** in HTTP mode: [http://localhost:8082](http://localhost:8082)

💡 You can modify `deploy/docker-compose.yml` to enable HTTPS, HTTP redirection, or change ports. See [Configuration options](#configuration-options).

### Production Deployment

The image is available at:
- **Docker Hub**: `algolia/supersecretmessage:latest`
- **Platforms**: linux/amd64, linux/arm64

Use an existing Vault server with TLS and persistent storage. Issue a dedicated orphan periodic token with Vault's stock `default` policy and [the application policy](deploy/vault-policy.hcl). If you changed the default policy or storage prefix, grant the [required permissions](#configuration-options) on the configured paths before issuing the token.

#### Docker Image

Build multi-platform images with SBOM and provenance attestations:

```bash
# Build for multiple architectures
make image
# Builds: linux/amd64, linux/arm64 with SBOM and provenance
```

#### AWS Deployment

For detailed step-by-step instructions on deploying to AWS, see our comprehensive [AWS Deployment Guide](AWS_DEPLOYMENT.md). The guide covers:

- **ECS with Fargate** (recommended) - Serverless containers with Application Load Balancer
- **EKS (Kubernetes)** - Using the provided Helm chart on Amazon EKS  
- **EC2 with Docker** - Development only, with in-memory Vault

```bash
# Build for multiple architectures
make image
# Builds: linux/amd64, linux/arm64 with SBOM and provenance
```

#### Deployment Platforms

Deploy using your preferred orchestration tool:

| Platform | Documentation |
|----------|---------------|
| Kubernetes | See [Helm Chart](#helm) below |
| AWS ECS | Use the Docker image with ECS task definition |

**Important**: Deploy alongside a production Vault server. Configure via environment variables:
- `VAULT_ADDR`: Your Vault server URL
- `VAULT_TOKEN`: Vault authentication token

See [configuration examples](#configuration-examples) below.

### 🔒 Security Notice

> ⚠️ **Critical**: Always run this service behind SSL/TLS in production. Secrets sent over HTTP are vulnerable to interception!

#### TLS Termination Options

**Option 1: Inside the Container** (Recommended for simplicity)
- Configure via environment variables
- Automatic Let's Encrypt certificates
- See [Configuration examples - TLS](#tls)

**Option 2: External Load Balancer/Reverse Proxy**
- Simpler certificate management
- Offload TLS processing
- **Ensure secure network** between proxy and container
- Examples: AWS ALB, Nginx, Traefik, Cloudflare

#### Security Best Practices

- ✅ Use HTTPS/TLS in production
- ✅ Use a production Vault server (not dev mode)
- ✅ Rotate Vault tokens regularly
- ✅ Enable rate limiting (built-in: 10 req/s, burst 20)
- ✅ Monitor Vault audit logs
- ✅ Use strong Vault policies
- ✅ Keep dependencies updated

## Helm

Create the `vault-token` Secret with the service token under the `token` key in the release namespace. Then set your Vault HTTPS address when installing the chart.

```bash
helm install supersecret ./deploy/charts/supersecretmessage \
  --set config.vault.address=https://vault.internal:8200 \
  --set config.vault.token_secret.name=vault-token
```

**Chart Details**:
- Chart Version: 0.1.0
- App Version: 0.2.5
- Includes: Deployment, Service, Ingress, HPA, ServiceAccount

For full documentation, see the [Helm Chart README](deploy/charts/README.md)

## 📡 API Reference

### Create Secret Message

**Endpoint**: `POST /secret`

**Content-Type**: `multipart/form-data`

**Parameters**:
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `msg` | string | Yes | The secret message content |
| `ttl` | string | No | Time-to-live (default: 48h, max: 168h) |
| `file` | file | No | File to upload, subject to the deployment and storage limits |

**Response**:
```json
{
  "token": "s.abc123def456",
  "filetoken": "s.xyz789uvw012",  // If file uploaded
  "filename": "secret.pdf"        // If file uploaded
}
```

**Example**:
```bash
# Text message
curl -X POST -F 'msg=This is a secret' http://localhost:8082/secret

# With custom TTL
curl -X POST -F 'msg=Short-lived secret' -F 'ttl=1h' http://localhost:8082/secret

# With file
curl -X POST -F 'msg=Check this file' -F 'file=@secret.pdf' http://localhost:8082/secret
```

### Retrieve Secret Message

**Endpoint**: `GET /secret?token=<token>`

**Parameters**:
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `token` | string | Yes | The token from POST response |

**Response**:
```json
{
  "msg": "This is a secret"
}
```

**Example**:
```bash
curl "http://localhost:8082/secret?token=s.abc123def456"
```

To keep the token out of the request URL, use `POST /secret/redeem` with `Content-Type: application/json` and a body containing a single `token` string. The JSON body can be up to 4 KiB.

Both endpoints return the same `{"msg": ...}` response and can redeem text or attachment tokens. A valid token can only be redeemed once across both endpoints. An invalid token receives HTTP `400`, and an unavailable token receives HTTP `404`.

### Health Check

**Endpoint**: `GET /health`

**Response**: `OK` (HTTP 200)

## Command Line Usage

For convenient command line integration and automation, see our comprehensive [CLI Guide](CLI.md) which includes shell functions for Bash, Zsh, Fish, and WSL.

Quick example:
```bash
# Add to your ~/.bashrc or ~/.zshrc
o() { cat "$@" | curl -sF 'msg=<-' https://your-domain.com/secret | jq -r .token | awk '{print "https://your-domain.com/getmsg?token="$1}'; }

# Usage
echo "secret message" | o
o secret-file.txt
```

## Configuration options

* `VAULT_ADDR`: address of the Vault server used for storing the temporary secrets.
* `VAULT_TOKEN`: Vault token used to authenticate to the Vault server. The token must have these capabilities, verified at startup:
  * `update` on `auth/token/create` — to mint the one-time retrieval tokens;
  * `create`/`update` **and** `read` on children of the storage prefix (e.g. `cubbyhole/*`) — to store and read the secrets (`create` covers the first write to a fresh `<prefix>/<token>` path, `update` the rest);
  * for a **renewable** token: `update` on `auth/token/renew-self` — to renew the lease.
  The token must also be either **renewable** or **non-expiring** (no TTL): a non-renewable token with a finite TTL is rejected at startup, because it would silently expire while the server is running with no lease monitoring to catch it. The token must have **unlimited uses** (`num_uses` 0 or unset): the startup checks themselves consume uses, and an exhausted token would make every request fail.
  `lookup-self`/`renew-self` access normally comes from Vault's `default` policy. `sys/capabilities-self` is optional: when denied, the startup check is skipped with a warning instead of blocking a possibly-valid deployment.
  A ready-to-use least-privilege policy is provided in [`deploy/vault-policy.hcl`](deploy/vault-policy.hcl). Avoid using a Vault root token or well-known dev defaults — the service logs a startup warning if either is detected.
  One-time retrieval tokens are minted with the `default` policy only (see `SUPERSECRETMESSAGE_VAULT_CHILD_TOKEN_POLICIES` below), so they never inherit the service token's permissions and cannot mint further tokens.
* `SUPERSECRETMESSAGE_HTTP_BINDING_ADDRESS`: HTTP binding address (e.g. `:80`).
* `SUPERSECRETMESSAGE_HTTPS_BINDING_ADDRESS`: HTTPS binding address (e.g. `:443`).
* `SUPERSECRETMESSAGE_HTTPS_REDIRECT_ENABLED`: whether to enable HTTPS redirection or not (e.g. `true`).
* `SUPERSECRETMESSAGE_TLS_AUTO_DOMAIN`: domain to use for "Auto" TLS, i.e. automatic generation of certificate with Let's Encrypt. See [Configuration examples - TLS - Auto TLS](#auto-tls).
* `SUPERSECRETMESSAGE_TLS_CERT_FILEPATH`: certificate filepath to use for "manual" TLS.
* `SUPERSECRETMESSAGE_TLS_CERT_KEY_FILEPATH`: certificate key filepath to use for "manual" TLS.
* `SUPERSECRETMESSAGE_VAULT_PREFIX`: vault prefix for secrets (default `cubbyhole/`)
* `SUPERSECRETMESSAGE_VAULT_CHILD_TOKEN_POLICIES`: comma-separated policies attached to the one-time retrieval tokens (default `default`; Vault also adds `default` unless it is disabled globally). They must not include a policy with `auth/token/create`. With a custom `SUPERSECRETMESSAGE_VAULT_PREFIX` outside cubbyhole, define a storage-only policy for the prefix, attach it to the service token as well, and list it here — e.g. an `ssm-storage` policy granting `create`/`read`/`update` on `secret/ssm/*`, with `SUPERSECRETMESSAGE_VAULT_CHILD_TOKEN_POLICIES=ssm-storage`.
* `SUPERSECRETMESSAGE_TRUSTED_PROXIES`: comma-separated list of trusted proxy IP addresses or CIDR networks (e.g. `10.0.0.1,192.168.0.0/16`). When set, clients are identified from `X-Forwarded-For` **only** for requests whose connection peer is one of these proxies; otherwise the connection peer itself is used. Leave unset when the application is directly exposed: without it, `X-Forwarded-For` is never honored, which prevents rate-limit bypass through spoofed headers. The same list decides whose `X-Forwarded-Proto` is believed by the HTTPS redirect and HSTS: private-network peers (the usual in-cluster ingress controller) are always trusted, but a proxy or load balancer connecting from a **public** address must be listed here, otherwise `SUPERSECRETMESSAGE_HTTPS_REDIRECT_ENABLED=true` redirects in a loop. That proxy must also overwrite `X-Forwarded-Proto` rather than pass the client's value through.
* `SUPERSECRETMESSAGE_MAX_FILE_BYTES`: optional integer limit in bytes for the raw attachment. Leave unset or use `0` to disable this limit. When enabled, a larger file returns HTTP `413` before either secret is stored. Browser clients can read the active `maxFileBytes` value from `GET /config`, which reports `0` when disabled.
* `SUPERSECRETMESSAGE_FRAGMENT_LINKS`: set to `true` to generate new links with the tokens and optional filename in the URL fragment. The default is `false`. `GET /config` reports this setting as the `fragmentLinks` boolean.

The HTTP body limit is 50 MiB and includes multipart overhead. Attachments grow by about one third when base64-encoded for Vault, and Vault adds its own overhead. Vault 1.21.4 defaults to 1 MiB per JSON string, which fits 768 KiB of raw attachment bytes. For larger files, verify the Vault listener’s `max_json_string_value_length` setting and storage backend alongside the HTTP body limit.

Deploy the version that reads fragment links and the body-based redemption endpoint to all instances before enabling fragment generation. Allow older cached reader scripts to expire before switching generation on. To roll back, set `SUPERSECRETMESSAGE_FRAGMENT_LINKS=false` while keeping both readers and both redemption endpoints deployed so issued links continue to work.

## Configuration examples

For local development, use [Docker Compose](#using-docker-compose-directly).

For production, inject `VAULT_TOKEN` from your secret manager and set your Vault address before choosing an HTTP or TLS configuration.

```bash
: "${VAULT_TOKEN:?Set VAULT_TOKEN from your secret manager}"
export VAULT_ADDR=https://vault.example.com
```

### Configuration types

#### Plain HTTP

```bash
export SUPERSECRETMESSAGE_HTTP_BINDING_ADDRESS=:80
```

#### TLS

##### Auto TLS

```bash
export SUPERSECRETMESSAGE_HTTPS_BINDING_ADDRESS=:443
export SUPERSECRETMESSAGE_TLS_AUTO_DOMAIN=secrets.example.com
```

##### Auto TLS with HTTP > HTTPS redirection

```bash
export SUPERSECRETMESSAGE_HTTP_BINDING_ADDRESS=:80
export SUPERSECRETMESSAGE_HTTPS_BINDING_ADDRESS=:443
export SUPERSECRETMESSAGE_HTTPS_REDIRECT_ENABLED=true
export SUPERSECRETMESSAGE_TLS_AUTO_DOMAIN=secrets.example.com
```

##### Manual TLS

```bash
export SUPERSECRETMESSAGE_HTTPS_BINDING_ADDRESS=:443
export SUPERSECRETMESSAGE_TLS_CERT_FILEPATH=/mnt/ssl/cert_secrets.example.com.pem
export SUPERSECRETMESSAGE_TLS_CERT_KEY_FILEPATH=/mnt/ssl/key_secrets.example.com.pem
```

## 🌍 Multi-Language Support

The application supports 8 languages with automatic detection and seamless switching:

### Supported Languages

| Language | Code | Translation Coverage |
|----------|------|---------------------|
| 🇸🇦 Arabic | `ar` | Complete (25 keys, right-to-left) |
| 🇬🇧 English | `en` | Complete (25 keys) |
| 🇫🇷 French | `fr` | Complete (25 keys) |
| 🇩🇪 German | `de` | Complete (25 keys) |
| 🇮🇱 Hebrew | `he` | Complete (25 keys, right-to-left) |
| 🇮🇹 Italian | `it` | Complete (25 keys) |
| 🇵🇱 Polish | `pl` | Complete (25 keys) |
| 🇪🇸 Spanish | `es` | Complete (25 keys) |

### Usage

**Automatic Detection**: The application automatically detects the user's preferred language from:
1. URL parameter: `https://example.com/?lang=fr`
2. Browser language settings
3. Defaults to English if no match

**Manual Selection**: Users can switch languages using the selector in the top-right corner.

**Features**:
- ✅ No page reload required
- ✅ Language preference persisted in URL
- ✅ Dynamic updates of all UI elements
- ✅ Translates meta tags (title, description, Open Graph) for interactive users
- ✅ Updates HTML `lang` attribute for accessibility
- ✅ Translations loaded asynchronously (only active language)

### Technical Implementation

- **ES6 Modules**: Modern JavaScript with proper import/export
- **CSP-Compliant**: All event handlers use `addEventListener()`
- **i18n System**: Centralized in `utils.js` with `data-i18n` attributes
- **Translation Files**: JSON format in `/static/locales/`
- **Size Impact**: ~1KB per language file (loaded on-demand)

### Known Limitations

- **Social media previews are not localized.** Open Graph and meta tags are
  translated client-side, but link-preview crawlers (Facebook, Slack, …) do
  not execute JavaScript, so shared links always preview the shipped English
  metadata. Fully localized previews would require server-side rendering of
  the pages' meta tags.
- **Post-deploy cache window.** HTML pages and locale files share the same
  5-minute cache TTL, but entries expire independently: a locale cached just
  before a deploy can outlive an HTML entry by a few minutes, briefly pairing
  new markup with the previous locale's strings (missing keys fall back to
  the original English text). Versioned locale URLs would eliminate this;
  the bounded window was accepted to avoid extra build machinery.

## 📸 Screenshots

### Message Creation Interface
![supersecretmsg](https://github.com/user-attachments/assets/95fa8704-118b-4a42-b4a0-4f59b82ce1d1)

*Clean, intuitive interface for creating self-destructing messages with optional file uploads and custom TTL.*

### Message Retrieval Interface
![supersecretmsg](https://github.com/user-attachments/assets/74a6ff23-b459-4ead-8c6d-13bdf15a3a65)

*Simple, secure interface for viewing self-destructing messages that are permanently deleted upon retrieval.*

## 🛠️ Development

### Prerequisites

- Go 1.27.3 or later
- Docker (for Vault dev server)
- Make (optional, for convenience)

### Setup

```bash
# Clone the repository
git clone https://github.com/algolia/sup3rS3cretMes5age.git
cd sup3rS3cretMes5age

# Download dependencies
go mod download

# Build the binary
go build -o sup3rs3cret cmd/sup3rS3cretMes5age/main.go
```

### Running Tests

```bash
# Run all tests
make test

# Or directly with go
go test ./... -v
```

### Code Quality

```bash
# Format code
gofmt -s -w .

# Lint
golangci-lint run --timeout 300s

# Static analysis
go vet ./...
```

### Project Structure

```
.
├── cmd/sup3rS3cretMes5age/    # Application entry point
│   └── main.go               # Application entry point
├── internal/                  # Core business logic
│   ├── config.go             # Configuration handling
│   ├── handlers.go           # HTTP request handlers
│   ├── server.go             # Web server setup
│   └── vault.go              # Vault integration
├── web/static/               # Frontend assets
│   ├── index.html           # Message creation page
│   ├── getmsg.html          # Message retrieval page
│   ├── index.js             # Main page logic (ES6 modules)
│   ├── getmsg.js            # Retrieval page logic (ES6 modules)
│   ├── utils.js             # i18n utilities & helpers
│   ├── application.css      # Styling
│   ├── montserrat.css       # Font-face declarations
│   ├── robots.txt           # Crawler directives
│   ├── locales-manifest.json # Generated language list (see i18n section)
│   ├── clipboard-2.0.11.min.js
│   ├── fonts/               # Self-hosted font files
│   ├── icons/               # Favicon / PWA icons
│   └── locales/             # Translation files
│       ├── ar.json          # Arabic (25 keys, RTL)
│       ├── en.json          # English (25 keys)
│       ├── fr.json          # French (25 keys)
│       ├── de.json          # German (25 keys)
│       ├── he.json          # Hebrew (25 keys, RTL)
│       ├── it.json          # Italian (25 keys)
│       ├── pl.json          # Polish (25 keys)
│       └── es.json          # Spanish (25 keys)
├── deploy/                   # Deployment configs
│   ├── Dockerfile           # Multi-stage build with security hardening
│   ├── docker-compose.yml   # Local dev stack with resource limits
│   └── charts/              # Helm chart for Kubernetes
└── Makefile                 # Build automation & minification
```

## Contributing

Contributions are welcome! 🎉

### How to Contribute

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes (`git commit -m 'Add amazing feature'`)
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

### Guidelines

- Write tests for new features
- Follow existing code style
- Update documentation as needed
- Ensure all tests pass (`make test`)
- Run linters (`golangci-lint run`)

All pull requests will be reviewed by the Algolia team.

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## 🙏 Acknowledgments

This project is built on the shoulders of giants:

- **[HashiCorp Vault](https://www.vaultproject.io/)** - Secure secret storage backend
- **[Echo](https://echo.labstack.com/)** - High performance Go web framework
- **[Let's Encrypt](https://letsencrypt.org/)** - Free SSL/TLS certificates
- **[ClipboardJS](https://clipboardjs.com/)** - Modern clipboard functionality
