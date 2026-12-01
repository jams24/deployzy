# Deployzy — Agent Guide

Everything an agent needs to work in this repo without asking the user for context.

---

## Monorepo Layout

| Directory | What it is | Where it deploys |
|-----------|-----------|-----------------|
| `server/` | Go backend (API, tunnel server, deploy engine, proxy) | VPS via binary swap |
| `web/` | Next.js dashboard + marketing site | VPS via rsync of `.next/` |
| `cli/` | Go CLI binary source (`deployzy` command) | GitHub Releases via GoReleaser |
| `npm-package/` | npm wrapper (`deployzy` on npm) — downloads the Go binary on install | npm via CI |
| `sdk-js/` | JavaScript/TypeScript SDK (`deployzy-sdk` on npm) | npm via CI |
| `sdk-python/` | Python SDK (`deployzy` on PyPI) | PyPI via CI |
| `proto/` | Shared Go protocol types (used by both `server/` and `cli/`) | n/a |
| `homebrew-tap/` | Homebrew formula stub — **not the live tap**; GoReleaser pushes to `jams24/homebrew-deployzy` | separate repo |
| `public/` | Files that exist only in the public mirror `jams24/deployzy-cli` (README, LICENSE, go.work, install.sh, `.goreleaser.yml`, release workflow) | synced on release |
| `.github/workflows/` | CI/CD — see Release Flow below | GitHub Actions |

---

## Release Flow — ALWAYS use this, never publish manually

**Trigger: push a `v*` tag to `main`.** That's it. CI handles everything else.

```bash
# 1. Make code changes on a branch, get them merged to main first.

# 2. Bump ALL of these version strings to the same value:
#    - proto/messages.go          → var Version = "X.Y.Z"
#    - npm-package/package.json   → "version": "X.Y.Z"
#    - sdk-js/package.json        → "version": "X.Y.Z"
#    - sdk-python/pyproject.toml  → version = "X.Y.Z"

# 3. Commit, tag, push:
git add proto/messages.go npm-package/package.json sdk-js/package.json sdk-python/pyproject.toml
git commit -m "chore: bump to vX.Y.Z"
git tag vX.Y.Z
git push origin main --tags
```

### What the pipeline does automatically

**This monorepo (`jams24/deployzy`) is PRIVATE.** Only the client side is public,
in the mirror **`jams24/deployzy-cli`**. Releases are cut there.

| Where | Job | Output |
|-------|-----|--------|
| private `deployzy` | `sync-public` | `scripts/sync-public.sh vX.Y.Z` copies `cli/ proto/ npm-package/ sdk-js/ sdk-python/` + `public/*` into `deployzy-cli`, commits, pushes the same tag |
| public `deployzy-cli` | `release` (GoReleaser) | CLI binaries only (5 platforms) → GitHub release + checksums, **updates `jams24/homebrew-deployzy` Formula** |
| public `deployzy-cli` | `npm-cli` / `npm-sdk` | `deployzy@X.Y.Z` + `deployzy-sdk@X.Y.Z` on npm (OIDC trusted publishing → deployzy-cli) |
| public `deployzy-cli` | `pypi` | `deployzy@X.Y.Z` on PyPI (OIDC trusted publishing → deployzy-cli) |

Server binaries are **never** published — the server is deployed by hand (below).
`scripts/sync-public.sh` refuses to publish if `server/`, `web/`, `deploy/` etc.
end up in the tree or anything secret-looking appears. `DRY_RUN=1` previews.

### Required GitHub secrets
- private `deployzy`: `PUBLIC_REPO_TOKEN` — fine-grained PAT on `deployzy-cli` (Contents + Workflows: read & write)
- public `deployzy-cli`: `HOMEBREW_TAP_TOKEN` — write access to `jams24/homebrew-deployzy`

### Archive naming (GoReleaser)
GoReleaser produces archives named `deployzy_<os>_<arch>.tar.gz` (or `.zip` on Windows).
The npm `postinstall` script downloads exactly this pattern. **Do not rename them.**

---

## Deploying the Server Binary to VPS

The server binary is NOT handled by CI — it's a manual rsync + swap.
Do this every time `server/` changes are ready to go live.

