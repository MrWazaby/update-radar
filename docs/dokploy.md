# Deploying Update Radar with Dokploy

Update Radar ships as a single self-contained Linux binary: a Go backend with
PocketBase and SQLite embedded, plus a static Nuxt SPA embedded in the same
binary. Every tag publishes a multi-architecture container image
(`linux/amd64` and `linux/arm64`) to the GitHub Container Registry, built by
the `docker` job in [`.github/workflows/release.yml`](../.github/workflows/release.yml).

Consequences for deployment:

- **One container, one port** (`8090`). No separate database, no Node.js at
  runtime, no reverse proxy required by the app itself.
- **All state lives in one directory** (`/data/pb_data` inside the container).
  If you do not persist it, you lose everything on redeploy.
- **`APP_ENCRYPTION_KEY` is mandatory** at startup and must be backed up with
  the data. Losing it makes stored notification secrets undecryptable and
  invalidates import-preview tokens.
- The image listens on `127.0.0.1` by default, which **must be overridden** to
  `0.0.0.0` in a container or Dokploy's Traefik proxy will never reach it.

## Prerequisites

- A VPS (amd64 or arm64, 2 GB RAM minimum) with
  [Dokploy installed](https://docs.dokploy.com).
- A domain (for example `radar.example.com`) with an **A record pointing to
  your VPS IP**.
- Ports 80/443 open inbound; outbound 443 open (the app polls GitHub and the
  Debian security tracker).

## Option A — Deploy the prebuilt image (recommended)

No build happens on your VPS; Dokploy pulls a published image.

Available tags:

| Tag | Published by | Purpose |
|---|---|---|
| `dev` | Every push to `main` (CI workflow) | Latest development build; use this to track `main` without building on your VPS |
| `sha-<short-sha>` | Every push to `main` (CI workflow) | Immutable snapshot of a specific commit |
| `latest` | Tagged releases | Latest stable release |
| `vX.Y.Z` | Tagged releases | Exact stable release |

1. Dokploy dashboard → **Create Project** (for example `update-radar`) →
   **Create Service** → **Application**.
2. **Provider: Docker** → image `ghcr.io/mrwazaby/update-radar`, tag `dev`
   (to track `main`) or `latest` / `vX.Y.Z` (for stable releases).
3. If the package is private, fill in the registry credentials: your GitHub
   username and a personal access token with `read:packages`. Packages
   published by the workflows inherit the repository's visibility; you can
   also change the package visibility in the GitHub package settings.
4. Continue with [Environment variables](#environment-variables),
   [Port, domain, and HTTPS](#port-domain-and-https), and
   [Persistent storage](#persistent-storage) below.

## Option B — Build from the Git repository

Use this if you want Dokploy to build every deployment from source instead of
pulling a published image. The repository root contains a multi-stage
`Dockerfile` that builds the SPA, embeds it into the Go binary, and produces a
minimal non-root runtime image.

1. **Create Service** → **Application** → **Provider: Git** → repository
   `MrWazaby/update-radar`, branch `main`.
2. **Build type: Dockerfile**, Dockerfile path `./Dockerfile`.
3. Continue with the sections below. Building on the VPS needs roughly 4 GB of
   RAM (or swap) for `npm ci` and the Go build.

## Environment variables

In **Environment**, add:

| Variable | Value | Why |
|---|---|---|
| `APP_ENCRYPTION_KEY` | Output of `openssl rand -hex 32` on your machine | **Required.** 32-byte key; store it in your password manager |
| `UPDATE_RADAR_DATA_DIR` | `/data/pb_data` | Points state at the persistent volume (already the image default) |
| `UPDATE_RADAR_LISTEN_ADDRESS` | `0.0.0.0` | **Critical.** The default `127.0.0.1` makes the app unreachable via Traefik |
| `UPDATE_RADAR_PORT` | `8090` | Matches the exposed port |
| `UPDATE_RADAR_EXTERNAL_URL` | `https://radar.example.com` | Exact public origin used for same-origin/CSRF checks. Must match the domain exactly: `https`, no trailing slash |
| `UPDATE_RADAR_TRUSTED_PROXIES` | `172.16.0.0/12,10.0.0.0/8,192.168.0.0/16` | Lets the app trust `X-Forwarded-*` headers coming from Traefik on Docker networks |
| `GITHUB_TOKEN` | *(optional)* | Raises GitHub API rate limits for release polling |
| `MISTRAL_API_KEY` | *(optional)* | Enables the opt-in AI advisory assessment feature (default provider) |
| `OPENAI_API_KEY` | *(optional)* | Lets users pick OpenAI as their AI provider in Settings → Preferences |

AI analysis is opt-in per user. Each user chooses their provider and model in
**Settings → Preferences**: Mistral (default, uses `MISTRAL_API_KEY`), OpenAI
(requires `OPENAI_API_KEY`), or a custom OpenAI-compatible endpoint (Ollama,
LM Studio, LiteLLM, vLLM) with a per-user URL and optional encrypted API key.
Users can also ask follow-up questions about an update after running an
analysis. Answers use the evidence shown on the update page by default. With
the server-wide Mistral provider, **Ask AI to search the internet** can be
selected per question; search queries can include the question and update
context, and returned citations are shown with the answer.

Do **not** set `UPDATE_RADAR_TLS_CERT` / `UPDATE_RADAR_TLS_KEY` — Traefik
terminates TLS for you.

## Port, domain, and HTTPS

1. **Ports**: container port `8090` (no host port binding needed).
2. **Domains** → **Add domain**: host `radar.example.com`, container port
   `8090`, enable **HTTPS**. Dokploy issues a Let's Encrypt certificate via
   Traefik automatically.

## Persistent storage

**Volumes** → **Add volume**:

- **Name:** `update-radar-data`
- **Container path:** `/data`

The image runs as an unprivileged user and pre-creates `/data` with matching
ownership, so a fresh named volume initializes with correct permissions.
Skipping this step is the most common mistake: every redeploy would wipe
accounts and data.

## Deploy and initialize

1. Click **Deploy**. With Option A this takes seconds; with Option B the first
   build takes several minutes.
2. Open `https://radar.example.com` and **register your account** via the
   normal sign-up page.
3. Optionally create a PocketBase **superuser** (needed for scheduler
   pause/resume control). SSH into the VPS, then:

```bash
docker ps   # find the update-radar container name
docker exec -it <container> /app/update-radar superuser \
  --data-dir /data/pb_data \
  --email admin@example.com \
  --password 'a-long-unique-password'
```

`docker exec` reuses the container's environment, so `APP_ENCRYPTION_KEY`
(also required by this command) is picked up automatically from the
Environment tab.

Embedded migrations apply automatically at every startup — nothing to run
manually.

## Updating the app

- **Option A with `dev` tag:** push to `main`. The CI workflow builds and
  pushes a new `:dev` image. In Dokploy, click **Redeploy** — it pulls the
  fresh `:dev` image. No VPS build needed.
- **Option A with release tags:** tag a new release
  (`git tag v0.2.0 && git push origin v0.2.0`). The tag workflow verifies the
  build, creates the GitHub Release, and pushes the new image. In Dokploy,
  either pull the new `latest` and redeploy, or change the image tag to the
  new version and redeploy.
- **Option B:** push to `main`, then click **Redeploy** in Dokploy (or enable
  auto-deploy in the Git settings). The VPS builds from source.

Data persists in the volume in all cases.

## Backups

Back up **both** the volume and `APP_ENCRYPTION_KEY`; neither is useful alone.
Example manual volume backup on the host:

```bash
docker run --rm -v update-radar-data:/data:ro -v "$PWD":/backup \
  alpine tar czf /backup/update-radar-data-$(date +%F).tgz -C /data .
```

Schedule this (cron or Dokploy's backup feature) and copy the archives
off-server.

## Security notes

- **Registration is open by default** — anyone who reaches the URL can create
  an account. For a private instance, put a Traefik basic-auth middleware
  (Dokploy **Middlewares**) in front of the domain, or restrict access at the
  firewall/VPN level.
- The app sets HSTS only when it serves TLS itself; behind Traefik, add a
  headers middleware if you want HSTS.
- Notification secrets are encrypted with `APP_ENCRYPTION_KEY` and are
  write-only; the key must never be changed after data exists.

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| 502 Bad Gateway from Dokploy | `UPDATE_RADAR_LISTEN_ADDRESS` still `127.0.0.1` → set `0.0.0.0` |
| Container exits at startup | `APP_ENCRYPTION_KEY` missing or not exactly 32 bytes |
| CSRF / same-origin errors on login or imports | `UPDATE_RADAR_EXTERNAL_URL` does not exactly match the browser origin |
| Data gone after redeploy | Volume not mounted at `/data`, or `UPDATE_RADAR_DATA_DIR` does not point inside it |
| Permission denied on `/data` | Volume was created before the image defined ownership; recreate the volume |
| Image pull fails with 403/401 | Package is private; add GHCR credentials or make the package public |
| Sources show stale/failed data | Outbound 443 blocked, or DNS issues; optionally add `GITHUB_TOKEN` for GitHub rate limits |
| Option B build fails at the frontend step | Builder needs ~4 GB RAM; upgrade the VPS or add swap |
| Option B build hangs on `npm ci` | The Dockerfile must use the pinned Node.js version (`22.24.0`). Pull the latest image or redeploy after updating the repository — older Dockerfile revisions used a newer Node whose bundled npm could stall on the lockfile. Also ensure outbound HTTPS (443) to `registry.npmjs.org` is open on the VPS |
