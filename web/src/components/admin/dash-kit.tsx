"use client";

// Shared building blocks for admin dashboards (Overview, Email Validator…):
// count-up numbers, self-drawing sparklines, period deltas, KPI cards, and
// the motion keyframes. All motion is disabled under prefers-reduced-motion.

import { useEffect, useId, useRef, useState, useSyncExternalStore } from "react";
import { ArrowUpRight, ArrowDownRight } from "lucide-react";

export const sum = (a: number[]) => a.reduce((x, y) => x + y, 0);
// Current half vs previous half of the 28-day window.
export function halves(a: number[]) {
  const h = Math.floor(a.length / 2);
  return { prev: sum(a.slice(0, h)), cur: sum(a.slice(h)), recent: a.slice(h) };
}

// ── Motion helpers ────────────────────────────────────────────────────────
const RM_QUERY = "(prefers-reduced-motion: reduce)";
export function usePrefersReducedMotion() {
  return useSyncExternalStore(
    (cb) => { const m = window.matchMedia(RM_QUERY); m.addEventListener("change", cb); return () => m.removeEventListener("change", cb); },
    () => window.matchMedia(RM_QUERY).matches,
    () => false,
  );
}

// Eases from the previously shown value to the new one (not from 0 on every
// 30s refresh, which would look jittery).
export function CountUp({ value, format }: { value: number; format?: (n: number) => string }) {
  const reduced = usePrefersReducedMotion();
  const [shown, setShown] = useState(0);
  const from = useRef(0);
  useEffect(() => {
    if (reduced) { from.current = value; return; }
    const start = performance.now(), a = from.current, dur = 900;
    let raf = 0;
    const tick = (t: number) => {
      const p = Math.min(1, (t - start) / dur);
      const e = 1 - Math.pow(1 - p, 3);
      setShown(a + (value - a) * e);
      if (p < 1) raf = requestAnimationFrame(tick);
      else from.current = value;
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [value, reduced]);
  const n = Math.round(reduced ? value : shown);
  return <>{format ? format(n) : n.toLocaleString()}</>;
}

// Change vs the previous period, as plain text. Colour says whether the move
// is good (green) or bad (red): direction × upIsGood. No change, or nothing to
// compare against, stays neutral; no change on both sides renders nothing.
export function Delta({ cur, prev, span = 14, upIsGood = true }: { cur: number; prev: number; span?: number; upIsGood?: boolean }) {
  if (prev === 0 && cur === 0) return null;
  if (prev === 0) return <span className="text-[12px] text-muted-foreground">New</span>;
  const pct = Math.round(((cur - prev) / prev) * 100);
  const title = `${cur.toLocaleString()} vs ${prev.toLocaleString()} in the previous ${span === 1 ? "day" : `${span} days`}`;
  if (pct === 0) return <span title={title} className="text-[12px] tabular-nums text-muted-foreground">No change</span>;
  const up = pct > 0;
  const good = up === upIsGood;
  return (
    <span title={title}
      className={`inline-flex items-center gap-0.5 text-[12px] font-medium tabular-nums ${
        good ? "text-[var(--dz-green-strong)] dark:text-[var(--dz-green)]" : "text-red-600 dark:text-red-400"}`}>
      {up ? <ArrowUpRight className="h-3.5 w-3.5" /> : <ArrowDownRight className="h-3.5 w-3.5" />}{Math.abs(pct)}%
    </span>
  );
}

// Trend line for a stat tile. Drawn in muted ink, not a series colour: it shows
// the shape of the period, and the number above it carries the meaning.
export function Sparkline({ data }: { data: number[]; color?: string }) {
  const id = useId().replace(/:/g, "");
  const w = 120, h = 36;
  const max = Math.max(1, ...data);
  const pts = data.map((v, i) => [(i / Math.max(1, data.length - 1)) * w, h - 3 - (v / max) * (h - 6)]);
  const line = pts.map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(1)},${y.toFixed(1)}`).join(" ");
  const area = `${line} L${w},${h} L0,${h} Z`;
  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="h-9 w-full overflow-visible text-foreground/35" preserveAspectRatio="none" aria-hidden>
      <defs>
        <linearGradient id={`g${id}`} x1="0" x2="0" y1="0" y2="1">
          <stop offset="0%" stopColor="currentColor" stopOpacity="0.18" />
          <stop offset="100%" stopColor="currentColor" stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={area} fill={`url(#g${id})`} className="ov-fade" />
      <path d={line} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" strokeLinecap="round"
        pathLength={1} className="ov-draw" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

// Stat tile: label, figure, optional change vs the previous period, a short
// note, and an optional trend. Every tile looks the same; colour appears only
// in the delta (good/bad), never as a per-tile accent. `color` is accepted for
// older call sites and ignored.
export function KpiCard({
  icon: Icon, label, period, value, format, sub, series, cur, prev, span, upIsGood = true, delay, onClick,
}: {
  icon?: React.ComponentType<{ className?: string }>; label: string; period?: string; value: number; format?: (n: number) => string;
  sub: React.ReactNode; series?: number[]; color?: string; cur?: number; prev?: number; span?: number; upIsGood?: boolean;
  delay: number; onClick?: () => void;
}) {
  const showTrend = !!series && series.length > 1 && series.some((v) => v > 0);
  return (
    <button onClick={onClick} disabled={!onClick}
      className="ov-rise group relative overflow-hidden rounded-[20px] surface p-4 text-left transition-colors duration-200 enabled:hover:border-foreground/20 disabled:cursor-default sm:p-5"
      style={{ animationDelay: `${delay}ms` }}>
      <div className="flex items-center justify-between gap-2">
        <span className="flex min-w-0 items-center gap-1.5 text-[13px] text-muted-foreground">
          {Icon && <Icon className="h-4 w-4 shrink-0 opacity-70" />}
          <span className="truncate">{label}</span>
          {period && <span className="shrink-0 opacity-80">· {period}</span>}
        </span>
        {cur !== undefined && prev !== undefined && <span className="shrink-0"><Delta cur={cur} prev={prev} span={span} upIsGood={upIsGood} /></span>}
      </div>
      <div className="mt-3 truncate text-[28px] font-semibold leading-none tracking-[-0.03em] tabular-nums">
        <CountUp value={value} format={format} />
      </div>
      <div className="mt-2 min-h-[18px] truncate text-[12.5px] text-muted-foreground">{sub}</div>
      {showTrend && <div className="-mx-1 mt-3"><Sparkline data={series!} /></div>}
    </button>
  );
}


// Keyframes used by the dashboards: ov-rise (staggered entrance), ov-draw
// (stroke drawing, needs pathLength=1), ov-fade, ov-grow (bars), ov-ring.
export function DashMotion() {
  return <style>{`
        @keyframes ov-rise { from { opacity: 0; transform: translateY(8px) } to { opacity: 1; transform: none } }
        @keyframes ov-draw { from { stroke-dashoffset: 1 } to { stroke-dashoffset: 0 } }
        @keyframes ov-fade { from { opacity: 0 } to { opacity: 1 } }
        @keyframes ov-grow { from { transform: scaleX(0) } to { transform: scaleX(1) } }
        @keyframes ov-grow-y { from { transform: scaleY(0) } to { transform: scaleY(1) } }
        @keyframes ov-ring { from { opacity: 0 } to { opacity: 1 } }
        .ov-rise { animation: ov-rise .5s cubic-bezier(.2,.7,.2,1) both }
        .ov-draw { stroke-dasharray: 1; animation: ov-draw 1.1s cubic-bezier(.4,0,.2,1) .15s both }
        .ov-fade { animation: ov-fade .9s ease .3s both }
        .ov-grow { transform-origin: left; animation: ov-grow .8s cubic-bezier(.2,.7,.2,1) both }
        .ov-grow-y { transform-origin: bottom; animation: ov-grow-y .7s cubic-bezier(.2,.7,.2,1) both }
        .ov-ring { animation: ov-ring .8s ease .2s both; transition: stroke-dasharray .6s ease }
        @media (prefers-reduced-motion: reduce) { .ov-rise, .ov-draw, .ov-fade, .ov-grow, .ov-grow-y, .ov-ring { animation: none !important } }
      `}</style>;
}

/**
 * The header every admin section uses: title + one-line description on the
 * left, actions on the right, all on one row (stacks on phones). Sections use
 * the full content width, so every tab lines up with the next.
 */
export function AdminSectionHeader({
  icon: Icon, title, description, actions,
}: {
  icon?: React.ComponentType<{ className?: string }>;
  title: React.ReactNode;
  description?: React.ReactNode;
  actions?: React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0">
        <h2 className="flex items-center gap-2 text-[15px] font-semibold leading-tight">
          {Icon && <Icon className="h-4 w-4 shrink-0 text-muted-foreground" />}
          {title}
        </h2>
        {description && <p className="mt-1 max-w-3xl text-[13px] leading-snug text-muted-foreground">{description}</p>}
      </div>
      {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
    </div>
  );
}
