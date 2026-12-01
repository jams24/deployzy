"use client";

import { CalendarCheckIcon, CheckIcon, ClockIcon, CpuIcon, DatabaseIcon, FolderSimpleIcon, GitBranchIcon, GlobeSimpleIcon, HammerIcon, HardDriveIcon, InfinityIcon, LinkSimpleIcon, LockSimpleIcon, MemoryIcon, PackageIcon, WifiHighIcon } from "@phosphor-icons/react";
import { DashMotion } from "@/components/admin/dash-kit";
import { cn } from "@/lib/utils";
import type { UsageResponse } from "./types";

// ─────────────────────────────────────────────────────────────────────────────
// Plan usage, in three bands:
//   This month → metered consumption (bandwidth, build minutes, largest DB).
//   Resources  → every counted limit as a tile; a bar only when there is a
//                cap, a "Not on <plan>" lock when the plan allows zero.
//   Per project + features → the fixed caps and the on/off entitlements.
// Unlimited never draws an empty ring or bar: it says "No cap" and shows the
// real number.
// ─────────────────────────────────────────────────────────────────────────────

const fmtBytes = (b: number) => {
  if (b < 1024 ** 2) return `${Math.round(b / 1024)} KB`;
  if (b < 1024 ** 3) return `${(b / 1024 ** 2).toFixed(0)} MB`;
  return `${(b / 1024 ** 3).toFixed(b < 10 * 1024 ** 3 ? 2 : 1)} GB`;
};
const fmtMB = (mb: number) => (mb >= 1024 ? `${+(mb / 1024).toFixed(1)} GB` : `${mb} MB`);

type Level = "ok" | "warn" | "hot";
const level = (pct: number): Level => (pct >= 90 ? "hot" : pct >= 70 ? "warn" : "ok");
const BAR: Record<Level, string> = {
  ok: "bg-brand",
  warn: "bg-amber-500",
  hot: "bg-red-500",
};
const PCT_TEXT: Record<Level, string> = {
  ok: "text-muted-foreground",
  warn: "text-amber-600 dark:text-amber-400",
  hot: "text-red-600 dark:text-red-400",
};

function NoCap({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex h-[18px] shrink-0 items-center gap-1 whitespace-nowrap rounded-full bg-brand/10 px-1.5 text-[11px] font-medium text-[var(--dz-green-strong)] dark:text-brand", className)}>
      <InfinityIcon className="h-3 w-3" /> No cap
    </span>
  );
}

function Bar({ pct, used, delay }: { pct: number; used: number; delay: number }) {
  const lv = level(pct);
  return (
    <div className="h-[3px] overflow-hidden rounded-full bg-foreground/[0.07]">
      <div
        className={cn("ov-grow h-full rounded-full", BAR[lv])}
        style={{ width: `${Math.max(pct, used > 0 ? 2 : 0)}%`, animationDelay: `${delay}ms` }}
      />
    </div>
  );
}

// One usage line: label · bar · value. max < 0 = no cap, max = 0 = not on plan.
function UsageRow({ icon: Icon, label, value, used, max, capLabel, planName, i }: {
  icon: typeof GlobeSimpleIcon; label: string; value: string; used: number; max: number;
  capLabel?: string; planName: string; i: number;
}) {
  const unl = max < 0;
  const locked = max === 0 && used === 0;
  const pct = unl || max <= 0 ? 0 : Math.min(100, (used / max) * 100);
  const lv = level(pct);
  return (
    <li className="grid bg-card grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1.5 px-4 py-2.5 sm:grid-cols-[minmax(0,10rem)_minmax(0,1fr)_auto]">
      <span className={cn("flex min-w-0 items-center gap-2 text-[13px]", locked ? "text-muted-foreground/70" : "text-foreground/85")}>
        <Icon className="dz-ico h-3.5 w-3.5 shrink-0 text-muted-foreground" />
        <span className="truncate">{label}</span>
      </span>
      <span className="col-span-2 row-start-2 sm:col-span-1 sm:row-start-auto">
        {locked || unl ? <span className="hidden sm:block" /> : <Bar pct={pct} used={used} delay={80 + i * 30} />}
      </span>
      <span className="col-start-2 row-start-1 flex items-center justify-end gap-2 whitespace-nowrap text-[12.5px] sm:col-start-auto sm:row-start-auto">
        {locked ? (
          <span className="flex items-center gap-1 text-muted-foreground/80"><LockSimpleIcon className="h-3 w-3" />Not on {planName}</span>
        ) : (
          <>
            <span className={cn("figure font-medium tabular-nums", lv === "hot" && !unl && "text-red-600 dark:text-red-400")}>{value}</span>
            {unl ? <NoCap /> : <span className="figure tabular-nums text-muted-foreground">/ {capLabel ?? max.toLocaleString()}</span>}
            {!unl && <span className={cn("figure hidden w-9 text-right tabular-nums sm:inline", PCT_TEXT[lv])}>{Math.round(pct)}%</span>}
          </>
        )}
      </span>
    </li>
  );
}

