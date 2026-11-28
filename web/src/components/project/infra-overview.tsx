"use client";

// Infrastructure overview — a compact Brimble-style "flow" of where this project
// lives: Public URL → Runtime (stack + resources) → Server. Reads only the
// project object (no extra fetches), so it adds nothing API-side.

import type { ReactNode } from "react";
import { ArrowUpRightIcon, CaretRightIcon, GlobeSimpleIcon, HardDrivesIcon } from "@phosphor-icons/react";
import { StackIcon } from "@/components/dashboard/kit";
import type { Project } from "./project-shared";

function Node({
  icon,
  label,
  value,
  href,
  tone = "default",
}: {
  icon: ReactNode;
  label: string;
  value: string;
  href?: string;
  tone?: "default" | "down";
}) {
  const body = (
    <>
      <span
        className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-[10px] ${
          tone === "down" ? "bg-red-500/12 text-red-600 dark:text-red-400" : "bg-foreground/[0.05] text-foreground/75 dark:bg-white/[0.06]"
        }`}
      >
        {icon}
      </span>
      <span className="min-w-0">
        <span className="block text-[11px] font-medium uppercase tracking-[0.04em] text-muted-foreground">{label}</span>
        <span className="mt-0.5 flex items-center gap-1 text-[13.5px] font-medium">
          <span className={`truncate ${tone === "down" ? "text-red-600 dark:text-red-400" : ""}`}>{value}</span>
          {href && <ArrowUpRightIcon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
        </span>
      </span>
    </>
  );
  const cls = "flex min-w-0 flex-1 items-center gap-2.5 rounded-[12px] px-2.5 py-2 transition-colors";
  return href ? (
    <a href={href} target="_blank" rel="noopener" className={`${cls} group hover:bg-foreground/[0.04]`}>
      {body}
    </a>
  ) : (
    <div className={cls}>{body}</div>
  );
}

function Link_({ last }: { last?: boolean }) {
  if (last) return null;
  return (
    <span aria-hidden className="flex items-center justify-center text-foreground/25 max-sm:rotate-90 max-sm:py-0.5">
      <CaretRightIcon weight="bold" className="h-3.5 w-3.5" />
    </span>
  );
}

export function InfraOverview({ p }: { p: Project }) {
  const url = `${p.subdomain}.deployzy.app`;
  const serverDown = !!p.server?.offline;
  const serverLabel = p.server?.label || "Deployzy Cloud";
  const res =
    [p.cpus ? `${p.cpus} vCPU` : null, p.memory_mb ? `${p.memory_mb} MB` : null].filter(Boolean).join(" · ") || "Plan default";
  const runtime = p.framework ? p.framework.charAt(0).toUpperCase() + p.framework.slice(1) : "Custom";

  return (
    <section className="surface rounded-[18px] p-2 sm:p-2.5">
      <div className="flex flex-col sm:flex-row sm:items-center">
        <Node icon={<GlobeSimpleIcon weight="duotone" className="h-4 w-4" />} label="Public URL" value={url} href={`https://${url}`} />
        <Link_ />
        <Node icon={<StackIcon stack={p.framework} className="h-[18px] w-[18px]" />} label={runtime} value={res} />
        <Link_ />
        <Node
          icon={<HardDrivesIcon weight="duotone" className="h-4 w-4" />}
          label="Server"
          value={serverDown ? `${serverLabel} · offline` : serverLabel}
          tone={serverDown ? "down" : "default"}
        />
        <Link_ last />
      </div>
    </section>
  );
}