```bash
# 1. Cross-compile
cd server
GOOS=linux GOARCH=amd64 go build -o /tmp/deployzysrv ./cmd/servermesrv/

# 2. Upload (rsync is more reliable than scp on flaky connections)
rsync -az -e "sshpass -p 'PASSWORD' ssh -o StrictHostKeyChecking=no -o ServerAliveInterval=15" \
  /tmp/deployzysrv root@169.58.235.86:/usr/local/bin/deployzysrv.new

# 3. Stop → swap → start ALL THREE services (never restart just one)
#    NOTE: use `restart` for deployzy-web, NOT `start`. See warning below.
sshpass -p 'PASSWORD' ssh root@169.58.235.86 '
  systemctl stop deployzy deployzy-texis &&
  cp /usr/local/bin/deployzysrv.new /usr/local/bin/deployzysrv &&
  cp /usr/local/bin/deployzysrv /usr/local/bin/servermesrv &&
  systemctl start deployzy deployzy-texis &&
  systemctl restart deployzy-web
'
```

**Never restart only `deployzy` or only `deployzy-texis`.**
`deployzy-texis` has `Requires=deployzy`, so restarting texis restarts deployzy.
Restart all 3 in one shot to avoid cascading failures.

**`systemctl start` on an already-running unit is a NO-OP.** In a combined
server+web deploy you only `stop` deployzy + deployzy-texis (for the binary
swap) — deployzy-web keeps running. If you then `start deployzy-web`, systemd
does nothing and the OLD Node process keeps serving the OLD `.next` even though
the new build is already on disk. The new UI silently never appears (this cost
a debugging session on 2026-07-23 — the Orphans tab was on disk but invisible).
**Always use `systemctl restart deployzy-web` after swapping the web dir**, and
verify the served bundle, not just the files on disk:
`curl -s https://deployzy.com/admin | grep -o '/_next/static/chunks/[^"]*\.js'`
then curl one of those chunks and grep for a string from your change.

## Deploying the Web Frontend to VPS

```bash
# 1. Build (must have .env.production present)
cd web
NODE_ENV=production npm run build

# 2. Stage to -next dir (rsync, NOT tar — tar silently drops .next/ on Linux)
#    IMPORTANT: the app runs in Next.js STANDALONE mode — systemd runs
#    `node server.js` from /opt/deployzy-web. The layout MUST be:
#      /opt/deployzy-web/server.js        ← from .next/standalone/
#      /opt/deployzy-web/node_modules/    ← from .next/standalone/
#      /opt/deployzy-web/.next/static/    ← from .next/static/ (NOT in standalone)
#      /opt/deployzy-web/public/          ← from public/ (NOT in standalone)
#    Rsyncing only .next/ deletes server.js and takes the whole site DOWN
#    (this happened 2026-07-19).
rsync -az -e "sshpass -p 'PASSWORD' ssh -o StrictHostKeyChecking=no -o ServerAliveInterval=30" \
  web/.next/standalone/ root@169.58.235.86:/opt/deployzy-web-next/
rsync -az -e "sshpass -p 'PASSWORD' ssh -o StrictHostKeyChecking=no -o ServerAliveInterval=30" \
  web/.next/static/ root@169.58.235.86:/opt/deployzy-web-next/.next/static/
rsync -az -e "sshpass -p 'PASSWORD' ssh -o StrictHostKeyChecking=no -o ServerAliveInterval=30" \
  web/public/ root@169.58.235.86:/opt/deployzy-web-next/public/

# 3. Verify server.js exists, then atomic swap
sshpass -p 'PASSWORD' ssh root@169.58.235.86 '
  test -f /opt/deployzy-web-next/server.js &&
  mv /opt/deployzy-web /opt/deployzy-web-old &&
  mv /opt/deployzy-web-next /opt/deployzy-web &&
  systemctl restart deployzy-web &&
  sleep 5 && systemctl is-active deployzy-web &&
  rm -rf /opt/deployzy-web-old
'
# 4. ALWAYS verify: curl -s -o /dev/null -w "%{http_code}" https://deployzy.com/
```

---

## VPS Reference

| Item | Value |
|------|-------|
| IP | `169.58.235.86` |
| SSH user | `root` |
| Go binary path | `/usr/local/bin/deployzysrv` (also symlinked as `servermesrv`) |
| Web app path | `/opt/deployzy-web` |
| Services | `deployzy`, `deployzy-texis`, `deployzy-web` |
| API port | `9081` (internal) |
| Tunnel control port | `8443` (TLS, direct — not through Cloudflare) |
| HTTP proxy port | `9080` |

