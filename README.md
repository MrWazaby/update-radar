# Update Radar

Update Radar is a multi-user maintenance console for software releases, security evidence, and manually imported Linux package snapshots. It keeps deterministic severity separate from AI advisory urgency and leaves every update decision with the signed-in user.

The application never installs updates, executes remediation, enrolls hosts, or changes a decision automatically. The Bash inventory script and the web application never communicate: a user moves a JSON report between them manually.

## Architecture

- Go 1.27.4 with PocketBase 0.40.6 embedded as a library, not a separate process.
- Embedded PocketBase migrations and an embedded SQLite database; no external database.
- Vue 3.5.48, Nuxt 3.21.11, Nuxt UI 2.22.3, and TypeScript 5.9.3.
- Static Nuxt SPA with `ssr: false`, built before the Go build and embedded with `go:embed`.
- Same origin and port for the SPA and API. No runtime Node.js, npm, reverse proxy, CDN, or external asset service.
- Self-hosted IBM Plex Sans and IBM Plex Mono, local icons, light/dark semantic tokens, keyboard focus, reduced motion, and stacked mobile records.
- Static, stripped `linux/amd64` and `linux/arm64` binaries with SHA-256 checksums.

Exact tool versions are pinned in `.nvmrc`, `.go-version`, `.tool-versions`, `go.mod`, `frontend/package.json`, and `frontend/package-lock.json`.

## Repository structure

```text
main.go                         serve/superuser commands, flags, TLS, embedded SPA
migrations/                     embedded schema migrations
internal/app/                   PocketBase bootstrap, authorization, routes, ingestion, imports
internal/analysis/              OpenAI-compatible AI client, minimal input, advisory schema and cache keys
internal/inventory/             strict JSON validation, matching, embedded offline script
internal/notify/                AES-256-GCM, redaction, SSRF controls, Ntfy/Gotify delivery
internal/sources/               GitHub, Debian, retries and scheduler
internal/updates/               statuses, deduplication, severity and applicability rules
internal/version/               semantic and Debian version comparison
frontend/                       Nuxt SPA, components, types, utilities and Vitest tests
scripts/                        reproducible build, fixtures, container and clean-smoke tests
tests/fixtures/                 local inventory and source fixtures
web/                            generated SPA copied here before go build; not source
.github/workflows/              shared verification and tagged-release automation
```

## Build and run

Build-time requirements are Go 1.27.4, Node.js 22.24.0, and npm 10.9.9. The first build downloads the pinned npm and Go modules. Runtime requires none of them.

```bash
cp .env.example .env
# Edit .env and set APP_ENCRYPTION_KEY to exactly 32 bytes.
# Base64, hex, and raw-text forms are accepted.
set -a
source .env
set +a

bash scripts/build.sh
./dist/update-radar-linux-amd64 serve \
  --data-dir ./pb_data \
  --listen-address 127.0.0.1 \
  --port 8090 \
  --external-url http://127.0.0.1:8090
```

Open `http://127.0.0.1:8090` and create an account. The default listener is loopback-only. Set `UPDATE_RADAR_LISTEN_ADDRESS` deliberately when deploying to other interfaces, and use TLS or an authenticated TLS termination layer appropriate to the deployment. The application itself does not require a reverse proxy.

`APP_ENCRYPTION_KEY` is required at startup. Back it up with the data directory: losing it makes stored notification secrets undecryptable and invalidates import-preview tokens.

To create a PocketBase superuser for administrator-only scheduler control:

```bash
./dist/update-radar-linux-amd64 superuser \
  --data-dir ./pb_data \
  --email admin@example.com \
  --password 'a-long-unique-password'
```

### Reproducible release build

```bash
VERSION=v0.1.0 \
SOURCE_DATE_EPOCH="$(git log -1 --format=%ct)" \
  bash scripts/build.sh

cd dist
sha256sum -c SHA256SUMS
cd ..
bash scripts/smoke-binary.sh
```

The build runs `npm ci`, Nuxt type checking, Vitest, the static SPA build, `go test ./...`, both Go builds, and checksum verification. Nuxt bootstrap scripts and manifest timestamps are normalized during the frontend build. Two consecutive local builds produced identical frontend files and identical binary checksums.

Artifacts:

- `dist/update-radar-linux-amd64`
- `dist/update-radar-linux-arm64`
- `dist/SHA256SUMS`