function Panel({ title, aside, children, delay }: { title: string; aside?: React.ReactNode; children: React.ReactNode; delay: number }) {
  return (
    <div className="ov-rise surface overflow-hidden rounded-[14px]" style={{ animationDelay: `${delay}ms` }}>
      <div className="flex h-10 items-center justify-between gap-3 border-b border-[var(--dz-hairline)] px-4">
        <p className="eyebrow">{title}</p>
        {aside}
      </div>
      {children}
    </div>
  );
}

export function UsageMeters({ usage, planName = "Free", onUpgrade }: { usage: UsageResponse; planName?: string; onUpgrade?: () => void }) {
  const l = usage.limits;
  const u = usage.usage;
  const unlimitedAll = usage.is_admin;
  const now = new Date();
  const resets = new Date(now.getFullYear(), now.getMonth() + 1, 1).toLocaleDateString(undefined, { month: "short", day: "numeric" });

  const bwBytes = usage.consumption?.bandwidth_bytes ?? 0;
  const bwCapGB = l.max_bandwidth_gb;
  const bwUnl = unlimitedAll || bwCapGB <= 0;
  const build = usage.build_usage;
  const buildCap = build?.minutes_limit ?? l.max_build_minutes_monthly;
  const buildUnl = unlimitedAll || buildCap < 0;
  const buildUsed = build?.minutes_used ?? 0;
  const dbMB = usage.consumption?.largest_db_mb ?? 0;
  const dbCap = l.max_db_size_mb;
  const dbUnl = unlimitedAll || dbCap < 0;

  const meters = [
    { icon: FolderSimpleIcon, label: "Projects", used: u.projects ?? 0, max: l.max_projects },
    { icon: DatabaseIcon, label: "Databases", used: u.databases ?? 0, max: l.max_databases },
    { icon: PackageIcon, label: "Services", used: u.services ?? 0, max: l.max_services },
    { icon: GlobeSimpleIcon, label: "Subdomains", used: u.subdomains ?? 0, max: l.max_subdomains },
    { icon: LinkSimpleIcon, label: "Custom domains", used: u.custom_domains ?? 0, max: l.max_custom_domains },
    { icon: ClockIcon, label: "Cron jobs", used: u.crons ?? 0, max: l.max_crons },
    { icon: HardDriveIcon, label: "BYOC servers", used: u.byoc_servers ?? 0, max: l.max_byoc_servers },
    { icon: GitBranchIcon, label: "PR previews", used: u.preview_deploys ?? 0, max: l.max_preview_deploys },
  ].map((m) => (unlimitedAll ? { ...m, max: -1 } : m));

  const nearCap = meters.filter((m) => m.max > 0 && m.used / m.max >= 0.9).length;

  const caps = [
    { icon: MemoryIcon, label: "Memory", value: l.max_memory_mb < 0 || unlimitedAll ? "No cap" : fmtMB(l.max_memory_mb) },
    { icon: CpuIcon, label: "CPU", value: l.max_cpus < 0 || unlimitedAll ? "No cap" : `${l.max_cpus} vCPU` },
    { icon: DatabaseIcon, label: "Database size", value: dbUnl ? "No cap" : fmtMB(dbCap) },
    { icon: HammerIcon, label: "Build memory", value: l.max_build_memory_mb < 0 || unlimitedAll ? "No cap" : fmtMB(l.max_build_memory_mb) },
  ];

  const flags: [string, boolean][] = [
    ["PR previews", l.allow_previews], ["Release commands", l.allow_release_cmd], ["Health checks", l.allow_health_checks],
    ["Private repos", l.allow_private_repos], ["TCP tunnels", l.allow_tcp_tunnels], ["Live logs", l.allow_live_logs],
    ["Telegram alerts", l.allow_telegram], ["Redis, Mongo, MySQL", l.allow_advanced_databases],
  ];

  return (
    <section className="space-y-3">
      <DashMotion />

      <Panel
        title="This month"
        delay={0}
        aside={<span className="flex items-center gap-1.5 text-[12px] text-muted-foreground"><CalendarCheckIcon className="h-3.5 w-3.5" />Resets {resets}</span>}
      >
        <ul className="divide-y divide-[var(--dz-hairline)]">
          <UsageRow i={0} icon={WifiHighIcon} label="Bandwidth" planName={planName}
            value={fmtBytes(bwBytes)} used={bwBytes} max={bwUnl ? -1 : bwCapGB * 1024 ** 3} capLabel={`${bwCapGB} GB`} />
          <UsageRow i={1} icon={HammerIcon} label="Build minutes" planName={planName}
            value={`${buildUsed.toLocaleString()} min`} used={buildUsed} max={buildUnl ? -1 : Math.max(1, buildCap)} capLabel={`${buildCap.toLocaleString()} min`} />
          <UsageRow i={2} icon={DatabaseIcon} label="Largest database" planName={planName}
            value={fmtMB(dbMB)} used={dbMB} max={dbUnl ? -1 : Math.max(1, dbCap)} capLabel={fmtMB(dbCap)} />
        </ul>
      </Panel>

      <Panel
        title="Resources"
        delay={60}
        aside={unlimitedAll ? <NoCap /> : nearCap > 0 ? (
          <span className="flex items-center gap-2 text-[12px]">
            <span className="font-medium text-red-600 dark:text-red-400">{nearCap} near the limit</span>
            {onUpgrade && (
              <button type="button" onClick={onUpgrade} className="rounded-full bg-foreground px-2 py-0.5 text-[11.5px] font-medium text-background transition-opacity hover:opacity-85">Upgrade</button>
            )}
          </span>
        ) : null}
      >
        <ul className="grid gap-px bg-[var(--dz-hairline)] lg:grid-cols-2">
          {meters.map((m, i) => (
            <UsageRow key={m.label} i={i + 3} icon={m.icon} label={m.label} planName={planName}
              value={m.used.toLocaleString()} used={m.used} max={m.max} />
          ))}
        </ul>
      </Panel>

      <div className="ov-rise grid gap-3 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]" style={{ animationDelay: "120ms" }}>
        <Panel title="Per project" delay={0}>
          <dl className="divide-y divide-[var(--dz-hairline)]">
            {caps.map((c) => (
              <div key={c.label} className="flex items-center justify-between gap-3 px-4 py-2.5 text-[13px]">
                <dt className="flex min-w-0 items-center gap-2 text-foreground/85"><c.icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" /><span className="truncate">{c.label}</span></dt>
                <dd className="figure text-[12.5px] font-medium tabular-nums">{c.value}</dd>
              </div>
            ))}
          </dl>
        </Panel>
        <Panel title="Included features" delay={0}>
          <ul className="grid grid-cols-1 gap-x-4 gap-y-2 px-4 py-3 min-[420px]:grid-cols-2">
            {flags.map(([label, on]) => {
              const yes = on || unlimitedAll;
              return (
                <li key={label} className={cn("flex items-center gap-2 text-[13px]", yes ? "text-foreground/85" : "text-muted-foreground/60")}>
                  {yes
                    ? <CheckIcon weight="bold" className="h-3.5 w-3.5 shrink-0 text-[var(--dz-green-strong)] dark:text-brand" />
                    : <LockSimpleIcon className="h-3.5 w-3.5 shrink-0" />}
                  <span className="truncate">{label}</span>
                </li>
              );
            })}
          </ul>
        </Panel>
      </div>
    </section>
  );
}
