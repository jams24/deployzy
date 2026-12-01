export interface DocPage {
  slug: string;
  title: string;
  description: string;
  category: string;
  icon?: string;
  content: string;
}

export interface DocCategory {
  name: string;
  icon: string;
  pages: { slug: string; title: string }[];
}

export const categories: DocCategory[] = [
  {
    name: "Getting Started",
    icon: "rocket",
    pages: [
      { slug: "introduction", title: "Introduction" },
      { slug: "quickstart", title: "Quickstart" },
      { slug: "installation", title: "Installation" },
      { slug: "authentication", title: "Authentication" },
    ],
  },
  {
    name: "CLI",
    icon: "terminal",
    pages: [
      { slug: "cli/http", title: "deployzy http" },
      { slug: "cli/tcp", title: "deployzy tcp" },
      { slug: "cli/tls", title: "deployzy tls" },
      { slug: "cli/start", title: "deployzy start" },
      { slug: "cli/deploy", title: "deployzy deploy" },
      { slug: "cli/login", title: "deployzy login" },
      { slug: "cli/config", title: "Configuration" },
    ],
  },
  {
    name: "API Reference",
    icon: "code",
    pages: [
      { slug: "api/overview", title: "Overview" },
      { slug: "api/auth", title: "Auth Endpoints" },
      { slug: "api/tunnels", title: "Tunnels" },
      { slug: "api/domains", title: "Domains" },
      { slug: "api/keys", title: "API Keys" },
      { slug: "api/projects", title: "Projects & Deploys" },
      { slug: "api/ai-builder", title: "AI Builder & Agent" },
      { slug: "api/email-verify", title: "Email Verification" },
      { slug: "api/templates", title: "Templates" },
      { slug: "api/databases", title: "Databases" },
      { slug: "api/inspection", title: "Inspection" },
    ],
  },
  {
    name: "SDKs",
    icon: "package",
    pages: [
      { slug: "sdks/javascript", title: "JavaScript / TypeScript" },
      { slug: "sdks/python", title: "Python" },
    ],
  },
  {
    name: "Guides",
    icon: "book",
    pages: [
      { slug: "guides/custom-domains", title: "Custom Domains" },
      { slug: "guides/webhooks", title: "Webhook Testing" },
      { slug: "guides/deploy-from-ci", title: "Deploy from CI" },
      { slug: "guides/byoc", title: "Bring Your Own Server" },
    ],
  },
];

// Flatten for navigation
export const allPages = categories.flatMap((cat) =>
  cat.pages.map((p) => ({ ...p, category: cat.name }))
);

// Top-level doc tabs (Brimble-style). The sidebar shows one tab's sections at a
// time; Documentation / API Reference / SDKs switch between groups of categories
// above it. The active tab is derived from the current page's category, so tabs
// are plain links with no local state.
export interface DocTab {
  name: string;
  categories: string[];
}

export const docTabs: DocTab[] = [
  { name: "Documentation", categories: ["Getting Started", "CLI", "Guides"] },
  { name: "API Reference", categories: ["API Reference"] },
  { name: "SDKs", categories: ["SDKs"] },
];

export function getTabForCategory(category?: string): DocTab {
  return docTabs.find((t) => !!category && t.categories.includes(category)) ?? docTabs[0];
}

export function firstSlugOfTab(tab: DocTab): string {
  const firstCat = categories.find((c) => c.name === tab.categories[0]);
  return firstCat?.pages[0]?.slug ?? "introduction";
}

export function getDoc(slug: string): DocPage | null {
  return docs[slug] || null;
}

export function getAdjacentPages(slug: string) {
  const idx = allPages.findIndex((p) => p.slug === slug);
  return {
    prev: idx > 0 ? allPages[idx - 1] : null,
    next: idx < allPages.length - 1 ? allPages[idx + 1] : null,
  };
}

export interface DocSearchHit {
  slug: string;
  title: string;
  category: string;
  description: string;
  snippet: string;
}