### Container images

Every tag also publishes a multi-architecture image (`linux/amd64` and `linux/arm64`) to the GitHub Container Registry, built from the root `Dockerfile` by the tagged-release workflow:

```bash
docker run --rm -p 8090:8090 \
  -e APP_ENCRYPTION_KEY=<32-byte-key> \
  -e UPDATE_RADAR_LISTEN_ADDRESS=0.0.0.0 \
  -e UPDATE_RADAR_EXTERNAL_URL=http://127.0.0.1:8090 \
  -v update-radar-data:/data \
  ghcr.io/mrwazaby/update-radar:latest
```

The image runs as an unprivileged user and stores all state in `/data/pb_data`. See [docs/dokploy.md](docs/dokploy.md) for a full Dokploy deployment guide.

## Configuration

Flags override the corresponding environment defaults. Durations use Go syntax such as `30m`, `6h`, or `500ms`.

| Variable / flag | Purpose | Default |
|---|---|---|
| `APP_ENCRYPTION_KEY` | Required 32-byte key for AES-256-GCM and domain-separated preview HMAC | None; startup fails without it |
| `UPDATE_RADAR_DATA_DIR` / `--data-dir` | PocketBase data and SQLite directory | `./pb_data` |
| `UPDATE_RADAR_LISTEN_ADDRESS` / `--listen-address` | Listen address | `127.0.0.1` |
| `UPDATE_RADAR_PORT` / `--port` | Listen port | `8090` |
| `UPDATE_RADAR_EXTERNAL_URL` / `--external-url` | Public origin used for same-origin checks and script commands | Derived from the request when empty |
| `UPDATE_RADAR_URL` | Alias for the external origin | Empty |
| `UPDATE_RADAR_TLS_CERT` / `--tls-cert` | TLS certificate file | Empty |
| `UPDATE_RADAR_TLS_KEY` / `--tls-key` | TLS private-key file; required with the certificate | Empty |
| `UPDATE_RADAR_TRUSTED_PROXIES` / `--trusted-proxies` | Comma-separated proxy IPs/CIDRs allowed to supply forwarding headers | Empty; forwarding headers ignored |
| `GITHUB_TOKEN` | Optional server-side GitHub token | Empty; public API limits apply |
| `GITHUB_API_URL` | GitHub REST base URL, primarily for tests | `https://api.github.com` |
| `DEBIAN_TRACKER_URL` | Debian JSON export, primarily for tests | Official Debian Security Tracker export |
| `MISTRAL_API_KEY` | Optional server-wide Mistral key (default AI provider) | Empty; Mistral analysis unavailable |
| `MISTRAL_MODEL` | Mistral model name | `mistral-small-latest` |
| `MISTRAL_BASE_URL` | Mistral chat-completions endpoint, primarily for tests | Official Mistral endpoint |
| `MISTRAL_CONVERSATIONS_URL` | Mistral Conversations endpoint for opt-in web search, primarily for tests | `https://api.mistral.ai/v1/conversations` |
| `OPENAI_API_KEY` | Optional server-wide OpenAI key; enables the OpenAI provider for all users | Empty; OpenAI provider not configurable |
| `OPENAI_BASE_URL` | OpenAI chat-completions endpoint override, primarily for tests | `https://api.openai.com/v1/chat/completions` |
| `ALLOW_PRIVATE_NOTIFICATION_TARGETS` | Explicitly allow private/loopback receivers | `false`; metadata addresses always blocked |
| `UPDATE_RADAR_DISABLE_SCHEDULER` | Disable all background source and digest jobs | `false` |
| `UPDATE_RADAR_GITHUB_INTERVAL` | GitHub polling interval | `15m` |
| `UPDATE_RADAR_DEBIAN_INTERVAL` | Debian polling interval | `6h` |
| `UPDATE_RADAR_DIGEST_INTERVAL` | Optional digest interval | `24h` |
| `UPDATE_RADAR_SUPERUSER_EMAIL` / `--email` | Superuser email for the `superuser` command | Empty |
| `UPDATE_RADAR_SUPERUSER_PASSWORD` / `--password` | Superuser password for that command | Empty |

Tokens and keys are read only on the backend. They are never sent to the SPA, AI prompts, or notification logs. Per-user custom AI API keys are stored encrypted with AES-256-GCM, write-only like notification secrets.

