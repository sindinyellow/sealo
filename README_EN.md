# Sealo — Open-Source Anti-Poaching WhatsApp AI-SCRM

[简体中文](README.md) | [English](README_EN.md)

[![CI](https://github.com/sindinyellow/sealo/actions/workflows/ci.yml/badge.svg)](https://github.com/sindinyellow/sealo/actions/workflows/ci.yml)
[![Live Demo](https://img.shields.io/badge/Live%20Demo-sealo.sindir.org-2563EB?style=flat)](https://sealo.sindir.org/cloud)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go)](go.mod)
[![React](https://img.shields.io/badge/React-18-61DAFB?logo=react)](web/package.json)

> **Positioning**: A **100% open-source (MIT), self-hosted, seat-unlimited & channel-unlimited WhatsApp Anti-Poaching AI-SCRM** built for cross-border trade and global sales teams.  
> **Core Mission**: *Seal the Deal, Seal Your Assets.* — Protect customer ownership, prevent off-platform payment diversion, and reduce account ban risks.

> ☁️ **Live Online Demo (No Setup Required)**: [https://sealo.sindir.org/cloud](https://sealo.sindir.org/cloud)  
> Click **Instant Trial** or create an account to spin up your own physically isolated Sealo instance and database. Try QR login directly or enable **Sandbox Simulation** in System Settings for a zero-phone walkthrough.

---

## Two Practical Operating Modes

1. **Mode 1 (B2B / Custom Orders): Main Company Number + Bound Sales Phones + Real-Time Audit**
   * Leads enter via the company's main WhatsApp number and are registered in CRM first. Assigned reps can follow up on their bound work/personal WhatsApp phones (ideal for off-hours replies across time zones and WhatsApp voice/video calls).
   * Mobile messages sync back within ~1s for payment-hijack auditing, instant device-logout alerts, and anti-revoke message retention.
2. **Mode 2 (B2C / High-Turnover Support): Shared Company Numbers + Web Workbench + Contact Masking**
   * Company phones stay locked in custody while agents operate exclusively through the Sealo web inbox.
   * Non-whitelisted payment addresses/links are blocked **before** sending, and customer phone numbers/emails are dynamically masked for non-admin agents.

---

## Key Capabilities

* **MIT Licensed & Zero Limits**: Unlimited WhatsApp channels, unlimited agent seats, no license keys or paywalls.
* **Dual WhatsApp Engines in One Go Binary**:
  * **Personal / Business QR (`whatsmeow`)**: Native Go multi-device client with per-channel SOCKS5/HTTP proxy isolation, **Hard Circuit Breaker** (never falls back to the host server IP if a proxy drops), online proxy hot-swap, and History Sync. *(Unofficial protocol; evaluate WhatsApp ToS risks before use.)*
  * **Official WABA Cloud API**: Meta WhatsApp Business Cloud API with HMAC webhook verification, 24-hour customer service window tracking, and template messaging.
* **Cross-Channel Identity Resolution**: Dedicated `contact_identity` mapping merges phone-number JIDs and WhatsApp privacy LIDs into a unified customer timeline, including WhatsApp group chat sync.
* **Sealo Shield (Anti-Poaching Guard)**:
  * **Corporate Payment Whitelist**: Pre-send blocking on workbench messages and 1-second post-send alerts on mobile-synced messages (crypto wallets, PayPal/emails, payment links, IBAN/bank numbers, while exempting logistics tracking URLs).
  * **Dynamic Contact Masking**: Masks customer phone numbers and emails (both fields and message text/translations) for non-admin seats.
  * **Anti-Revoke Black Box**: Preserves deleted/recalled messages and highlights them in the admin audit trail.
* **AI Bilingual Inbox, RAG & Copilot**:
  * OpenAI / DeepSeek compatible real-time bidirectional translation, hybrid multilingual knowledge-base RAG, debounced human-like auto-reply harness, and admin/agent workspace Copilot.
* **Single-Binary & Flexible Storage**:
  * `//go:embed` packages the React 18 SPA inside one executable; supports zero-config SQLite (WAL) or PostgreSQL, plus local disk or Aliyun OSS presigned media storage.

---

## Quick Start

### Option A: Docker Compose (Recommended)

```bash
git clone https://github.com/sindinyellow/sealo.git
cd sealo
cp .env.example .env
docker compose up -d --build
```

Open `http://localhost:8080` and complete the initial admin setup wizard.

To run with PostgreSQL instead of SQLite:
```bash
docker compose --profile postgres up -d --build
```

### Option B: Build Single Binary from Source

**Prerequisites**: Go `1.26+`, Node.js `22+`, and `pnpm` (`11+`).

```bash
# Linux / macOS
make build
./bin/sealo
```

```powershell
# Windows (PowerShell)
.\build.ps1
.\bin\sealo.exe
```

Run tests and checks:
```bash
make lint
make test
```
```powershell
$env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
go vet ./...
go test -count=1 ./...
pnpm --dir web exec tsc --noEmit
node web/tests/run_ui_tests.mjs
```

### Option C: 30-Second Zero-Phone Sandbox Demo

Try the entire anti-poaching workflow without connecting a real WhatsApp account:
1. Start Sealo and complete the setup wizard.
2. Go to **System Settings -> Workspace Security** and enable **Sandbox Simulation**.
3. Open **Alerts & Simulation** to trigger end-to-end scenarios: inbound lead, LID cross-channel merge, pre-send payment block, mobile USDT hijack alert, anti-revoke evidence capture, device kick alert, and proxy hard circuit breaker.

---

## Configuration & Security Best Practices

See [`.env.example`](.env.example) for all environment variables:

| Variable | Default | Description |
| --- | --- | --- |
| `SEALO_HTTP_ADDR` | `:8080` | HTTP listen address |
| `SEALO_DATA_DIR` | `./data` | Persistent directory for DBs, media, and auto-generated `.jwt_secret` |
| `SEALO_DB_DRIVER` | `sqlite` | `sqlite` (WAL mode) or `postgres` |
| `SEALO_DB_DSN` | `./data/sealo.db` | SQLite file path or PostgreSQL DSN |
| `SEALO_WA_STORE_DSN` | `./data/wa_store.db` | WhatsApp multi-device session store path |
| `SEALO_JWT_SECRET` | *(auto-generated)* | Explicit 32+ char JWT signing secret for production |
| `SEALO_ALLOWED_ORIGINS` | *(same-host + localhost)* | Comma-separated CORS & WebSocket origin allowlist (e.g. `https://crm.example.com`) |
| `SEALO_NO_BROWSER` | *(empty)* | Set to `1` on servers to disable auto-opening the browser on Windows |
| `SEALO_BIND_IP` / `SEALO_PORT` | `0.0.0.0` / `8080` | Host bind IP and port used by `docker-compose.yml` |

### Production Checklist
- Put Sealo behind a TLS reverse proxy (Caddy / Nginx), bind `SEALO_BIND_IP=127.0.0.1`, and set `SEALO_ALLOWED_ORIGINS`.
- Health probes are available at `GET /healthz` and `GET /api/v1/health`.
- Login endpoint (`/api/v1/auth/login`) enforces a sliding-window rate limiter (`429 Too Many Requests` after repeated failures).
- Back up SQLite safely using `sqlite3 data/sealo.db ".backup /backups/sealo_$(date +%F).db"`.
- Never log in to the same QR-paired WhatsApp account from two separate Sealo instances simultaneously.

---

## Contributing & Security

* Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md).
* Please report security vulnerabilities privately as described in [SECURITY.md](SECURITY.md).
* Licensed under the [MIT License](LICENSE).
