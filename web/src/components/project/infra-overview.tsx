"use client";

// Infrastructure overview — a Brimble-style grouped diagram of the project's
// real stack: NETWORK (domain, SSL, Cloudflare edge) · RUNTIME (stack, server +
// region, live status) · DATA (attached database). Each row shows a live status
// dot. Reads the project object plus the single /database read passed in by the
// page — nothing else API-side.

import type { ComponentType, ReactNode } from "react";
import {
  ArrowUpRightIcon, DatabaseIcon, GlobeSimpleIcon, HardDrivesIcon,
  LightningIcon, PulseIcon, ShieldCheckIcon,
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

function Row({ icon: Icon, iconNode, label, value, tone, href, badge }: {
  icon?: ComponentType<{ className?: string }>;
  iconNode?: ReactNode;
  label: string;
  value: string;
  tone?: Tone;
  href?: string;
  badge?: ReactNode;
}) {
  const ic = iconNode ?? (Icon ? <Icon className="dz-ico h-[15px] w-[15px] shrink-0 text-muted-foreground" /> : null);
  const inner = (
    <>
      {ic}
      <span className="flex-1 truncate text-[12.5px] text-muted-foreground">{label}</span>
      <span className="flex min-w-0 shrink-0 items-center gap-1.5">
        {badge}
        <span className={`truncate text-[12.5px] font-medium ${tone === "down" ? "text-red-600 dark:text-red-400" : ""}`}>{value}</span>
        {tone && <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${DOT[tone]}`} />}
        {href && <ArrowUpRightIcon className="h-3 w-3 shrink-0 text-muted-foreground" />}
      </span>
    </>
  );
  const cls = "flex items-center gap-2 rounded-lg px-2 py-1.5";
  return href ? (
    <a href={href} target="_blank" rel="noopener" className={`${cls} group hover:bg-foreground/[0.04]`}>{inner}</a>
  ) : (
    <div className={cls}>{inner}</div>
  );
}

function Card({ title, icon: Icon, children }: { title: string; icon: ComponentType<{ className?: string }>; children: ReactNode }) {
  return (
    <div className="min-w-0 flex-1 rounded-[14px] border border-[var(--dz-hairline)] bg-background/85 p-2 backdrop-blur-sm">
      <div className="mb-1 flex items-center gap-1.5 px-2 pt-1">
        <Icon className="dz-ico h-3.5 w-3.5 text-foreground/55" />
        <span className="text-[10.5px] font-semibold uppercase tracking-[0.06em] text-muted-foreground">{title}</span>
      </div>
      <div className="space-y-0.5">{children}</div>
    </div>
  );
}

function Connector() {
  return (
    <div aria-hidden className="flex items-center justify-center py-0.5 lg:w-7 lg:py-0">
      <span className="h-5 w-px border-l border-dashed border-foreground/20 lg:h-px lg:w-full lg:border-l-0 lg:border-t" />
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
    <section className="surface overflow-hidden rounded-[18px]">
      <div
        className="relative p-3 sm:p-3.5"
        style={{ backgroundImage: "radial-gradient(var(--dz-hairline) 1px, transparent 1px)", backgroundSize: "15px 15px" }}
      >
        <div className="flex flex-col lg:flex-row lg:items-stretch">
          <Card title="Network" icon={GlobeSimpleIcon}>
            <Row icon={GlobeSimpleIcon} label="Domain" value={url} tone={serverDown ? "down" : "ok"} href={`https://${url}`} />
            <Row icon={ShieldCheckIcon} label="SSL / TLS" value="Auto-issued" tone="ok" />
            <Row icon={LightningIcon} label="Edge / CDN" value="Cloudflare" tone="ok" />
          </Card>

          <Connector />

          <Card title="Runtime" icon={PulseIcon}>
            <Row iconNode={<StackIcon stack={p.framework} className="h-[15px] w-[15px] shrink-0" />} label={runtime} value={res} />
            <Row icon={HardDrivesIcon} label="Server" value={serverLabel} tone={serverDown ? "down" : "ok"} badge={regionBadge} />
            <Row icon={PulseIcon} label="Status" value={appStatus} tone={appTone} />
          </Card>

          {db && (
            <>
              <Connector />
              <Card title="Data" icon={DatabaseIcon}>
                <Row icon={DatabaseIcon} label="Database" value={db.db_name || "database"} tone="ok" />
                <Row icon={HardDrivesIcon} label="Engine" value="PostgreSQL" />
              </Card>
            </>
          )}
        </div>
      </div>
    </section>
  );
}
