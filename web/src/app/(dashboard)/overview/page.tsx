"use client";

import { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { ArrowRightIcon, ArrowSquareOutIcon, CaretRightIcon, DatabaseIcon, GitBranchIcon, GlobeHemisphereWestIcon, GlobeSimpleIcon, LightningIcon, MagnifyingGlassIcon, PlugsConnectedIcon, PlusIcon, RocketLaunchIcon } from "@phosphor-icons/react";
import { AnimatedCounter } from "@/components/marketing/animated-counter";
import { openCommandMenu } from "@/components/dashboard/command-menu";
import { EmptyState, PanelHeader, StackIcon, StatusPill, statusTone, type Tone } from "@/components/dashboard/kit";
import { API, headers } from "@/components/project/project-shared";
import type { UsageResponse } from "@/components/billing/types";
import { useModKey } from "@/lib/use-me";
import { cn } from "@/lib/utils";

// Overview: the dashboard landing. A framed "at a glance" row (fleet health and
// resource counts), the project list, then shortcuts and plan usage — every
// block sits in its own hairline card so the page reads as one calm surface.

interface Project {
  id: string;
  name: string;
  subdomain: string;
  framework: string;
  status: string;
  last_deploy_at: string | null;
  branch: string;
  repo_url: string;
}
interface Tunnel { url: string; protocol: string; name: string; type?: string }
interface Domain { id: string; domain: string }
interface DbRow { id: string; type: string }
interface Me { name: string; email: string; plan: string }

const DB_LABEL: Record<string, string> = { postgres: "Postgres", postgresql: "Postgres", redis: "Redis", mongo: "Mongo", mongodb: "Mongo", mysql: "MySQL" };

type Filter = "all" | "ok" | "bad" | "idle";

function timeAgo(ts: string | null) {
  if (!ts) return null;
  const m = Math.floor((Date.now() - new Date(ts).getTime()) / 60000);
  if (m < 1) return "just now";
  if (m < 60) return `${m}m ago`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h ago`;
  return `${Math.floor(h / 24)}d ago`;
}

function greeting() {
  const h = new Date().getHours();
  if (h < 12) return "Good morning";
  if (h < 17) return "Good afternoon";
  return "Good evening";
}

export default function OverviewPage() {
  const mod = useModKey();
  const [user, setUser] = useState<Me | null>(null);
  const [projects, setProjects] = useState<Project[]>([]);
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [domains, setDomains] = useState<Domain[]>([]);
  const [dbs, setDbs] = useState<DbRow[]>([]);
  const [usage, setUsage] = useState<UsageResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [filter, setFilter] = useState<Filter>("all");

  useEffect(() => {
    const get = (path: string, fallback: unknown) =>
      fetch(`${API}${path}`, { headers: headers() })
        .then((r) => (r.ok ? r.json() : fallback))
        .catch(() => fallback);
    Promise.all([get("/api/v1/users/me", null), get("/api/v1/projects", []), get("/api/v1/tunnels", []), get("/api/v1/domains", []), get("/api/v1/databases", [])])
      .then(([u, p, t, d, db]) => {
        setUser(u as Me | null);
        setProjects(Array.isArray(p) ? p : []);
        setTunnels(Array.isArray(t) ? t : []);
        setDomains(Array.isArray(d) ? d : []);
        setDbs(Array.isArray(db) ? db : []);
      })
      .finally(() => setLoading(false));
    // Same source as Billing, so the meters agree (and admins show as unlimited).
    get("/api/v1/users/me/limits", null).then((u) => setUsage(u as UsageResponse | null));
  }, []);

  const byTone = useMemo(() => {
    const c: Record<Tone, number> = { ok: 0, busy: 0, bad: 0, idle: 0, new: 0 };
    for (const p of projects) c[statusTone(p.status)]++;
    return c;
  }, [projects]);

  const sorted = useMemo(
    () =>
      [...projects].sort((a, b) => {
        // Problems first, then most recently deployed.
        const rank = (p: Project) => (statusTone(p.status) === "bad" ? 0 : statusTone(p.status) === "busy" ? 1 : 2);
        return rank(a) - rank(b) || (b.last_deploy_at ?? "").localeCompare(a.last_deploy_at ?? "");
      }),
    [projects],
  );
  const visible = sorted.filter((p) => {
    const t = statusTone(p.status);
    if (filter === "all") return true;
    if (filter === "idle") return t === "idle" || t === "new";
    if (filter === "ok") return t === "ok" || t === "busy";
    return t === filter;
  });

  const activeTunnels = tunnels.filter((t) => t.type === "tunnel");
  const dbMix = Object.entries(
    dbs.reduce<Record<string, number>>((acc, d) => {
      const k = DB_LABEL[d.type] ?? d.type;
      acc[k] = (acc[k] ?? 0) + 1;
      return acc;
    }, {}),
  )
    .sort((a, b) => b[1] - a[1])
    .map(([k, v]) => `${k} ${v}`)
    .join(" · ");

  const lim = (key: keyof UsageResponse["limits"]) => {
    if (!usage) return undefined;
    if (usage.is_admin) return -1;
    const v = usage.limits[key];
    return typeof v === "number" ? v : undefined;
  };
  const used = (key: string, fallback: number) => usage?.usage?.[key] ?? fallback;
  const firstName = user?.name?.split(" ")[0] || "there";
  const today = new Date().toLocaleDateString(undefined, { weekday: "long", month: "long", day: "numeric" });
  const total = projects.length;

  const projectsSub =
    total === 0 ? "Nothing deployed yet" : `${byTone.ok} running${byTone.bad ? ` · ${byTone.bad} failed` : byTone.busy ? ` · ${byTone.busy} building` : ""}`;

  if (loading) {
    return (
      <div className="space-y-5" aria-busy>
        <div className="space-y-2.5">
          <div className="h-3 w-40 animate-pulse rounded-full bg-muted" />
          <div className="h-7 w-64 animate-pulse rounded-lg bg-muted" />
        </div>
        <div className="h-[132px] animate-pulse rounded-[16px] bg-muted" />
        <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_300px]">
          <div className="h-80 animate-pulse rounded-[16px] bg-muted" />
          <div className="h-80 animate-pulse rounded-[16px] bg-muted" />
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-5">
      {/* Welcome — a quiet row above the frames */}
      <div className="rise flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <p className="eyebrow">{today}</p>
          <h1 className="mt-1 text-[19px] font-semibold leading-[1.2] tracking-[-0.02em] sm:text-[21px]">
            {greeting()}, {firstName}.
          </h1>
          <p className="mt-1 flex items-center gap-2 text-[12.5px] text-muted-foreground">
            {byTone.ok > 0 && <span className="live-dot bg-brand" />}
            {total === 0
              ? "Your deployment home base. Ship your first app in a minute."
              : byTone.bad > 0
                ? `${byTone.ok} of ${total} up · ${byTone.bad} need${byTone.bad === 1 ? "s" : ""} attention`
                : `${byTone.ok} of ${total} up${byTone.busy ? ` · ${byTone.busy} building` : " · all healthy"}`}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <span className="hidden sm:contents">
            <button type="button" onClick={openCommandMenu} className="pill pill-line pill-xs">
              <MagnifyingGlassIcon className="h-3.5 w-3.5" />
              Search
              <kbd className="rounded border px-1 font-mono text-[10.5px] text-muted-foreground">{mod}K</kbd>
            </button>
          </span>
          <Link href="/new" className="pill pill-new">
            <PlusIcon className="h-4 w-4" weight="regular" />
            New
          </Link>
        </div>
      </div>

      {/* At a glance — one framed table of fleet counts */}
      <section className="rise surface overflow-hidden rounded-[16px]" style={{ animationDelay: "60ms" }}>
        <div className="flex items-center justify-between border-b border-[var(--dz-hairline)] px-4 py-2.5 sm:px-5">
          <p className="eyebrow">At a glance</p>
          <Link href="/projects" className="group flex items-center gap-1 text-[12px] text-muted-foreground transition-colors hover:text-foreground">
            All projects <ArrowRightIcon className="h-3 w-3 transition-transform group-hover:translate-x-0.5" />
          </Link>
        </div>
        <div className="grid grid-cols-2 gap-px bg-[var(--dz-hairline)] sm:grid-cols-4">
          <Cell href="/projects" label="Projects" value={total} icon={RocketLaunchIcon} sub={projectsSub} />
          <Cell href="/services" label="Databases" value={dbs.length} icon={DatabaseIcon} sub={dbMix || "None yet"} />
          <Cell href="/domains" label="Domains" value={domains.length} icon={GlobeSimpleIcon} sub={domains.length ? "TLS automatic" : "Bring your own"} />
          <Cell href="/tunnels" label="Tunnels" value={activeTunnels.length} icon={PlugsConnectedIcon} sub={activeTunnels.length ? "Live now" : "None open"} />
        </div>
      </section>

      {/* Body */}
      <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_300px]">
        <section className="rise min-w-0" style={{ animationDelay: "140ms" }}>
          {total === 0 ? (
            <EmptyState
              icon={RocketLaunchIcon}
              title="No projects yet"
              description="Import a GitHub repo, upload a folder or start from a template. It's live on a deployzy.app URL in about a minute."
              action={
                <Link href="/new" className="pill pill-new">
                  Deploy your first app <ArrowRightIcon className="h-4 w-4" />
                </Link>
              }
            />
          ) : (
            <div className="surface overflow-hidden rounded-[16px]">
              <PanelHeader
                title="Projects"
                count={total}
                action={
                  <Link href="/projects" className="group flex items-center gap-1 text-[12.5px] text-muted-foreground transition-colors hover:text-foreground">
                    View all <ArrowRightIcon className="h-3.5 w-3.5 transition-transform group-hover:translate-x-0.5" />
                  </Link>
                }
              />
              <div className="flex gap-1.5 overflow-x-auto border-b border-[var(--dz-hairline)] px-4 py-2 sm:px-5" role="tablist">
                {(
                  [
                    ["all", "All", total],
                    ["ok", "Live", byTone.ok + byTone.busy],
                    ["bad", "Failed", byTone.bad],
                    ["idle", "Stopped", byTone.idle + byTone.new],
                  ] as [Filter, string, number][]
                ).map(([key, label, n]) =>
                  key !== "all" && n === 0 ? null : (
                    <button
                      key={key}
                      type="button"
                      role="tab"
                      aria-selected={filter === key}
                      onClick={() => setFilter(key)}
                      className={cn(
                        "flex h-7 shrink-0 items-center gap-1.5 rounded-full px-2.5 text-[12.5px] font-medium transition-colors",
                        filter === key ? "bg-foreground text-background" : "text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground",
                      )}
                    >
                      {label}
                      <span className={cn("figure text-[11.5px]", filter === key ? "opacity-70" : "opacity-60")}>{n}</span>
                    </button>
                  ),
                )}
              </div>
              <ul className="divide-y divide-[var(--dz-hairline)]">
                {visible.slice(0, 8).map((p) => (
                  <li key={p.id}>
                    <ProjectRow p={p} />
                  </li>
                ))}
              </ul>
              {visible.length > 8 && (
                <Link href="/projects" className="flex items-center justify-center gap-1.5 border-t border-[var(--dz-hairline)] py-2.5 text-[12.5px] text-muted-foreground transition-colors hover:text-foreground">
                  {visible.length - 8} more <ArrowRightIcon className="h-3.5 w-3.5" />
                </Link>
              )}
            </div>
          )}
        </section>

        <aside className="rise space-y-5" style={{ animationDelay: "200ms" }}>
          <div className="surface overflow-hidden rounded-[16px]">
            <div className="border-b border-[var(--dz-hairline)] px-4 py-2.5 sm:px-5">
              <p className="eyebrow">Quick actions</p>
            </div>
            <div className="grid grid-cols-2 gap-px bg-[var(--dz-hairline)]">
              {[
                { icon: RocketLaunchIcon, label: "Deploy repo", href: "/new" },
                { icon: DatabaseIcon, label: "New database", href: "/new?type=database" },
                { icon: GlobeHemisphereWestIcon, label: "Add domain", href: "/domains" },
                { icon: PlugsConnectedIcon, label: "Open tunnel", href: "/tunnels" },
              ].map((a) => (
                <Link key={a.label} href={a.href} className="group flex items-center gap-2.5 bg-background p-3.5 transition-colors hover:bg-foreground/[0.02]">
                  <a.icon weight="duotone" className="dz-ico dz-ico-hover h-[18px] w-[18px] text-foreground/70 transition-colors group-hover:text-foreground" />
                  <span className="text-[12.5px] font-medium leading-tight">{a.label}</span>
                </Link>
              ))}
            </div>
          </div>

          <div className="surface overflow-hidden rounded-[16px]">
            <div className="flex items-center justify-between border-b border-[var(--dz-hairline)] px-4 py-2.5 sm:px-5">
              <p className="eyebrow">Plan usage</p>
              {(usage?.plan || user?.plan) && (
                <span className="rounded-full bg-brand/[0.12] px-2 py-0.5 text-[11px] font-medium capitalize text-[var(--dz-green-strong)] dark:text-brand">
                  {usage?.is_admin ? "Admin" : usage?.plan || user?.plan}
                </span>
              )}
            </div>
            <div className="space-y-3.5 p-4 sm:p-5">
              {!usage ? (
                <div className="h-28 animate-pulse rounded-xl bg-muted" />
              ) : (
                <>
                  <Meter label="Projects" used={used("projects", total)} limit={lim("max_projects")} />
                  <Meter label="Databases" used={used("databases", 0)} limit={lim("max_databases")} />
                  <Meter label="Services" used={used("services", 0)} limit={lim("max_services")} />
                  <Meter label="Custom domains" used={used("custom_domains", domains.length)} limit={lim("max_custom_domains")} />
                </>
              )}
              {usage && !usage.is_admin && usage.plan === "free" && (
                <Link href="/billing?tab=plans" className="pill pill-launch pill-sm mt-1 w-full">
                  <LightningIcon className="h-4 w-4" /> Upgrade plan
                </Link>
              )}
            </div>
          </div>

          {activeTunnels.length > 0 && (
            <div className="surface overflow-hidden rounded-[16px]">
              <PanelHeader title="Live tunnels" count={activeTunnels.length} />
              <ul className="divide-y divide-[var(--dz-hairline)]">
                {activeTunnels.slice(0, 4).map((t) => (
                  <li key={t.url} className="flex items-center gap-3 px-4 py-2.5 sm:px-5">
                    <span className="live-dot bg-brand-cyan" />
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-[13px] font-medium">{t.name || t.url.replace(/^https?:\/\//, "")}</p>
                      <p className="text-[10.5px] font-medium uppercase tracking-wide text-muted-foreground">{t.protocol}</p>
                    </div>
                    <a href={t.url} target="_blank" rel="noreferrer" aria-label="Open tunnel" className="flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-foreground/[0.05] hover:text-foreground">
                      <ArrowSquareOutIcon className="h-3.5 w-3.5" />
                    </a>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </aside>
      </div>
    </div>
  );
}

function Cell({ href, label, value, icon: Icon, sub }: { href: string; label: string; value: number; icon: typeof RocketLaunchIcon; sub: string }) {
  return (
    <Link href={href} className="group flex flex-col gap-1.5 bg-background p-3.5 transition-colors hover:bg-foreground/[0.015] sm:p-[18px]">
      <div className="flex items-center justify-between">
        <span className="eyebrow">{label}</span>
        <Icon weight="duotone" className="dz-ico h-[15px] w-[15px] text-muted-foreground/60" />
      </div>
      <span className="figure text-[24px] font-semibold leading-none tracking-[-0.03em]">
        <AnimatedCounter value={value} duration={0.8} />
      </span>
      <span className="truncate text-[11.5px] text-muted-foreground">{sub}</span>
    </Link>
  );
}

function ProjectRow({ p }: { p: Project }) {
  const ago = timeAgo(p.last_deploy_at);
  const repo = p.repo_url?.replace(/^https:\/\/github\.com\//, "").replace(/\.git$/, "") || "";
  return (
    <Link href={`/projects/${p.id}`} className="group flex items-center gap-3 px-4 py-3 transition-colors hover:bg-foreground/[0.025] sm:px-5">
      <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px] border border-[var(--dz-hairline)] bg-background text-foreground/80 dark:bg-white/[0.03]">
        <StackIcon stack={p.framework} />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-2">
          <span className="truncate text-[13.5px] font-medium">{p.name}</span>
          <StatusPill status={p.status} />
        </div>
        <p className="mt-0.5 truncate text-[12px] text-muted-foreground">{p.subdomain}.deployzy.app</p>
      </div>
      {repo && (
        <span className="hidden max-w-[160px] items-center gap-1.5 truncate text-[12px] text-muted-foreground xl:flex">
          <GitBranchIcon className="h-3.5 w-3.5 shrink-0" />
          <span className="truncate">{repo}</span>
        </span>
      )}
      {ago && <span className="figure hidden w-14 shrink-0 text-right text-[12px] text-muted-foreground md:block">{ago}</span>}
      <CaretRightIcon className="h-4 w-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 group-hover:text-foreground" />
    </Link>
  );
}

function Meter({ label, used, limit }: { label: string; used: number; limit?: number | null }) {
  // limit: undefined/null = unknown, < 0 = unlimited.
  const capped = typeof limit === "number" && limit > 0;
  const pct = capped ? Math.min((used / limit) * 100, 100) : 0;
  return (
    <div>
      <div className="flex items-baseline justify-between text-[12.5px]">
        <span className="text-muted-foreground">{label}</span>
        <span className="figure font-medium">
          {used}
          {capped ? <span className="text-muted-foreground"> / {limit}</span> : typeof limit === "number" && limit < 0 ? <span className="text-muted-foreground"> / ∞</span> : null}
        </span>
      </div>
      {capped && (
        <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-foreground/[0.07]">
          <div
            className={cn("h-full rounded-full transition-[width] duration-700", pct >= 90 ? "bg-red-500" : pct >= 70 ? "bg-amber-500" : "bg-brand")}
            style={{ width: `${pct}%` }}
          />
        </div>
      )}
    </div>
  );
}
