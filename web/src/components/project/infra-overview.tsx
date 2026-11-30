"use client";

// Infrastructure overview — a Brimble-style canvas diagram of the project's real
// stack. Floating cards (NETWORK · RUNTIME · DATA) on a dotted canvas, linked by
// dashed connectors with node dots; every row carries a live status dot. A
// footer bar shows the project + its live region and a "View live" link. Reads
// the project object plus the single /database read passed in by the page.

import type { ComponentType, ReactNode } from "react";
import {
  ArrowUpRightIcon, DatabaseIcon, GlobeHemisphereWestIcon, GlobeSimpleIcon,
  HardDrivesIcon, LightningIcon, PulseIcon, ShieldCheckIcon,
} from "@phosphor-icons/react";
import { StackIcon } from "@/components/dashboard/kit";
import type { Project } from "./project-shared";

const FLAGS: Record<string, string> = {
  us: "🇺🇸", usa: "🇺🇸", eu: "🇪🇺", fr: "🇫🇷", france: "🇫🇷", uk: "🇬🇧", gb: "🇬🇧",
  de: "🇩🇪", nl: "🇳🇱", sg: "🇸🇬", in: "🇮🇳", jp: "🇯🇵", ca: "🇨🇦", au: "🇦🇺", br: "🇧🇷",
};

type Tone = "ok" | "warn" | "down" | "idle";
const DOT: Record<Tone, string> = {
  ok: "bg-[var(--dz-green-strong)] dark:bg-brand",
  warn: "bg-amber-500",
  down: "bg-red-500",
  idle: "bg-foreground/30",
};

const ACCENT = {
  network: "bg-sky-500/10 text-sky-600 dark:text-sky-400",
  runtime: "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
  data: "bg-violet-500/10 text-violet-600 dark:text-violet-400",
} as const;