---

## Tunnel Control Endpoint

The CLI connects to `ctrl.deployzy.com:8443` — a **DNS-only** Cloudflare record (not proxied).

**Why not `deployzy.com:8443`?** Port 8443 is in Cloudflare's proxied HTTPS port list.
Cloudflare intercepts TLS on that port expecting HTTP, but gets smux protocol frames → "invalid protocol" error.
`ctrl.deployzy.com` bypasses Cloudflare entirely (DNS-only A → VPS IP).

Never change the CLI default server to `deployzy.com:8443`.

---

## Cloudflare DNS

Zone ID: `e8554572439824d89a6e9d7578192acf`
Account ID: `16c36f55ebf111581bf53aadfcd971b7`
API Token: stored in systemd unit env and `secrets/` (gitignored)

Key DNS records:
- `deployzy.com` — proxied (Cloudflare)
- `*.deployzy.com` — proxied wildcard (subdomains for tunnels/apps)
- `cname.deployzy.com` — **DNS-only** A record → VPS (custom domain CNAME target)
- `ctrl.deployzy.com` — **DNS-only** A record → VPS (tunnel control endpoint)
- `database.deployzy.com` — **DNS-only** A record → VPS (DB connection strings)

When adding a new platform server, the API auto-creates a DNS-only A record
(`database-<label>.deployzy.com`) via `server/internal/cloudflare/dns.go`.

---

## Key Architectural Rules

### Database / service_host
Worker servers have a `service_host` column. Always use `server.ServiceHost` (not `server.Host`)
for connection strings and external URLs. `Host` may be a Cloudflare-proxied domain that blocks TCP.

### BYOC proxy routing
`GetProjectRouting` returns `(serverHost, port, projectID, ok)`. If `serverHost` is empty,
proxy to `127.0.0.1` (local). If non-empty, proxy to that IP (BYOC remote VPS).

### Email
All emails go through Brevo SMTP and are built in `server/internal/notify/templates.go`:
one light `layout()` (logo PNG `https://deployzy.com/email/logo.png` — never SVG, Gmail/Outlook
drop it — footer with `support@deployzy.com`) plus blocks (`h1`, `para`, `button`, `details`,
`codeBlock`…). Never send raw HTML; add a template. Every message goes out multipart (text +
HTML) with Reply-To support@. Optional mail (deploy alerts, new-repo suggestions, product
updates) must check `db.EmailOptedOut` and send a signed `s.unsubURL(user, kind)` via
`SendOneWith(..., SendOptions{ListUnsubscribe})`. Links into the dashboard use `notify.AppURL`.

### Database schema changes
Use `npx prisma db push` — NOT `prisma migrate`. Production has schema drift; migrations fail.

### Bulk DB updates
Never run broad `UPDATE`/`DELETE` without a narrow `WHERE` clause and explicit user approval.
A wide UPDATE on prod tables caused a customer outage (2026-04-15).

### pgx scan errors
Never silently continue on scan errors — one failing row hides all subsequent rows.
Always `COALESCE` nullable columns in SELECT queries.

---

## Support Email

`support@deployzy.com` — Cloudflare Email Routing forwards to `deployzy@gmail.com`.
Use this in all user-facing content (footer, billing page, landing page Team CTA).

---

## What NOT to Do

- **Don't publish npm/PyPI/Homebrew manually** — use the tag-based CI pipeline.
- **Don't put platform code, abuse-detection rules, or infra details in `cli/`, `proto/`, `npm-package/`, `sdk-*/` or `public/`** — those are published to the public `deployzy-cli` repo on every release.
- **Don't use `tar` to deploy the web build** — `--strip-components` silently drops `.next/` on Linux. Use `rsync`.
- **Don't restart only one service** — always restart all 3 (`deployzy`, `deployzy-texis`, `deployzy-web`).
- **Don't `systemctl start` deployzy-web after a deploy — use `restart`.** `start` on a running unit is a no-op; the old Node process keeps serving the old `.next`. Verify the served bundle, not the files on disk.
- **Don't use `deployzy.com:8443`** as the tunnel endpoint — it goes through Cloudflare proxy.
- **Don't add Co-Authored-By Claude trailer** to commits in this project.
- **Don't run `prisma migrate`** — use `prisma db push`.