## Custom API routes

All custom routes except registration and login require authentication. Standard users can access only their own records. Scheduler mutation requires a PocketBase superuser.

| Method and path | Purpose |
|---|---|
| `POST /api/v1/auth/register` | Create an account |
| `POST /api/v1/auth/session` | Set the HTTP-only session cookie and optionally issue a 30-day remembered token |
| `POST /api/v1/auth/logout` | Revoke the current auth token and clear the cookie |
| `GET /api/v1/scripts/update-radar-inventory.sh` | Download the embedded offline Bash script |
| `GET /api/v1/integrations` | Source, scheduler, encryption, and AI configuration status |
| `GET /api/v1/preferences` | Per-user AI provider/model preferences and provider availability |
| `PUT /api/v1/preferences` | Save per-user AI provider, model, base URL, and custom API key |
| `GET /api/v1/scheduler` | Scheduler health |
| `POST /api/v1/scheduler` | Pause/resume; superuser only |
| `POST /api/v1/checks` | Manual source checks with a five-minute per-product cooldown |
| `GET /api/v1/queue` | Owner-scoped queue with search and filters |
| `GET /api/v1/updates/{id}` | Release, CVE, Debian, inventory, assessment, and history evidence |
| `PATCH /api/v1/updates/{id}/state` | Reversible manual decision; Won’t do requires a note |
| `POST /api/v1/updates/bulk-state` | Apply one decision to up to 100 selected updates; per-item errors are reported |
| `POST /api/v1/updates/bulk-bump` | Bump each selected update's product to its highest selected target version, resolving older updates; per-product errors are reported |
| `POST /api/v1/updates/{id}/analysis` | Opt-in AI assessment or unavailable state |
| `POST /api/v1/updates/{id}/questions` | Ask from stored evidence or opt in to Mistral web search with citations |
| `GET /api/v1/updates/{id}/questions` | List the current user's follow-up questions and answers |
| `GET /api/v1/products` | Catalog visible to the current user |
| `POST /api/v1/products` | Create a private custom product and subscribe |
| `PATCH /api/v1/products/{id}` | Edit an owned custom product |
| `DELETE /api/v1/products/{id}` | Delete an owned custom product and its dependent data |
| `GET /api/v1/products/{id}/review` | Low-confidence, unconfirmed CVE matches |
| `PUT /api/v1/products/{id}/subscription` | Subscribe or update policies, including the release baseline version |
| `DELETE /api/v1/products/{id}/subscription` | Unsubscribe without deleting existing decisions |
| `GET /api/v1/hosts` | Manual snapshots and import history |
| `POST /api/v1/imports/preview` | Validate and match without writes; returns a 10-minute preview token |
| `POST /api/v1/imports/confirm` | Transactional new/replace import bound to user, file hash, and preview token |
| `GET /api/v1/notifications` | Channels and redacted delivery logs; never returns secrets |
| `POST /api/v1/notifications/channels` | Create an Ntfy or Gotify channel |
| `PATCH /api/v1/notifications/channels/{id}` | Update a channel or replace its write-only secret |
| `DELETE /api/v1/notifications/channels/{id}` | Delete a channel and its dependent delivery log |
| `POST /api/v1/notifications/channels/{id}/test` | Send a test and record a redacted result |

PocketBase’s `/api/collections/users/auth-with-password` handles password login. Ordinary sign-ins use browser session storage and a session cookie. **Keep me signed in for 30 days** is opt-in, uses local storage and a non-refreshable 30-day token, and should only be selected on a trusted device. Logout revokes the user’s token key and clears both storage locations. There are no host enrollment, agent registration, host callback, live telemetry, or remediation routes.

## Migrations

- `migrations/1700000000_initial.go`: owner rules, hidden secret fields, indexes, and collections for products, subscriptions, releases, vulnerabilities, product-vulnerability mappings, updates, Debian findings, update-vulnerability joins, update states, status history, hosts, host packages, inventory imports, notification channels, notification deliveries, AI assessments, and source states. PocketBase supplies the built-in `users` collection.
- `migrations/1700000002_remove_catalog.go`: removes the formerly seeded default catalog products (OpenSSL, PostgreSQL, Redis, Caddy, curl, Git, NGINX, Node.js) from existing installations; new installations start with an empty catalog and users add their own products.
- `migrations/1700000003_subscription_baseline.go`: adds the per-subscription `baseline_version` field; release updates at or below a subscription's baseline are hidden from that user's queue, states, backfill, and release notifications.
- `migrations/1700000006_ai_question_internet_search.go`: stores whether internet search was enabled for an AI question and its validated web citations.