function Row({ icon: Icon, iconNode, label, value, tone, href, badge }: {
  icon?: ComponentType<{ className?: string }>;
  iconNode?: ReactNode;
  label: string;
  value: string;
  tone?: Tone;
  href?: string;
  badge?: ReactNode;
}) {
  const ic = iconNode ?? (Icon ? <Icon className="dz-ico h-4 w-4 shrink-0 text-muted-foreground" /> : null);
  const inner = (
    <>
      {ic}
      <span className="flex-1 truncate text-[12.5px] text-muted-foreground">{label}</span>
      <span className="flex min-w-0 shrink-0 items-center gap-1.5">
        {badge}
        <span className={`truncate text-[12.5px] font-medium ${tone === "down" ? "text-red-600 dark:text-red-400" : ""}`}>{value}</span>
        {tone && <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${DOT[tone]}`} />}
        {href && <ArrowUpRightIcon className="h-3 w-3 shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100" />}
      </span>
    </>
  );
  const cls = "flex items-center gap-2.5 rounded-lg px-2 py-2";
  return href ? (
    <a href={href} target="_blank" rel="noopener" className={`${cls} group hover:bg-foreground/[0.04]`}>{inner}</a>
  ) : (
    <div className={cls}>{inner}</div>
  );
}

function Card({ title, icon: Icon, accent, children }: {
  title: string; icon: ComponentType<{ className?: string }>; accent: keyof typeof ACCENT; children: ReactNode;
}) {
  return (
    <div className="w-full shrink-0 rounded-2xl border border-[var(--dz-hairline)] bg-background/90 p-2.5 shadow-[0_10px_34px_-18px_rgba(0,0,0,0.35)] backdrop-blur-sm lg:w-[244px]">
      <div className="mb-1.5 flex items-center gap-2 px-1 pt-0.5">
        <span className={`flex h-6 w-6 items-center justify-center rounded-lg ${ACCENT[accent]}`}>
          <Icon className="h-3.5 w-3.5" />
        </span>
        <span className="text-[11px] font-semibold uppercase tracking-[0.06em] text-muted-foreground">{title}</span>
      </div>
      <div className="space-y-0.5">{children}</div>
    </div>
  );
}

function Connector() {
  return (
    <div aria-hidden className="flex shrink-0 items-center justify-center max-lg:h-8 max-lg:w-full max-lg:flex-col lg:h-full lg:w-12 lg:flex-row">
      <span className="flex-1 border-dashed border-foreground/25 max-lg:border-l lg:border-t" />
      <span className="m-1 h-1.5 w-1.5 shrink-0 rounded-full bg-foreground/35" />
      <span className="flex-1 border-dashed border-foreground/25 max-lg:border-l lg:border-t" />
    </div>
  );
}

export function InfraOverview({ p, db }: { p: Project; db?: { db_name: string } | null }) {
  const url = `${p.subdomain}.deployzy.app`;
  const serverDown = !!p.server?.offline;
  const serverLabel = p.server?.label || "Deployzy Cloud";
  const region = (p.server?.region || "").trim();
  const flag = FLAGS[region.toLowerCase()] || "";
  const res =
    [p.cpus ? `${p.cpus} vCPU` : null, p.memory_mb ? `${p.memory_mb} MB` : null].filter(Boolean).join(" · ") || "Plan default";
  const runtime = p.framework ? p.framework.charAt(0).toUpperCase() + p.framework.slice(1) : "Custom";

  const appTone: Tone = serverDown || p.status === "failed" ? "down" : p.status === "running" ? "ok" : p.status === "building" ? "warn" : "idle";
  const appStatus = serverDown
    ? "Offline"
    : p.status === "running" ? "Live" : p.status === "building" ? "Building" : p.status === "failed" ? "Failed" : p.status === "stopped" ? "Stopped" : "Idle";

  const regionBadge = region ? (
    <span className="inline-flex items-center gap-1 rounded-full bg-foreground/[0.06] px-1.5 py-0.5 text-[10px] font-semibold uppercase text-muted-foreground dark:bg-white/[0.07]">
      {flag && <span>{flag}</span>}
      {region}
    </span>
  ) : undefined;

  return (
    <section className="surface overflow-hidden rounded-[16px]">
      <div
        className="relative flex min-h-[248px] items-center justify-center px-4 py-8 sm:min-h-[288px] sm:px-8"
        style={{ backgroundImage: "radial-gradient(var(--dz-hairline) 1px, transparent 1px)", backgroundSize: "16px 16px" }}
      >
        <div className="flex w-full max-w-[860px] flex-col items-stretch lg:flex-row lg:items-center lg:justify-center">
          <Card title="Network" icon={GlobeSimpleIcon} accent="network">
            <Row icon={GlobeSimpleIcon} label="Domain" value={url} tone={serverDown ? "down" : "ok"} href={`https://${url}`} />
            <Row icon={ShieldCheckIcon} label="SSL / TLS" value="Auto-issued" tone="ok" />
            <Row icon={LightningIcon} label="Edge / CDN" value="Cloudflare" tone="ok" />
          </Card>

          <Connector />

          <Card title="Runtime" icon={PulseIcon} accent="runtime">
            <Row iconNode={<StackIcon stack={p.framework} className="h-4 w-4 shrink-0" />} label={runtime} value={res} />
            <Row icon={HardDrivesIcon} label="Server" value={serverLabel} tone={serverDown ? "down" : "ok"} badge={regionBadge} />
            <Row icon={PulseIcon} label="Status" value={appStatus} tone={appTone} />
          </Card>

          {db && (
            <>
              <Connector />
              <Card title="Data" icon={DatabaseIcon} accent="data">
                <Row icon={DatabaseIcon} label="Database" value={db.db_name || "database"} tone="ok" />
                <Row icon={HardDrivesIcon} label="Engine" value="PostgreSQL" />
              </Card>
            </>
          )}
        </div>
      </div>

      {/* Footer bar — project + live region + view live */}
      <div className="flex items-center justify-between gap-3 border-t border-[var(--dz-hairline)] bg-background/60 px-4 py-2.5 backdrop-blur-sm sm:px-5">
        <span className="min-w-0 truncate text-[12.5px] font-medium">{p.name}</span>
        <div className="flex shrink-0 items-center gap-3">
          <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--dz-hairline)] px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
            <GlobeHemisphereWestIcon className="h-3.5 w-3.5" />
            {region ? (
              <>
                {flag && <span>{flag}</span>}
                {serverLabel}
              </>
            ) : (
              "Global"
            )}
          </span>
          <a
            href={`https://${url}`}
            target="_blank"
            rel="noopener"
            className="inline-flex items-center gap-1 text-[12.5px] font-medium text-muted-foreground transition-colors hover:text-foreground"
          >
            View live <ArrowUpRightIcon className="h-3.5 w-3.5" />
          </a>
        </div>
      </div>
    </section>
  );
}