// Full-text-ish search over every doc's title, description and body. Ranks
// title matches first, then description, then body; returns a short snippet
// centred on the match so results are scannable. Runs client-side (the whole
// docs set already ships in the bundle) — no network, instant as you type.
export function searchDocs(query: string, limit = 12): DocSearchHit[] {
  const q = query.trim().toLowerCase();
  if (q.length < 2) return [];
  const hits: (DocSearchHit & { rank: number })[] = [];
  for (const p of allPages) {
    const doc = docs[p.slug];
    if (!doc) continue;
    const title = doc.title.toLowerCase();
    const desc = doc.description.toLowerCase();
    const body = doc.content.toLowerCase();
    const inTitle = title.includes(q);
    const inDesc = desc.includes(q);
    const bodyIdx = body.indexOf(q);
    if (!inTitle && !inDesc && bodyIdx < 0) continue;
    let snippet = doc.description;
    if (bodyIdx >= 0 && !inTitle && !inDesc) {
      const start = Math.max(0, bodyIdx - 36);
      snippet =
        (start > 0 ? "…" : "") +
        doc.content.slice(start, bodyIdx + q.length + 64).replace(/[`#>*\n|]/g, " ").replace(/\s+/g, " ").trim() +
        "…";
    }
    hits.push({
      slug: p.slug,
      title: doc.title,
      category: p.category,
      description: doc.description,
      snippet,
      rank: inTitle ? 0 : inDesc ? 1 : 2,
    });
  }
  hits.sort((a, b) => a.rank - b.rank);
  return hits.slice(0, limit).map(({ rank, ...h }) => h);
}

// Raw markdown for a page (used by the "Copy page" / "Open in ChatGPT" actions).
export function getDocMarkdown(slug: string): string {
  const doc = docs[slug];
  if (!doc) return "";
  return `# ${doc.title}\n\n${doc.description}\n\n${doc.content}`;
}

// ─────────────────────────────────────────────────────────
// Page content
// ─────────────────────────────────────────────────────────

const docs: Record<string, DocPage> = {
  introduction: {
    slug: "introduction",
    title: "Deployzy Documentation",
    description: "Deploy apps from GitHub, run managed databases, and give your localhost a public URL — from one platform and one CLI.",
    category: "Getting Started",
    content: `Deployzy is a platform for shipping software without managing servers. Connect a repository or run one command, and Deployzy builds it, runs it, and puts it on a public URL with TLS. The same CLI turns any port on your machine into a public tunnel.

This site is for developers using Deployzy. If you're new, start with the [Quickstart](/docs/quickstart).

## Get started

:::cards 3
- [Quickstart](/docs/quickstart) A live public URL for your localhost in under 60 seconds.
- [Install the CLI](/docs/installation) npm, Homebrew, or a one-line install script.
- [Deploy from the CLI](/docs/cli/deploy) Ship a project to production with one command.
- [Test webhooks](/docs/guides/webhooks) Receive Stripe, GitHub, or Slack webhooks on localhost.
- [Custom domains](/docs/guides/custom-domains) Point your own domain at an app or tunnel, with automatic TLS.
- [Bring your own server](/docs/guides/byoc) Run projects on a VPS you already own.
:::

## Explore

:::cards 2
- terminal [CLI](/docs/cli/http) HTTP, TCP, and TLS tunnels, deploys, login, and config.
- code [API reference](/docs/api/overview) Tunnels, domains, projects, databases, and keys over REST.
- package [SDKs](/docs/sdks/javascript) Official clients for JavaScript/TypeScript and Python.
- sparkles [AI Builder & Agent](/docs/api/ai-builder) Describe an app and get it built and deployed.
- database [Databases](/docs/api/databases) Managed Postgres, Redis, MongoDB, and MySQL.
- search [Request inspection](/docs/api/inspection) Watch and replay every request that hits a tunnel.
:::

## How it works

\`\`\`
Internet → Deployzy Server → Encrypted Tunnel (smux/TLS) → CLI → Your Local Service
\`\`\`

1. You run \`deployzy http 3000\` on your machine
2. The CLI opens an encrypted connection to the Deployzy server
3. The server assigns a public URL like \`https://abc123.deployzy.com\`
4. Anyone visiting that URL is routed through the tunnel to your local port 3000

## Tunnel types

| Type | Command | Use case |
|------|---------|----------|
| **HTTP** | \`deployzy http 3000\` | Web apps, APIs, webhooks |
| **TCP** | \`deployzy tcp 5432\` | Databases, game servers, SSH |
| **TLS** | \`deployzy tls 443\` | TLS passthrough (no termination) |

## Where things live

| Surface | URL |
|---------|-----|
| Dashboard | \`https://app.deployzy.com\` |
| API | \`https://api.deployzy.com/api/v1\` |
| Status | \`https://status.deployzy.com\` |
| Your deployed apps | \`https://<name>.deployzy.app\` |
| Your tunnels | \`https://<subdomain>.deployzy.com\` |
| CLI & SDK source | \`https://github.com/jams24/deployzy-cli\` |

## Help

If something in these docs is wrong, out of date, or missing, email [support@deployzy.com](mailto:support@deployzy.com) or ask on [Telegram](https://t.me/deployzy).`,
  },

  quickstart: {
    slug: "quickstart",
    title: "Quickstart",
    description: "Get a tunnel running in under 60 seconds.",
    category: "Getting Started",
    content: `## 1. Install the CLI

\`\`\`bash
# npm (recommended)
npm install -g deployzy

# Homebrew (macOS/Linux)
brew install jams24/deployzy/deployzy

# Or download directly
curl -fsSL https://raw.githubusercontent.com/jams24/deployzy-cli/main/install.sh | sh
\`\`\`

## 2. Log in

\`\`\`bash
# Opens your browser to sign in with Google
deployzy login
\`\`\`

Or use an API key from your [dashboard](https://deployzy.com/api-keys):

\`\`\`bash
deployzy authtoken sm_live_your_key_here
\`\`\`

## 3. Start a tunnel

\`\`\`bash
deployzy http 3000
\`\`\`

That's it. You'll see:

\`\`\`
  Deployzy — Expose localhost to the world
  ──────────────────────────────────────────

  ● Connected

  Version  1.0.0
  OS       darwin/arm64
  Inspect  http://127.0.0.1:4040

  HTTP  https://a1b2c3d4.deployzy.com → localhost:3000

  Press Ctrl+C to stop
\`\`\`

Your local server is now live at the public URL. Open the Inspector at \`http://127.0.0.1:4040\` to watch requests flow through in real-time.

> [!TIP]
> Add \`--subdomain myapp\` to get a custom subdomain like \`https://myapp.deployzy.com\`.`,
  },

  installation: {
    slug: "installation",
    title: "Installation",
    description: "Install the Deployzy CLI on any platform.",
    category: "Getting Started",
    content: `> [!TIP]
> \`npm install -g deployzy\` is the fastest path. Prefer Homebrew or a one-line shell script? Both are just below.

## npm (recommended)

Works on macOS, Linux, and Windows with Node.js 16+:

\`\`\`bash
npm install -g deployzy
\`\`\`

## Homebrew

macOS and Linux:

\`\`\`bash
brew install jams24/deployzy/deployzy
\`\`\`

## Shell script

Auto-detects your OS and architecture:

\`\`\`bash
curl -fsSL https://raw.githubusercontent.com/jams24/deployzy-cli/main/install.sh | sh
\`\`\`

## Manual download

Download pre-built binaries from [GitHub Releases](https://github.com/jams24/deployzy-cli/releases):

| Platform | Architecture | File |
|----------|-------------|------|
| macOS | Apple Silicon | \`deployzy_darwin_arm64.tar.gz\` |
| macOS | Intel | \`deployzy_darwin_amd64.tar.gz\` |
| Linux | x86_64 | \`deployzy_linux_amd64.tar.gz\` |
| Linux | ARM64 | \`deployzy_linux_arm64.tar.gz\` |
| Windows | x86_64 | \`deployzy_windows_amd64.zip\` |
| Windows | ARM64 | \`deployzy_windows_arm64.zip\` |

## Verify

\`\`\`bash
deployzy version
\`\`\`

> [!NOTE]
> The npm and Homebrew installs add \`deployzy\` to your PATH automatically. For a manual download, move the binary into a directory on your PATH.`,
  },

  authentication: {
    slug: "authentication",
    title: "Authentication",
    description: "How to authenticate with Deployzy.",
    category: "Getting Started",
    content: `There are three ways to authenticate with the CLI:

## 1. Browser login (recommended)

Opens your browser to sign in with Google:

\`\`\`bash
deployzy login
\`\`\`

This saves a JWT token to \`~/.deployzy/authtoken\` automatically. You only need to do this once.

## 2. API key

Get an API key from your [dashboard](https://deployzy.com/api-keys), then:

\`\`\`bash
deployzy authtoken sm_live_your_key_here
\`\`\`

API keys are useful for:
- CI/CD pipelines
- Shared machines
- Programmatic access via SDKs

> [!IMPORTANT]
> Treat API keys like passwords — they grant full account access. Never commit them to git; use environment variables or a secrets manager.

## 3. Email + password

\`\`\`bash
deployzy login:email --email you@example.com --password yourpassword
\`\`\`

## How it works

- \`deployzy login\` saves a JWT token (expires in 24 hours, auto-refreshes)
- \`deployzy authtoken\` saves an API key (never expires unless revoked)
- Both are stored at \`~/.deployzy/authtoken\`
- The CLI reads this file automatically on every command

## For SDKs

Pass your API key directly:

\`\`\`typescript
import { Deployzy } from 'deployzy-sdk';
const client = new Deployzy({ authtoken: 'sm_live_...' });
\`\`\`

\`\`\`python
from deployzy import Deployzy
client = Deployzy(authtoken="sm_live_...")
\`\`\``,
  },

  "cli/http": {
    slug: "cli/http",
    title: "deployzy http",
    description: "Expose a local HTTP server to the internet.",
    category: "CLI",
    content: `\`\`\`bash
deployzy http [port] [flags]
\`\`\`

Creates an HTTP tunnel to expose a local web server.

## Examples

\`\`\`bash
# Basic — expose port 3000
deployzy http 3000

# Custom subdomain
deployzy http 3000 --subdomain myapp

# With basic auth
deployzy http 8080 --auth "user:password"

# Disable request inspection
deployzy http 3000 --inspect=false

# Full address instead of just port
deployzy http localhost:8080
\`\`\`

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| \`--subdomain\` | random | Custom subdomain (\`myapp.deployzy.com\`) |
| \`--hostname\` | — | Custom domain (\`api.example.com\`) |
| \`--auth\` | — | Basic auth (\`user:pass\`) |
| \`--inspect\` | \`true\` | Enable request inspection |
| \`--inspector-addr\` | \`127.0.0.1:4040\` | Local inspector address |
| \`--name\` | — | Tunnel name/label |

## Request inspection

When inspection is enabled (default), every request is captured and viewable at:
- **Local inspector**: \`http://127.0.0.1:4040\`
- **Dashboard**: \`https://deployzy.com/inspector\``,
  },

  "cli/tcp": {
    slug: "cli/tcp",
    title: "deployzy tcp",
    description: "Expose a local TCP service to the internet.",
    category: "CLI",
    content: `\`\`\`bash
deployzy tcp [port] [flags]
\`\`\`

Creates a TCP tunnel for any TCP-based service — databases, game servers, SSH, etc.

## Examples

\`\`\`bash
# Expose PostgreSQL
deployzy tcp 5432

# Expose MySQL with specific remote port
deployzy tcp 3306 --remote-port 33060

# Expose Redis
deployzy tcp 6379 --name redis
\`\`\`

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| \`--remote-port\` | auto (10000-60000) | Request a specific public port |
| \`--name\` | — | Tunnel name/label |

## Output

\`\`\`
  TCP  tcp://deployzy.com:10000 → localhost:5432
\`\`\`

Connect from anywhere: \`psql -h deployzy.com -p 10000 -U myuser mydb\``,
  },

  "cli/tls": {
    slug: "cli/tls",
    title: "deployzy tls",
    description: "TLS passthrough tunnel.",
    category: "CLI",
    content: `\`\`\`bash
deployzy tls [port] [flags]
\`\`\`

Creates a TLS passthrough tunnel. Traffic is forwarded without decryption — the server peeks at the SNI (Server Name Indication) field to route it, but never sees the plaintext.

## Examples

\`\`\`bash
deployzy tls 443
deployzy tls 8443 --subdomain secure
\`\`\`

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| \`--subdomain\` | random | Custom subdomain |
| \`--hostname\` | — | Custom domain |
| \`--name\` | — | Tunnel name/label |`,
  },

  "cli/start": {
    slug: "cli/start",
    title: "deployzy start",
    description: "Start tunnels from a configuration file.",
    category: "CLI",
    content: `\`\`\`bash
deployzy start [flags]
\`\`\`

Starts all tunnels defined in a YAML configuration file. Useful for running multiple tunnels at once.

## Examples

\`\`\`bash
# Use default config (~/.deployzy/deployzy.yml)
deployzy start

# Use custom config
deployzy start --config ./deployzy.yml
\`\`\`

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| \`-c, --config\` | \`~/.deployzy/deployzy.yml\` | Config file path |

## Auto-reconnect

\`deployzy start\` automatically reconnects if the connection drops, with exponential backoff (1s → 60s max).`,
  },

  "cli/login": {
    slug: "cli/login",
    title: "deployzy login",
    description: "Authenticate via browser or email.",
    category: "CLI",
    content: `## Browser login (Google)

\`\`\`bash
deployzy login
\`\`\`

Opens your default browser to sign in with Google. The token is saved automatically to \`~/.deployzy/authtoken\`.

## Email + password

\`\`\`bash
deployzy login:email --email you@example.com --password yourpass
\`\`\`

## Manual token

\`\`\`bash
deployzy authtoken sm_live_your_key
\`\`\`

Get your API key from [deployzy.com/api-keys](https://deployzy.com/api-keys).`,
  },

  "cli/config": {
    slug: "cli/config",
    title: "Configuration",
    description: "YAML configuration file reference.",
    category: "CLI",
    content: `## Location

Default: \`~/.deployzy/deployzy.yml\`

## Example

\`\`\`yaml
server: deployzy.com:8443
authtoken: sm_live_your_token
log_level: info
inspector_addr: 127.0.0.1:4040

tunnels:
  webapp:
    proto: http
    addr: "3000"
    subdomain: myapp
    inspect: true

  api:
    proto: http
    addr: "8080"
    subdomain: api

  database:
    proto: tcp
    addr: "5432"
    remote_port: 54320
\`\`\`

## Top-level fields

| Field | Required | Default | Description |
|-------|----------|---------|-------------|
| \`server\` | No | \`deployzy.com:8443\` | Server address |
| \`authtoken\` | No | saved token | API key or JWT |
| \`log_level\` | No | \`info\` | \`debug\`, \`info\`, \`warn\`, \`error\` |
| \`inspector_addr\` | No | \`127.0.0.1:4040\` | Local inspector address |

## Tunnel fields

| Field | Required | Description |
|-------|----------|-------------|
| \`proto\` | Yes | \`http\`, \`tcp\`, or \`tls\` |
| \`addr\` | Yes | Local port or address |
| \`subdomain\` | No | Custom subdomain (HTTP/TLS) |
| \`hostname\` | No | Custom domain (HTTP/TLS) |
| \`remote_port\` | No | Remote port (TCP only) |
| \`inspect\` | No | Enable inspection (default: true) |
| \`auth\` | No | Basic auth \`user:pass\` (HTTP only) |`,
  },

  "api/overview": {
    slug: "api/overview",
    title: "API Overview",
    description: "REST API for managing tunnels, domains, and keys.",
    category: "API Reference",
    content: `## Base URL

\`\`\`
https://api.deployzy.com/api/v1
\`\`\`

## Authentication

All protected endpoints require one of:

\`\`\`
Authorization: Bearer <jwt_token>
\`\`\`

or

\`\`\`
X-API-Key: sm_live_...
\`\`\`

API keys carry a **scope** — \`read\`, \`deploy\`, or \`full\`. A \`deploy\` key can
create and deploy projects but can't manage keys, billing, or delete your
account (ideal for CI). See [API Keys](/docs/api/keys). JWT sessions are always full access.

## What you can manage

Tunnels · [Projects & deploys](/docs/api/projects) (from a git repo, a prebuilt
image, or an uploaded directory) · databases · [custom domains](/docs/api/domains) ·
[API keys](/docs/api/keys) · request inspection.

## Response format

All responses are JSON. Errors return:

\`\`\`json
{ "error": "description of what went wrong" }
\`\`\`

## Rate limits

| Plan | Limit |
|------|-------|
| Free | 100 req/s |
| Pro  | 500 req/s |
| Team | 2000 req/s |

When rate limited, you'll receive a \`429\` status with a \`Retry-After\` header.`,
  },

  "api/auth": {
    slug: "api/auth",
    title: "Auth Endpoints",
    description: "Register, login, and Google OAuth.",
    category: "API Reference",
    content: `## Register

\`\`\`
POST /api/v1/auth/register
\`\`\`

\`\`\`json
{
  "email": "you@example.com",
  "name": "Your Name",
  "password": "minimum8chars"
}
\`\`\`

**Response** (201):

\`\`\`json
{
  "user": { "id": "...", "email": "...", "name": "...", "plan": "free" },
  "token": "eyJ...",
  "api_key": "sm_live_..."
}
\`\`\`

> [!IMPORTANT]
> The \`api_key\` is only returned once. Save it immediately.

## Login

\`\`\`
POST /api/v1/auth/login
\`\`\`

\`\`\`json
{ "email": "you@example.com", "password": "yourpassword" }
\`\`\`

**Response** (200):

\`\`\`json
{
  "user": { "id": "...", "email": "...", "plan": "free" },
  "token": "eyJ..."
}
\`\`\`

## Google OAuth

\`\`\`
GET /api/v1/auth/google
\`\`\`

Redirects to Google sign-in. After authentication, redirects to:
- **Browser**: \`https://deployzy.com/auth/callback?token=...\`
- **CLI**: \`http://127.0.0.1:PORT/callback?token=...\` (when \`?callback=\` param is passed)`,
  },

  "api/tunnels": {
    slug: "api/tunnels",
    title: "Tunnels",
    description: "List active tunnels.",
    category: "API Reference",
    content: `## List tunnels

\`\`\`
GET /api/v1/tunnels
\`\`\`

Returns tunnels owned by the authenticated user.

**Response** (200):

\`\`\`json
[
  {
    "url": "https://myapp.deployzy.com",
    "protocol": "http",
    "name": "webapp",
    "client_id": "abc123def456"
  }
]
\`\`\``,
  },

  "api/domains": {
    slug: "api/domains",
    title: "Domains",
    description: "Manage custom domains.",
    category: "API Reference",
    content: `## List domains

\`\`\`
GET /api/v1/domains
\`\`\`

## Add a domain

\`\`\`
POST /api/v1/domains
\`\`\`

\`\`\`json
{ "domain": "api.example.com" }
\`\`\`

**Response** (201):

\`\`\`json
{
  "domain": {
    "id": "...",
    "domain": "api.example.com",
    "verified": false,
    "cname_target": "tunnel.deployzy.com"
  },
  "instructions": {
    "type": "CNAME",
    "name": "api.example.com",
    "target": "tunnel.deployzy.com"
  }
}
\`\`\`

## Verify DNS

\`\`\`
POST /api/v1/domains/:id/verify
\`\`\`

## Delete a domain

\`\`\`
DELETE /api/v1/domains/:id
\`\`\``,
  },

  "api/email-verify": {
    slug: "api/email-verify",
    title: "Email Verification",
    description: "Verify email deliverability — syntax, MX, disposable/role detection, typo suggestions, and live SMTP mailbox checks.",
    category: "API Reference",
    content: `Check whether an email address is real and deliverable before you rely on it. Runs layered checks — syntax, DNS/MX, disposable & role detection, free-provider flagging, "did-you-mean" typo suggestions — and, when enabled, a **live SMTP mailbox probe** that confirms the exact address exists (probed from an isolated, reputation-managed IP).

Both endpoints require authentication (API key or JWT) and are metered by AI credits.

## Verify one address

\`\`\`
POST /api/v1/email/verify
\`\`\`

\`\`\`json
{ "email": "jane@example.com" }
\`\`\`

**Response** (200):

\`\`\`json
{
  "email": "jane@example.com",
  "normalized": "jane@example.com",
  "domain": "example.com",
  "score": "valid",
  "reason": "mailbox_exists",
  "syntax_valid": true,
  "has_mx": true,
  "disposable": false,
  "role_based": false,
  "free_provider": false,
  "suggestion": "",
  "mailbox_checked": true,
  "catch_all": false
}
\`\`\`

## Verify a batch

Up to **100** addresses per call.

\`\`\`
POST /api/v1/email/verify/batch
\`\`\`

\`\`\`json
{ "emails": ["a@x.com", "b@gmial.com", "info@stripe.com"] }
\`\`\`

**Response** (200):

\`\`\`json
{ "count": 3, "results": [ { "email": "a@x.com", "score": "valid", ... } ] }
\`\`\`

## Fields

| Field | Meaning |
|---|---|
| \`score\` | \`valid\` · \`risky\` · \`invalid\` · \`unknown\` |
| \`reason\` | \`ok\`, \`mailbox_exists\`, \`mailbox_not_found\`, \`catch_all\`, \`smtp_inconclusive\`, \`disposable\`, \`role_account\`, \`no_mail_server\`, \`invalid_syntax\` |
| \`mailbox_checked\` | whether a live SMTP probe ran |
| \`catch_all\` | domain accepts every address (result is inconclusive) |
| \`suggestion\` | a likely-intended domain when a typo is detected (e.g. \`gmail.com\`) |

## Scores explained

- **valid** — deliverable (and, when \`mailbox_checked\`, the mailbox exists).
- **risky** — real domain but a role/shared inbox, disposable, or catch-all.
- **invalid** — bad syntax, no mail server, or the mailbox doesn't exist.
- **unknown** — the mail server didn't give a clear answer (greylisting/timeout).

## SDKs

\`\`\`js
const r = await client.email.verify("jane@example.com");
const batch = await client.email.verifyBatch(["a@x.com", "b@y.com"]);
\`\`\`

\`\`\`python
r = await client.email.verify("jane@example.com")
batch = await client.email.verify_batch(["a@x.com", "b@y.com"])
\`\`\`

## Limits

Each verification costs credits and counts toward your daily verification cap. Batch verification runs in parallel across domains while rate-limiting probes per mail domain to protect deliverability.
`,
  },

  "api/keys": {
    slug: "api/keys",
    title: "API Keys",
    description: "Create and manage API keys.",
    category: "API Reference",
    content: `## List keys

\`\`\`
GET /api/v1/api-keys
\`\`\`

## Create a key

\`\`\`
POST /api/v1/api-keys
\`\`\`

\`\`\`json
{ "name": "ci-cd", "scope": "deploy" }
\`\`\`

**Response** (201):

\`\`\`json
{
  "api_key": "sm_live_abc123...",
  "info": { "id": "...", "name": "ci-cd", "prefix": "sm_live_abc1", "scope": "deploy" }
}
\`\`\`

> [!IMPORTANT]
> The full key is only returned at creation. Store it securely.

## Scopes

Keys carry one of three scopes (default \`full\`):

| Scope | Can do | Cannot do |
|-------|--------|-----------|
| \`read\` | List/inspect projects, logs, metrics | Any change |
| \`deploy\` | Create/deploy/stop/delete projects, set env, manage domains & databases | Manage API keys, billing, teams, BYOC servers, delete account |
| \`full\` | Everything (same as the dashboard) | — |

Use a \`deploy\` key in CI: even if it leaks, it can't mint new keys or delete your account. A key can only create another key at the same or lower scope, and only a \`full\` session can create a \`full\` key. Requests below the required scope get **403**.

## Delete a key

\`\`\`
DELETE /api/v1/api-keys/:id
\`\`\``,
  },

  "api/projects": {
    slug: "api/projects",
    title: "Projects & Deploys",
    description: "Create, deploy, and manage projects over the REST API.",
    category: "API Reference",
    content: `Deploy and manage projects programmatically. Authenticate with an API key
(\`X-API-Key: sm_live_...\`) — a \`deploy\`-scoped key is enough for everything here.

## The deploy lifecycle

1. **Create** a project (from a git repo, a prebuilt image, or an upload)
2. **Set env vars** (optional)
3. **Deploy** — builds (if needed) and starts the container
4. **Poll** the project until \`status\` is \`running\` or \`failed\`

## List projects

\`\`\`
GET /api/v1/projects
\`\`\`

## Create a project

\`\`\`
POST /api/v1/projects
\`\`\`

**From a GitHub repo:**

\`\`\`json
{ "name": "api", "subdomain": "api", "repo_url": "https://github.com/you/api.git", "github_repo": "you/api", "branch": "main" }
\`\`\`

**From a prebuilt image** (no build — \`docker pull\` + run):

\`\`\`json
{ "name": "proxy", "subdomain": "proxy", "image": "nginx:alpine" }
\`\`\`

**From an upload:** create with \`"deploy_source": "upload"\`, then POST a \`.tar.gz\`
build context to \`/api/v1/projects/:id/upload\` before deploying.

The response is the project object, including its \`id\`.

## Set environment variables

\`\`\`
PUT /api/v1/projects/:id
\`\`\`

\`\`\`json
{ "env_vars": { "DATABASE_URL": "postgres://...", "NODE_ENV": "production" } }
\`\`\`

## Advanced build settings

\`\`\`
PUT /api/v1/projects/:id/build-config
\`\`\`

\`\`\`json
{ "install_cmd": "npm ci", "build_cmd": "npm run build", "start_cmd": "npm start", "root_dir": "apps/web", "port_override": 3000 }
\`\`\`

## Multiple services (one container)

Deploy several directories of a monorepo as services inside a single container.
Pass a \`services\` array to the build-config endpoint — the primary app keeps the
project's port + subdomain, and each service gets a flat sibling subdomain
(\`<subdomain>-<name>.deployzy.com\`):

\`\`\`json
{
  "services": [
    { "name": "api", "root_dir": "apps/api", "port": 4000, "install_cmd": "npm ci", "build_cmd": "npm run build", "start_cmd": "npm start", "env_overrides": { "SERVICE_MODE": "api" } },
    { "name": "worker", "root_dir": "worker", "port": 4001, "start_cmd": "node worker.js" }
  ]
}
\`\`\`

Names must be lowercase DNS-safe labels, unique, with unique ports (max 5 services).
Omit \`services\` (or send \`[]\`) for a single-service project.

## Deploy

\`\`\`
POST /api/v1/projects/:id/deploy
\`\`\`

## Logs & status

\`\`\`
GET /api/v1/projects/:id          # { project, logs }
GET /api/v1/projects/:id/logs     # deploy log lines
\`\`\`

\`project.status\` moves through \`building\` → \`running\` (or \`failed\`).

## Stop / delete

\`\`\`
POST   /api/v1/projects/:id/stop
DELETE /api/v1/projects/:id
\`\`\`

## End-to-end (curl)

\`\`\`bash
KEY=sm_live_...

# 1. Create from a repo
PID=$(curl -s -X POST https://api.deployzy.com/api/v1/projects \\
  -H "X-API-Key: $KEY" -H "Content-Type: application/json" \\
  -d '{"name":"api","subdomain":"api","repo_url":"https://github.com/you/api.git","github_repo":"you/api","branch":"main"}' \\
  | jq -r .id)

# 2. Deploy
curl -s -X POST https://api.deployzy.com/api/v1/projects/$PID/deploy -H "X-API-Key: $KEY"

# 3. Poll status
curl -s https://api.deployzy.com/api/v1/projects/$PID -H "X-API-Key: $KEY" | jq -r .project.status
\`\`\`

> [!TIP]
> Prefer a client library? See the [JavaScript](/docs/sdks/javascript) and
> [Python](/docs/sdks/python) SDKs, or the [\`deployzy deploy\`](/docs/cli/deploy) CLI.`,
  },

  "api/ai-builder": {
    slug: "api/ai-builder",
    title: "AI Builder & Agent",
    description: "Generate, deploy, edit, and manage apps with natural language.",
    category: "API Reference",
    content: `Deployzy's AI builder turns a plain-English prompt into a real, deployed app,
and the AI agent answers questions about your account and takes actions on it.
All endpoints authenticate with a \`deploy\`-scoped API key
(\`X-API-Key: sm_live_...\`) and require a verified email.

## Build an app from a prompt

\`\`\`
POST /api/v1/ai/build
\`\`\`

\`\`\`json
{ "generator": "web", "prompt": "an e-commerce store for handmade candles with an admin panel", "subdomain": "candles" }
\`\`\`

**Generators:**

| Generator | What it builds |
|-----------|----------------|
| \`web\` | A full-stack website — served pages at \`/\` plus its API and an \`/admin\` panel |
| \`api\` | A headless JSON API / microservice |
| \`telegram-bot\` | A Telegram bot (long-polling) |
| \`discord-bot\` | A Discord bot |
| \`worker\` | A background / scheduled worker |
| \`portfolio\`, \`landing\` | Schema-filled static sites |

The code-gen generators write real TypeScript/Python, build via a Dockerfile,
and **self-repair** from build logs. The response is \`202 Accepted\` with the
project and live URL; if the app needs secrets or a database it returns a
\`needs_setup\` payload listing them — supply them to \`/ai/deploy\`.

## Finish a build that needs setup

\`\`\`
POST /api/v1/ai/deploy
\`\`\`

\`\`\`json
{ "project_id": "...", "env": { "OPENAI_API_KEY": "sk-..." }, "database": "postgres" }
\`\`\`

## Edit an already-deployed AI project

\`\`\`
POST /api/v1/ai/edit
\`\`\`

\`\`\`json
{ "project_id": "...", "instruction": "add a /health endpoint and a dark mode toggle" }
\`\`\`

Regenerates the changed files and redeploys with the same self-repair loop.

## The agent (tool-calling)

\`\`\`
POST /api/v1/ai/agent
\`\`\`

\`\`\`json
{ "messages": [ { "role": "user", "content": "which of my projects are failing and why?" } ] }
\`\`\`

The agent reasons in a loop and calls real tools scoped to your account —
listing projects, reading deploy logs, checking account status, building &
editing apps, deploying a **GitHub repo** or a **template**, managing env vars
and databases, and searching the docs. The response is \`{ reply, steps[] }\`
where \`steps\` is the full trace of tools it ran.

## Streaming the agent (SSE)

\`\`\`
POST /api/v1/ai/agent/stream
\`\`\`

Same body as \`/ai/agent\`. Returns a \`text/event-stream\` with events:
\`step\` / \`step_done\` (live tool calls), \`token\` (streamed reply),
\`note\` (the agent narrating a fix), \`build_log\` + \`build_status\`
(live build & self-repair output), and \`done\`.

> Rate-limited per account. A single request builds exactly one project — the
> agent won't spawn duplicates.

## Usage &amp; billing

AI builder, agent, and email verification all draw from **one prepaid balance**,
priced in dollars (pay-as-you-go). Each plan includes a monthly usage allowance
that resets each month; beyond it you spend from your top-up balance, which
carries over. See your balance, per-product breakdown, and history on the
**Billing** page, and add funds there (card or crypto).

## Bring your own AI key (BYOK)

Save your own AI provider key on the **API Keys** page → "Bring your own AI key".
When set, the agent and AI builder run on **your** key and those calls are
**not billed** to your Deployzy balance. Supported providers: Anthropic, OpenAI,
Google (Gemini), xAI, DeepSeek, Moonshot (Kimi), Groq, Mistral. Pick which engine
to use (Deployzy's included one, or your key) right in the agent composer. Without
a key, Deployzy's key is used and usage is metered normally. Keys are stored
encrypted and never shown in full.`,
  },

  "api/templates": {
    slug: "api/templates",
    title: "Templates",
    description: "Browse and one-click-deploy pre-built apps and services.",
    category: "API Reference",
    content: `Templates are pre-configured apps and services (databases, tools like n8n and
WordPress, and starters) you can deploy in one call. Browsing is public;
deploying needs a \`deploy\`-scoped API key and a verified email.

## List templates

\`\`\`
GET /api/v1/templates?search=postgres&category=databases&sort=popular
\`\`\`

Returns \`{ templates, total }\`. Each template includes \`slug\`, \`name\`,
\`category\`, \`tagline\`, \`env_vars\` (its schema), \`required_plan\`, and
\`min_memory_mb\`.

## List categories

\`\`\`
GET /api/v1/templates/categories
\`\`\`

## Get one template

\`\`\`
GET /api/v1/templates/:slug
\`\`\`

## Deploy a template

\`\`\`
POST /api/v1/templates/:slug/deploy
\`\`\`

\`\`\`json
{ "name": "my-n8n", "subdomain": "n8n", "env_vars": { "N8N_ENCRYPTION_KEY": "..." } }
\`\`\`

Creates the project, merges your env vars with the template defaults, honours
the template's memory requirement, wires GitHub auto-deploy for repo-backed
templates, and kicks off the deploy. Required env vars declared by the template
must be supplied or you'll get a \`400\`. Some templates require a paid plan
(\`required_plan\`) and return \`402\` otherwise.

> [!TIP]
> You can also deploy templates conversationally through the
> [AI agent](/docs/api/ai-builder) ("deploy the n8n template").`,
  },

  "api/databases": {
    slug: "api/databases",
    title: "Databases",
    description: "Provision managed Postgres, Redis, MongoDB, and MySQL, and browse their data.",
    category: "API Reference",
    content: `Attach a managed database to a project — Deployzy provisions it and injects the
connection string (\`DATABASE_URL\`, or \`REDIS_URL\` for Redis) as an env var.
Authenticate with a \`deploy\`-scoped API key (\`X-API-Key: sm_live_...\`).

## Provision a database for a project

\`\`\`
POST /api/v1/projects/:id/database
\`\`\`

\`\`\`json
{ "type": "postgres" }
\`\`\`

\`type\` is one of \`postgres\`, \`redis\`, \`mongodb\`, \`mysql\`. The connection
URL is injected into the project's environment; redeploy for it to take effect.

## Inspect the database attached to a project

\`\`\`
GET    /api/v1/projects/:id/database          # status + connection info
DELETE /api/v1/projects/:id/database          # detach + destroy
\`\`\`

## Browse & query (Postgres)

\`\`\`
GET  /api/v1/projects/:id/database/tables
GET  /api/v1/projects/:id/database/tables/:table/columns
GET  /api/v1/projects/:id/database/tables/:table/rows
POST /api/v1/projects/:id/database/query      # { "sql": "select * from users limit 10" }
\`\`\`

## Redis & MongoDB consoles

\`\`\`
GET/POST /api/v1/services/:serviceId/redis/keys | /value | /exec
GET/POST /api/v1/services/:serviceId/mongo/collections | /documents | /shell
\`\`\`

## List all your databases

\`\`\`
GET /api/v1/databases
\`\`\`

> Your plan includes one PostgreSQL database; Redis, MongoDB, and MySQL are
> available on paid plans. The AI agent can also attach a database for you
> ("give this project a Postgres database").`,
  },

  "api/inspection": {
    slug: "api/inspection",
    title: "Inspection",
    description: "View and replay captured HTTP requests.",
    category: "API Reference",
    content: `## List captured requests

\`\`\`
GET /api/v1/tunnels/:tunnelUrl/requests
\`\`\`

**Response** (200):

\`\`\`json
[
  {
    "id": "a1b2c3d4",
    "method": "POST",
    "path": "/api/webhook",
    "status_code": 200,
    "duration_ms": 12,
    "request_headers": { "Content-Type": "application/json" },
    "response_headers": { "Content-Type": "application/json" },
    "request_size": 256,
    "response_size": 128,
    "remote_addr": "1.2.3.4:54321",
    "timestamp": "2026-03-29T12:00:00Z"
  }
]
\`\`\`

## Replay a request

\`\`\`
POST /api/v1/tunnels/:tunnelUrl/replay/:requestId
\`\`\`

Re-sends the captured request through the tunnel and returns the new response.

## Live traffic (WebSocket)

\`\`\`
WS /api/v1/ws/traffic/:tunnelUrl
\`\`\`

Each message is a JSON-encoded captured request, streamed in real-time.

> [!WARNING]
> Captured requests are stored in memory and are lost when the server restarts.`,
  },

  "sdks/javascript": {
    slug: "sdks/javascript",
    title: "JavaScript / TypeScript",
    description: "Official Deployzy SDK for Node.js and TypeScript.",
    category: "SDKs",
    content: `## Install

\`\`\`bash
npm install deployzy-sdk
\`\`\`

## Quick start

\`\`\`typescript
import { Deployzy } from 'deployzy-sdk';

const client = new Deployzy({ authtoken: 'sm_live_...' });

const tunnels = await client.tunnels.list();
const requests = await client.inspect.list(tunnels[0].url);
const result = await client.inspect.replay(tunnels[0].url, requests[0].id);
\`\`\`

## Live traffic streaming

\`\`\`typescript
const stream = client.inspect.subscribe('https://myapp.deployzy.com');

for await (const req of stream) {
  console.log(\`\${req.method} \${req.path} -> \${req.statusCode}\`);
}

stream.close();
\`\`\`

## Deploy a project

\`\`\`typescript
// Build from a GitHub repo (or pass { image: 'nginx:alpine' } to run a prebuilt image)
const project = await client.projects.create({
  name: 'api',
  subdomain: 'api',
  repo: 'you/api',
  env: { NODE_ENV: 'production' },
});

await client.projects.deploy(project.id);
const final = await client.projects.waitForDeploy(project.id);
console.log(final.status); // "running" or "failed"

const projects = await client.projects.list();
await client.projects.logs(project.id);
\`\`\`

## API keys

\`\`\`typescript
const keys = await client.apiKeys.list();
const { apiKey, info } = await client.apiKeys.create('my-app');
await client.apiKeys.delete(info.id);
\`\`\`

## Domains

\`\`\`typescript
const { domain, instructions } = await client.domains.create('api.example.com');
await client.domains.verify(domain.id);
const all = await client.domains.list();
\`\`\`

## Error handling

\`\`\`typescript
import { AuthError, RateLimitError, ApiError } from 'deployzy-sdk';

try {
  await client.tunnels.list();
} catch (err) {
  if (err instanceof AuthError) { /* bad token */ }
  if (err instanceof RateLimitError) { /* retry in err.retryAfter seconds */ }
  if (err instanceof ApiError) { /* err.statusCode, err.message */ }
}
\`\`\`

## Custom API URL

\`\`\`typescript
const client = new Deployzy({
  authtoken: 'sm_live_...',
  serverUrl: 'https://api.deployzy.com', // the default
});
\`\`\``,
  },

  "sdks/python": {
    slug: "sdks/python",
    title: "Python",
    description: "Official async Python SDK.",
    category: "SDKs",
    content: `## Install

\`\`\`bash
pip install deployzy
\`\`\`

Requires Python 3.9+ and aiohttp.

## Quick start

\`\`\`python
import asyncio
from deployzy import Deployzy

async def main():
    async with Deployzy(authtoken="sm_live_...") as client:
        tunnels = await client.tunnels.list()
        requests = await client.inspect.list(tunnels[0].url)

        for req in requests:
            print(f"{req.method} {req.path} -> {req.status_code}")

asyncio.run(main())
\`\`\`

## Live traffic

\`\`\`python
async with Deployzy(authtoken="sm_live_...") as client:
    async for req in client.inspect.subscribe(tunnel_url):
        print(f"{req.method} {req.path} -> {req.status_code}")
\`\`\`

## Deploy a project

\`\`\`python
async with Deployzy(authtoken="sm_live_...") as client:
    # Build from a repo (or pass image="nginx:alpine" to run a prebuilt image)
    project = await client.projects.create(
        name="api", subdomain="api", repo="you/api",
        env={"NODE_ENV": "production"},
    )
    await client.projects.deploy(project.id)
    final = await client.projects.wait_for_deploy(project.id)
    print(final.status)  # "running" or "failed"
\`\`\`

## API keys

\`\`\`python
keys = await client.api_keys.list()
full_token, info = await client.api_keys.create("my-app")
await client.api_keys.delete(info.id)
\`\`\`

## Error handling

\`\`\`python
from deployzy import AuthError, RateLimitError

try:
    await client.tunnels.list()
except AuthError:
    print("Bad token")
except RateLimitError as e:
    print(f"Retry in {e.retry_after}s")
\`\`\`

## Custom API URL

\`\`\`python
client = Deployzy(
    authtoken="sm_live_...",
    server_url="https://api.deployzy.com",  # the default
)
\`\`\``,
  },

  "guides/custom-domains": {
    slug: "guides/custom-domains",
    title: "Custom Domains",
    description: "Use your own domain with Deployzy tunnels.",
    category: "Guides",
    content: `## Setup

### 1. Add your domain

Go to [Domains](https://deployzy.com/domains) in the dashboard, or via API:

\`\`\`bash
curl -X POST https://api.deployzy.com/api/v1/domains \\
  -H "X-API-Key: sm_live_..." \\
  -H "Content-Type: application/json" \\
  -d '{"domain": "api.example.com"}'
\`\`\`

### 2. Add a DNS record

Add a CNAME record in your DNS provider:

| Type | Name | Target |
|------|------|--------|
| CNAME | \`api.example.com\` | \`tunnel.deployzy.com\` |

### 3. Verify

Click "Verify" in the dashboard, or:

\`\`\`bash
curl -X POST https://api.deployzy.com/api/v1/domains/:id/verify \\
  -H "X-API-Key: sm_live_..."
\`\`\`

### 4. Use it

\`\`\`bash
deployzy http 3000 --hostname api.example.com
\`\`\`

## TLS certificates

Deployzy automatically provisions Let's Encrypt certificates for verified custom domains. The first request to a new domain takes ~5 seconds (certificate provisioning), then instant after that.`,
  },

  "guides/webhooks": {
    slug: "guides/webhooks",
    title: "Webhook Testing",
    description: "Test webhooks from Stripe, GitHub, and more on localhost.",
    category: "Guides",
    content: `## The problem

Services like Stripe, GitHub, and Slack send webhooks to a public URL. When developing locally, your machine isn't publicly accessible.

## The solution

\`\`\`bash
deployzy http 3000
\`\`\`

Copy the public URL (e.g., \`https://abc123.deployzy.com\`) and paste it as your webhook URL in the service's dashboard.

## Example: Stripe webhooks

\`\`\`bash
# 1. Start your app
node app.js  # listening on port 3000

# 2. Start the tunnel
deployzy http 3000 --subdomain stripe-test

# 3. Set your Stripe webhook URL to:
# https://stripe-test.deployzy.com/webhook
\`\`\`

## Inspecting webhooks

Open \`http://127.0.0.1:4040\` to see every webhook as it arrives — headers, body, timing. Click any request to see full details.

## Replaying webhooks

Missed a webhook? Use the Inspector to replay it:

1. Open the Inspector
2. Find the webhook request
3. Click "Replay"

Or via API:

\`\`\`bash
curl -X POST https://api.deployzy.com/api/v1/tunnels/{url}/replay/{requestId} \\
  -H "X-API-Key: sm_live_..."
\`\`\``,
  },

  "guides/byoc": {
    slug: "guides/byoc",
    title: "Bring Your Own Server",
    description: "Run your Deployzy projects and databases on your own VPS.",
    category: "Guides",
    content: `BYOC (bring your own cloud) lets you attach your own Linux server to your
Deployzy account. Projects and databases you place on it run on **your**
hardware, while Deployzy handles builds, routing, TLS, logs, and the dashboard.

BYOC servers are available on paid plans — see [Pricing](/#pricing).

## Requirements

- A VPS running Ubuntu 22.04+ or Debian 12+
- Root (or sudo) SSH access with a password
- A public IP address

## 1. Add the server

In the dashboard, open **Servers** → **Add Server** and enter:

| Field | Example |
|------|---------|
| Label | \`hetzner-1\` |
| Host | \`203.0.113.10\` |
| Port | \`22\` |
| SSH user | \`root\` |
| Password | your server's SSH password |

## 2. Install Docker

If Docker isn't already installed, click **Install Docker** on the server card.
Deployzy installs and configures it over SSH; a **Docker** badge appears on the
card when it's done.

## 3. Deploy to it

When you create a project, pick your server in the **Region** picker — it's
listed as *"(your server)"*. Its traffic is still served from your \`*.deployzy.app\` subdomain (or
your custom domain) with automatic HTTPS.

## Removing a server

Move or delete the projects on it first, then remove it from **Servers**.
Deployzy stops connecting to it; nothing else on the machine is touched.`,
  },

  "cli/deploy": {
    slug: "cli/deploy",
    title: "deployzy deploy",
    description: "Deploy projects from the command line.",
    category: "CLI",
    content: `Deploy a project from a git repo, a prebuilt image, or the current directory —
then stream the build logs until it's live.

First, authenticate with an API key (create one at
[deployzy.com/api-keys](https://deployzy.com/api-keys)):

\`\`\`bash
deployzy authtoken sm_live_...
\`\`\`

## Deploy

\`\`\`bash
# From a GitHub repo
deployzy deploy --repo you/api --name api

# From a prebuilt image (no build)
deployzy deploy --image nginx:alpine --name proxy

# Upload + build the current directory
deployzy deploy ./
\`\`\`

The command creates the project, deploys it, and streams logs until it reports
\`running\`, printing the public URL.

### Flags

| Flag | Description |
|------|-------------|
| \`--repo\` | GitHub repo (\`OWNER/NAME\` or https URL) |
| \`--image\` | Prebuilt image to run (e.g. \`nginx:alpine\`) |
| \`[dir]\` | Local directory to upload as the build context |
| \`--name\` | Project name (defaults to the repo/image/dir name) |
| \`--subdomain\` | Public subdomain (defaults to a slug of the name) |
| \`--branch\` | Git branch for \`--repo\` (default \`main\`) |
| \`-e, --env\` | Environment variable \`KEY=VALUE\` (repeatable) |
| \`--no-follow\` | Don't stream logs; return immediately |

## Manage projects

\`\`\`bash
deployzy projects ls            # list your projects
deployzy projects rm api        # delete (by name, subdomain, or id)
deployzy logs api --follow      # stream deploy logs
deployzy env set api KEY=value  # set an env var (redeploy to apply)
deployzy env ls api             # list env vars
\`\`\``,
  },

  "guides/deploy-from-ci": {
    slug: "guides/deploy-from-ci",
    title: "Deploy from CI",
    description: "Deploy on every push with a scoped API key and GitHub Actions.",
    category: "Guides",
    content: `Deploy automatically from CI using a **\`deploy\`-scoped** API key — safe to store
as a secret because it can't manage keys, billing, or delete your account.

## 1. Create a deploy key

In the dashboard, go to **API Keys**, choose scope **Deploy**, and copy the
\`sm_live_...\` token. Add it to your repo as a secret named \`SERVERME_API_KEY\`.

## 2. GitHub Actions workflow

\`\`\`yaml
name: Deploy
on:
  push:
    branches: [main]

jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Install Deployzy CLI
        run: npm install -g deployzy
      - name: Deploy
        env:
          SERVERME_API_KEY: \${{ secrets.SERVERME_API_KEY }}
        run: |
          deployzy authtoken "$SERVERME_API_KEY"
          deployzy deploy --repo \${{ github.repository }} --name api --no-follow
\`\`\`

## Or with curl (no CLI)

\`\`\`bash
curl -s -X POST https://api.deployzy.com/api/v1/projects/$PROJECT_ID/deploy \\
  -H "X-API-Key: $SERVERME_API_KEY"
\`\`\`

## Or with the SDK

\`\`\`javascript
import { Deployzy } from "deployzy-sdk";

const sme = new Deployzy({ authtoken: process.env.SERVERME_API_KEY });
await sme.projects.deploy(process.env.PROJECT_ID);
const final = await sme.projects.waitForDeploy(process.env.PROJECT_ID);
if (final.status !== "running") process.exit(1);
\`\`\`

See [Projects & Deploys](/docs/api/projects) for the full API.`,
  },
};