Internal workflow values are `to_check`, `in_progress`, `done`, and `wont_do`. Every transition is written to `status_history` in the same transaction as the decision.

## Manual inventory workflow

Download the script from `/hosts`, then run it manually on the Linux host:

```bash
chmod 700 update-radar-inventory.sh
./update-radar-inventory.sh --output ./update-radar-inventory.json
```

The script supports `dpkg`, RPM, `pacman`, Snap, and Flatpak when present; skips absent managers; requires no root; uses `set -euo pipefail` and `umask 077`; writes mode `0600` JSON; and refuses overwrite without `--force`. It has no server, token, enrollment, installation, timer, daemon, callback, or remediation option and makes no outbound connection.

Copy the JSON file to the browser host and select it under **Import host inventory**. The server enforces a 2 MiB file limit, 5,000 packages, strict schema/content validation, SHA-256 deduplication, and a short-lived user/hash-bound preview token. Preview performs no writes. Confirmation requires a new or owned replacement destination and explicit selection of high-confidence subscriptions. Unknown and medium-confidence packages remain visible for review.

## Security and retention

- Owner-scoped PocketBase rules and custom-route authorization are enforced on the server.
- API writes use same-origin bearer requests. Cookie-authenticated writes also require `X-Update-Radar: 1`.
- Sign-in, registration, imports, manual checks, AI analysis/questions, and notification tests are rate limited.
- CSP, frame denial, `nosniff`, referrer policy, and HSTS when TLS is enabled are set by the backend.
- Notification secrets are write-only and encrypted with AES-256-GCM. Credentialed URLs, tokens, response bodies, and sensitive errors are redacted.
- Notification destinations are resolved and checked both before sending and while dialing. Redirects are restricted. Cloud metadata endpoints remain blocked even when private receivers are explicitly allowed.
- AI calls are backend-only and triggered manually per update from the triage detail. Minimal evidence, structured-output validation, bounded retries, and input-hash caching are used. Model output cannot alter severity, applicability, or workflow state. **Ask AI to search the internet** is a separate per-question opt-in available only with the server-wide Mistral provider. It uses the Conversations API with `store: false`; search queries can contain the question and update context, and returned HTTP(S) citations are validated and retained with the answer.
- Each user chooses their AI provider and model in **Settings → Preferences**. Mistral is the default and uses the server-wide `MISTRAL_API_KEY`. OpenAI requires the server-wide `OPENAI_API_KEY`. A custom OpenAI-compatible endpoint (Ollama, LM Studio, LiteLLM, vLLM, …) uses a per-user base URL and an optional per-user API key stored encrypted. Providers without a server key are shown as not configured and rejected on save.

There is no automatic purge job. The effective retention policy is:

| Data | Retention behavior |
|---|---|
| Catalog, releases, CVEs, Debian findings | Retained as source evidence and last-known-good data until product deletion or explicit operator database cleanup |
| Host snapshots and packages | Retained until an owned replacement overwrites the snapshot, or host/user deletion; report generation and import times remain distinct |
| Import history and hashes | Retained for deduplication and audit until host/user deletion or explicit operator cleanup |
| Decisions and history | Retained until update/product/user deletion; unsubscribing does not delete them |
| Notification channels and secrets | Retained until channel/user deletion; delivery records cascade with channel deletion |
| Delivery logs | No time-based purge; the API shows the latest 100 per channel |
| AI assessments | Cached per model until update deletion or explicit operator cleanup; no time-based expiry |
| AI questions and answers | Retained per user until update/user deletion or explicit operator cleanup |
| AI preferences and custom API keys | Retained until user deletion; custom keys are encrypted and write-only |
| Source health | Last success is preserved across failed attempts; states remain until explicit operator cleanup |

Upgrading from an NVD-enabled version runs a one-time migration that removes legacy NVD vulnerabilities, mappings, source states, and NVD-only updates. Merged updates retain their GitHub or Debian evidence and user decisions, with dedupe keys and severity recomputed from the remaining records; stale AI-derived records on affected updates are invalidated.

Operators should encrypt `pb_data` and its backups, restrict filesystem access, and define an external backup/deletion schedule appropriate to their organization.

## Verification

Local verification completed on 2026-12-21:

- `go test ./...` passed, including mocked GitHub, Debian, Mistral, Ntfy, and Gotify integration tests; cross-user denial; import preview/confirmation/deduplication/replacement; CSRF and rate limits; secret non-disclosure; Mistral unavailability; and Debian last-known-good retention.
- `npm run typecheck` passed with strict TypeScript checks.
- `npm test` passed: 5 files, 14 tests.
- Static Nuxt generation and CSP script/data externalization passed.
- ShellCheck 0.10.0 and `bash -n` passed for all shell scripts.
- Inventory fixtures passed normally and in a network namespace with no interfaces, dropped to UID 999.
- Docker fixtures passed on Ubuntu 24.04 and Fedora 41 with `--network none` and read-only root filesystems.
- Clean-binary smoke passed with an empty environment and nonexistent `PATH`: migrations, SPA fallback, security headers, registration/login, and authenticated script download all worked.
- Both architectures built as static ELF binaries and passed SHA-256 verification. Two consecutive builds were byte-identical.
- Chromium 141 review covered real registration/login and mocked evidence at 1440, 1024, 820, 768, 390, and 320 pixels, light/dark themes, mobile slideover, mobile forms, unavailable analysis, and required Won’t do notes. Axe reported zero WCAG A/AA violations on the scanned routes. There were no external requests, CSP errors, page errors, unnamed controls, or document/element overflow; the only console error was the intentional mocked Mistral 503. The skip link was first in tab order with a visible 3px outline.

Additional verification on 2026-12-30:

- PR #10: `bash scripts/build.sh` passed with 6 frontend test files and 17 tests. Live Debian source smoke checks returned `nginx` first with closer name matches ranked ahead of unrelated modules.
- PR #11: `bash scripts/build.sh` passed with 7 frontend test files and 16 tests. Mocked Conversations tests covered the default chat-completions path, opt-in `web_search`, `store: false`, citation validation and persistence, and unsupported-provider rejection. No live Mistral request was made.
- Combined PR #10 and #11: `bash scripts/build.sh` passed with 8 frontend test files and 19 tests, all Go tests, static SPA generation, both binary architectures, and checksum verification.
- White-page regression fix: disabled Nuxt's entry import map and added a build guard against inline scripts. The guard rejected the 0.0.8 output; the fixed binary passed `bash scripts/build.sh`, clean-binary smoke, and mobile Chromium registration, dashboard, navigation, and settings-route checks with no console or page errors.
- Source and UI remediation: `bash scripts/build.sh` and clean-binary smoke passed. The approximately 106 MB live Debian export parsed 317,515 release findings, and the NVD cleanup migration passed relational and idempotency fixtures. Light, dark, and 390px Chromium flows covered keyboard Debian version quick-pick, persisted baselines, delayed actions, and duplicate-submit prevention with no console errors or overflow. Rendered button contrast passed at every audited state; the lowest measured ratios were 5.37:1 in light mode and 7.06:1 in dark mode.

The CI workflow repeats these checks and uploads both binaries plus `SHA256SUMS`. The separate tag workflow reruns the same workflow, verifies checksums, generates release notes, and creates a GitHub Release with `contents: write` granted only to the release job. No live GitHub, Debian, Mistral, Ntfy, or Gotify service is used in tests.

## Remaining limitations

- The arm64 artifact was cross-compiled and checksum-verified but not executed on physical arm64 hardware.
- `npm audit` reports 0 high and 0 critical advisories, with 23 moderate advisories remaining in the Nuxt 3/Nuxt UI 2 and legacy build-tool chains. The app uses static SPA output, not the affected Nuxt server runtime or `UAuthForm`, but the build-chain advisories are not claimed to be resolved. Framework-major upgrades require a separate migration and review.
- The installed `impeccable` launcher and `design-taste-frontend` checker scripts were unavailable, so their official automated gate could not run. The Operate craft floor, design-board comparison, responsive Chromium captures, DOM overflow checks, network audit, and axe scans were completed instead; this is not reported as an official `GATE: PASS`.
- Source availability and rate limits depend on the deployment’s network and optional credentials. Failures are shown with last-known-good data rather than hidden.
