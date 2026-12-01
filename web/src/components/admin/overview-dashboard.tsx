"use client";

import { useEffect, useId, useMemo, useRef, useState } from "react";
import useSWR from "swr";
import {
  Users, Rocket, Activity, Radio, Globe, HardDrive, AlertTriangle, Flag, Server,
  UserPlus, CheckCircle2, Loader2, DollarSign, CreditCard, ShoppingCart, UserCheck,
  LifeBuoy, Box, ShieldAlert, ThumbsDown, Ban, MailWarning, Sparkles, ArrowRight, Mail, Search,
} from "lucide-react";
import { fmtBytes, timeAgo } from "@/components/admin/pager";
import { CountUp, DashMotion, KpiCard, halves, sum } from "@/components/admin/dash-kit";

// ── Data ──────────────────────────────────────────────────────────────────
interface Overview {
  series: {
    days: string[]; signups: number[]; deploys_started: number[]; deploys_ok: number[];
    tunnel_sessions: number[]; app_visitors: number[];
  };
  users_total: number; users_paid: number; users_suspended: number; signups_today: number;
  projects_total: number; projects_by_status: Record<string, number>; stacks: Record<string, number>;
  deploys_today: number; deploys_ok_today: number;
  databases: number; tunnels_live: number; bandwidth_month_bytes: number;
  open_abuse: number; servers_active: number; servers_total: number;
  activity: { kind: "signup" | "deploy"; title: string; detail: string; at: string }[];
}

// ── Main activity chart ───────────────────────────────────────────────────
const METRICS = [
  { key: "deploys", label: "Deploys", color: "#8b5cf6" },
  { key: "signups", label: "Signups", color: "#10b981" },
  { key: "tunnels", label: "Tunnel sessions", color: "#0ea5e9" },
  { key: "traffic", label: "App visitors", color: "#f59e0b" },
] as const;
type MetricKey = (typeof METRICS)[number]["key"];

function ActivityChart({ o }: { o: Overview }) {
  const [metric, setMetric] = useState<MetricKey>("deploys");
  const [hover, setHover] = useState<number | null>(null);
  const svgRef = useRef<SVGSVGElement>(null);
  const m = METRICS.find((x) => x.key === metric)!;
  const s = o.series;
  const data = metric === "deploys" ? s.deploys_started : metric === "signups" ? s.signups : metric === "tunnels" ? s.tunnel_sessions : s.app_visitors;
  const secondary = metric === "deploys" ? s.deploys_ok : null; // succeeded overlay

  const W = 720, H = 200, padL = 4, padR = 4, padT = 12, padB = 22;
  const max = Math.max(1, ...data);
  const niceMax = (() => { const p = Math.pow(10, Math.floor(Math.log10(max))); return Math.ceil(max / p) * p; })();
  const x = (i: number) => padL + (i / Math.max(1, data.length - 1)) * (W - padL - padR);
  const y = (v: number) => padT + (1 - v / niceMax) * (H - padT - padB);
  const path = (arr: number[]) => arr.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join(" ");
  const id = useId().replace(/:/g, "");

  const onMove = (e: React.MouseEvent<SVGSVGElement>) => {
    const r = svgRef.current?.getBoundingClientRect();
    if (!r) return;
    const rel = ((e.clientX - r.left) / r.width) * W;
    const i = Math.round(((rel - padL) / (W - padL - padR)) * (data.length - 1));
    setHover(Math.max(0, Math.min(data.length - 1, i)));
  };
  const total = sum(data);
  const fmtDay = (d: string) => new Date(d + "T00:00:00").toLocaleDateString([], { month: "short", day: "numeric" });

  return (
    <div className="ov-rise rounded-2xl surface p-4 sm:p-5" style={{ animationDelay: "240ms" }}>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-sm font-semibold">Platform activity</p>
          <p className="text-xs text-muted-foreground"><span className="tabular-nums font-medium text-foreground">{total.toLocaleString()}</span> {m.label.toLowerCase()} in the last 28 days</p>
        </div>
        <div className="flex flex-wrap gap-1 rounded-lg bg-muted/50 p-0.5">
          {METRICS.map((mm) => (
            <button key={mm.key} onClick={() => { setMetric(mm.key); setHover(null); }}
              className={`relative whitespace-nowrap rounded-md px-2.5 py-1 text-[11px] font-medium transition-all ${
                metric === mm.key ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}>
              <span className="mr-1.5 inline-block h-1.5 w-1.5 rounded-full align-middle" style={{ background: mm.color }} />{mm.label}
            </button>
          ))}
        </div>
      </div>

      <div className="relative mt-4">
        <svg ref={svgRef} viewBox={`0 0 ${W} ${H}`} className="h-[200px] w-full" preserveAspectRatio="none"
          onMouseMove={onMove} onMouseLeave={() => setHover(null)} role="img" aria-label={`${m.label} per day`}>
          <defs>
            <linearGradient id={`a${id}`} x1="0" x2="0" y1="0" y2="1">
              <stop offset="0%" stopColor={m.color} stopOpacity="0.25" />
              <stop offset="100%" stopColor={m.color} stopOpacity="0" />
            </linearGradient>
          </defs>
          {[0, 0.5, 1].map((f) => (
            <line key={f} x1={padL} x2={W - padR} y1={y(niceMax * f)} y2={y(niceMax * f)} className="stroke-border" strokeDasharray="3 4" vectorEffect="non-scaling-stroke" />
          ))}
          <g key={metric}>
            <path d={`${path(data)} L${x(data.length - 1)},${H - padB} L${x(0)},${H - padB} Z`} fill={`url(#a${id})`} className="ov-fade" />
            <path d={path(data)} fill="none" stroke={m.color} strokeWidth="2" strokeLinejoin="round" pathLength={1} className="ov-draw" vectorEffect="non-scaling-stroke" />
            {secondary && (
              <path d={path(secondary)} fill="none" stroke="#10b981" strokeWidth="1.5" strokeDasharray="4 3" opacity="0.9" vectorEffect="non-scaling-stroke" className="ov-fade" />
            )}
          </g>
          {hover !== null && (
            <g>
              <line x1={x(hover)} x2={x(hover)} y1={padT} y2={H - padB} className="stroke-foreground/30" vectorEffect="non-scaling-stroke" />
            </g>
          )}
        </svg>
        {/* y-axis labels */}
        <div className="pointer-events-none absolute left-1 top-0 flex h-[178px] flex-col justify-between py-1 text-[10px] tabular-nums text-muted-foreground/80">
          <span>{niceMax.toLocaleString()}</span><span>{(niceMax / 2).toLocaleString()}</span><span>0</span>
        </div>
        {hover !== null && (
          <span className="pointer-events-none absolute h-2.5 w-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full ring-2 ring-background"
            style={{ left: `${(x(hover) / W) * 100}%`, top: `${(y(data[hover]) / H) * 200}px`, background: m.color }} />
        )}
        {hover !== null && (
          <div className="pointer-events-none absolute top-1 z-10 -translate-x-1/2 rounded-lg border border-border bg-popover px-2.5 py-1.5 text-[11px] shadow-md"
            style={{ left: `${(x(hover) / W) * 100}%` }}>
            <p className="font-medium">{fmtDay(s.days[hover])}</p>
            <p className="tabular-nums" style={{ color: m.color }}>{data[hover].toLocaleString()} {m.label.toLowerCase()}</p>
            {secondary && <p className="tabular-nums text-emerald-600 dark:text-emerald-400">{secondary[hover].toLocaleString()} succeeded</p>}
          </div>
        )}
        <div className="flex justify-between text-[10px] tabular-nums text-muted-foreground">
          <span>{fmtDay(s.days[0])}</span><span>{fmtDay(s.days[Math.floor(s.days.length / 2)])}</span><span>Today</span>
        </div>
      </div>
      {secondary && (
        <p className="mt-2 flex items-center gap-1.5 text-[10px] text-muted-foreground">
          <span className="inline-block h-0 w-4 border-t-2 border-dashed border-emerald-500" /> succeeded
        </p>
      )}
    </div>
  );
}

// ── Health ring ───────────────────────────────────────────────────────────
const STATUS_META: { key: string; label: string; color: string }[] = [
  { key: "running", label: "Running", color: "#10b981" },
  { key: "sleeping", label: "Sleeping", color: "#6366f1" },
  { key: "building", label: "Building", color: "#0ea5e9" },
  { key: "crashed", label: "Crashed", color: "#f97316" },
  { key: "failed", label: "Failed", color: "#ef4444" },
  { key: "stopped", label: "Stopped", color: "#a1a1aa" },
  { key: "created", label: "Not deployed", color: "#d4d4d8" },
];

function HealthRing({ o, onNavigate }: { o: Overview; onNavigate?: (tab: string) => void }) {
  const total = Math.max(1, o.projects_total);
  const R = 52, C = 2 * Math.PI * R;
  const counted = STATUS_META.map((s) => ({ ...s, n: o.projects_by_status[s.key] || 0 })).filter((s) => s.n > 0);
  const segs = counted.map((s, i) => ({
    ...s,
    len: (s.n / total) * C,
    offset: counted.slice(0, i).reduce((a, p) => a + (p.n / total) * C, 0),
  }));
  const online = (o.projects_by_status.running || 0) + (o.projects_by_status.sleeping || 0);
  const ok14 = sum(o.series.deploys_ok.slice(14)), started14 = sum(o.series.deploys_started.slice(14));
  const rate = started14 ? Math.round((ok14 / started14) * 100) : null;
  return (
    <div className="ov-rise rounded-2xl surface p-4 sm:p-5" style={{ animationDelay: "300ms" }}>
      <div className="flex items-center justify-between">
        <p className="text-sm font-semibold">App health</p>
        <button onClick={() => onNavigate?.("projects")} className="text-[11px] text-muted-foreground hover:text-foreground">View apps →</button>
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-5">
        <div className="relative mx-auto h-32 w-32 shrink-0 sm:mx-0">
          <svg viewBox="0 0 128 128" className="h-full w-full -rotate-90">
            <circle cx="64" cy="64" r={R} fill="none" className="stroke-muted" strokeWidth="12" />
            {segs.map((s) => (
              <circle key={s.key} cx="64" cy="64" r={R} fill="none" stroke={s.color} strokeWidth="12"
                strokeDasharray={`${Math.max(0, s.len - 2)} ${C}`} strokeDashoffset={-s.offset} className="ov-ring" />
            ))}
          </svg>
          <div className="absolute inset-0 flex flex-col items-center justify-center">
            <span className="text-2xl font-semibold tabular-nums"><CountUp value={online} /></span>
            <span className="text-[10px] text-muted-foreground">online of {o.projects_total}</span>
          </div>
        </div>
        <div className="min-w-[9rem] flex-1 space-y-1">
          {segs.map((s) => (
            <div key={s.key} className="flex items-center gap-2 text-xs">
              <span className="h-2 w-2 shrink-0 rounded-full" style={{ background: s.color }} />
              <span className="flex-1 truncate whitespace-nowrap text-muted-foreground">{s.label}</span>
              <span className="tabular-nums font-medium">{s.n}</span>
            </div>
          ))}
        </div>
      </div>
      <div className="mt-4 grid grid-cols-2 gap-2 text-xs">
        <div className="rounded-lg bg-muted/40 px-3 py-2">
          <p className="truncate text-[10px] text-muted-foreground">Deploy success (14d)</p>
          <p className="mt-0.5 truncate font-semibold tabular-nums">{rate === null ? "—" : `${rate}%`} <span className="font-normal text-muted-foreground">{ok14}/{started14}</span></p>
        </div>
        <div className="rounded-lg bg-muted/40 px-3 py-2">
          <p className="truncate text-[10px] text-muted-foreground">Databases</p>
          <p className="mt-0.5 font-semibold tabular-nums">{o.databases}</p>
        </div>
      </div>
    </div>
  );
}

const STACK_COLORS = ["#10b981", "#8b5cf6", "#f59e0b", "#0ea5e9", "#ec4899", "#14b8a6", "#a1a1aa"];

function Stacks({ o }: { o: Overview }) {
  const entries = Object.entries(o.stacks).sort((a, b) => b[1] - a[1]);
  const top = entries.slice(0, 6);
  const rest = entries.slice(6).reduce((n, [, v]) => n + v, 0);
  if (rest) top.push(["other", rest]);
  const max = Math.max(1, ...top.map(([, v]) => v));
  const total = Math.max(1, sum(top.map(([, v]) => v)));
  return (
    <div className="ov-rise rounded-2xl surface p-4 sm:p-5" style={{ animationDelay: "360ms" }}>
      <p className="text-sm font-semibold">Stacks</p>
      <div className="mt-3 space-y-2.5">
        {top.map(([k, v], i) => (
          <div key={k}>
            <div className="mb-1 flex items-center justify-between text-xs">
              <span className="capitalize">{k}</span>
              <span className="tabular-nums text-muted-foreground">{v} · {Math.round((v / total) * 100)}%</span>
            </div>
            <div className="h-1.5 overflow-hidden rounded-full bg-muted">
              <div className="ov-grow h-full rounded-full" style={{ width: `${(v / max) * 100}%`, background: STACK_COLORS[i % STACK_COLORS.length], animationDelay: `${400 + i * 60}ms` }} />
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

function ActivityFeed({ o }: { o: Overview }) {
  return (
    <div className="ov-rise rounded-2xl surface p-4 sm:p-5" style={{ animationDelay: "420ms" }}>
      <div className="flex items-center justify-between">
        <p className="text-sm font-semibold">Recent activity</p>
        <span className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
          <span className="relative flex h-1.5 w-1.5"><span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-500/60 motion-reduce:hidden" /><span className="relative inline-flex h-1.5 w-1.5 rounded-full bg-emerald-500" /></span>
          live
        </span>
      </div>
      {o.activity.length === 0 ? (
        <p className="py-8 text-center text-xs text-muted-foreground">Nothing yet.</p>
      ) : (
        <ol className="mt-3 space-y-0.5">
          {o.activity.map((a, i) => (
            <li key={a.kind + a.at + a.title} className="ov-rise flex items-center gap-3 rounded-lg px-2 py-1.5 hover:bg-muted/40" style={{ animationDelay: `${460 + i * 40}ms` }}>
              <span className={`flex h-7 w-7 shrink-0 items-center justify-center rounded-full ${a.kind === "signup" ? "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400" : "bg-violet-500/10 text-violet-600 dark:text-violet-400"}`}>
                {a.kind === "signup" ? <UserPlus className="h-3.5 w-3.5" /> : <CheckCircle2 className="h-3.5 w-3.5" />}
              </span>
              <div className="min-w-0 flex-1">
                <p className="truncate text-xs">
                  {a.kind === "signup" ? <>New signup <span className="font-medium">{a.title}</span></> : <>Deployed <span className="font-medium">{a.title}</span></>}
                </p>
                <p className="truncate text-[10px] text-muted-foreground">{a.kind === "signup" ? `${a.detail} plan` : a.detail}</p>
              </div>
              <span className="shrink-0 text-[10px] tabular-nums text-muted-foreground">{timeAgo(a.at)}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}

// ── Insights (business half) ──────────────────────────────────────────────
interface Lead {
  user_id: string; email: string; name: string; country: string; projects: number; deploys_14d: number;
  bandwidth_pct: number; limit_hits: number; checkout_plan: string; score: number;
  last_active: string | null; created_at: string;
}
interface Insights {
  mrr: number; revenue_30d: number; revenue_prev_30d: number; paying_users: number;
  plan_mix: Record<string, number>; mrr_by_plan: Record<string, number>;
  abandoned_30d: number; abandoned_value_30d: number; abandoned_users_30d: number;
  signups_7d: number; signups_prev_7d: number; active_7d: number;
  funnel: { signups: number; verified: number; deployed: number; checkout: number; paid: number };
  leads: Lead[];
  attention: {
    open_abuse: number; open_feedback: number; crashed_apps: number; deploys_failed_24h: number; deploys_24h: number;
    servers_offline: number; sandboxes_running: number; limit_hits_7d: number; unhelpful_docs_30d: number;
    suspended_users: number; unverified_recent_7d: number;
  };
  countries: { country: string; users: number }[];
  ai_credits_30d: number; ai_users_30d: number;
}

const usd = (n: number) => `$${n.toLocaleString(undefined, { maximumFractionDigits: n >= 100 ? 0 : 2 })}`;
const pct = (a: number, b: number) => (b > 0 ? Math.round((a / b) * 100) : 0);
function flag(cc: string) {
  if (!/^[A-Za-z]{2}$/.test(cc)) return "🌐";
  return String.fromCodePoint(...cc.toUpperCase().split("").map((c) => 0x1f1e6 + c.charCodeAt(0) - 65));
}
const PLAN_COLORS: Record<string, string> = { free: "#a1a1aa", hobby: "#10b981", pro: "#8b5cf6", team: "#0ea5e9", premium: "#f59e0b" };

function SectionLabel({ children, action }: { children: React.ReactNode; action?: React.ReactNode }) {
  return (
    <div className="flex items-end justify-between gap-3 pt-2">
      <p className="eyebrow">{children}</p>
      {action}
    </div>
  );
}

// Everything that needs a human, as one grid of tiles. Zero = calm grey;
// anything waiting is tinted by severity and jumps to the right section.
function AttentionQueue({ a, onNavigate }: { a: Insights["attention"]; onNavigate?: (tab: string) => void }) {
  const items = [
    { n: a.open_abuse, label: "Open abuse reports", icon: Flag, tab: "abuse", tone: "red" },
    { n: a.crashed_apps, label: "Crashed / failed apps", icon: AlertTriangle, tab: "projects", tone: "amber" },
    { n: a.deploys_failed_24h, label: `Failed deploys · 24h`, icon: Rocket, tab: "projects", tone: "amber", note: a.deploys_24h ? `of ${a.deploys_24h}` : undefined },
    { n: a.servers_offline, label: "Platform servers offline", icon: Server, tab: "infra", tone: "red" },
    { n: a.open_feedback, label: "Open feedback", icon: LifeBuoy, tab: "feedback", tone: "sky" },
    { n: a.unhelpful_docs_30d, label: "“Not helpful” docs votes · 30d", icon: ThumbsDown, tab: "feedback", tone: "sky" },
    { n: a.limit_hits_7d, label: "Plan-limit hits · 7d", icon: ShieldAlert, tab: "plans", tone: "violet" },
    { n: a.sandboxes_running, label: "Sandboxes running", icon: Box, tab: "sandboxes", tone: "neutral" },
    { n: a.unverified_recent_7d, label: "Unverified signups · 7d", icon: MailWarning, tab: "users", tone: "neutral" },
    { n: a.suspended_users, label: "Suspended accounts", icon: Ban, tab: "users", tone: "neutral" },
  ];
  const tone: Record<string, string> = {
    red: "border-red-500/25 bg-red-500/[0.06] text-red-700 dark:text-red-400",
    amber: "border-amber-500/25 bg-amber-500/[0.06] text-amber-700 dark:text-amber-400",
    sky: "border-sky-500/25 bg-sky-500/[0.06] text-sky-700 dark:text-sky-400",
    violet: "border-violet-500/25 bg-violet-500/[0.06] text-violet-700 dark:text-violet-400",
    neutral: "border-[var(--dz-hairline)] bg-foreground/[0.02] text-foreground",
  };
  const waiting = items.filter((i) => i.n > 0 && i.tone !== "neutral").length;
  return (
    <div className="ov-rise rounded-2xl surface p-4 sm:p-5">
      <div className="mb-3 flex items-center justify-between gap-2">
        <p className="flex items-center gap-2 text-sm font-semibold">
          {waiting > 0 ? <AlertTriangle className="h-4 w-4 text-amber-500" /> : <CheckCircle2 className="h-4 w-4 text-emerald-500" />}
          Needs attention
        </p>
        <span className="text-[12px] text-muted-foreground">{waiting > 0 ? `${waiting} area${waiting === 1 ? "" : "s"} waiting on you` : "All clear"}</span>
      </div>
      <div className="grid grid-cols-2 gap-2 @2xl:grid-cols-3 @5xl:grid-cols-5">
        {items.map((it, i) => {
          const live = it.n > 0;
          return (
            <button key={it.label} type="button" onClick={() => onNavigate?.(it.tab)}
              className={`ov-rise group flex items-start gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-colors hover:border-foreground/20 ${
                live ? tone[it.tone] : "border-[var(--dz-hairline)] text-muted-foreground"}`}
              style={{ animationDelay: `${i * 25}ms` }}>
              <it.icon className={`mt-0.5 h-4 w-4 shrink-0 ${live ? "" : "opacity-50"}`} />
              <span className="min-w-0 flex-1">
                <span className={`block text-[19px] font-semibold leading-none tabular-nums ${live ? "" : "text-muted-foreground/70"}`}>
                  {it.n.toLocaleString()}{it.note && <span className="ml-1 text-[11.5px] font-normal opacity-70">{it.note}</span>}
                </span>
                <span className="mt-1 block truncate text-[12px] opacity-90" title={it.label}>{it.label}</span>
              </span>
              <ArrowRight className="mt-0.5 h-3.5 w-3.5 shrink-0 opacity-0 transition-opacity group-hover:opacity-60" />
            </button>
          );
        })}
      </div>
    </div>
  );
}

// Signup → paid funnel for the last 30 days' signups.
function FunnelPanel({ f }: { f: Insights["funnel"] }) {
  const steps = [
    { label: "Signed up", n: f.signups },
    { label: "Verified email", n: f.verified },
    { label: "Deployed an app", n: f.deployed },
    { label: "Started checkout", n: f.checkout },
    { label: "Paid", n: f.paid },
  ];
  const top = Math.max(1, f.signups);
  return (
    <div className="ov-rise flex flex-col rounded-2xl surface p-4 sm:p-5">
      <div className="flex items-baseline justify-between gap-2">
        <p className="text-sm font-semibold">Conversion funnel</p>
        <span className="text-[12px] text-muted-foreground">signups in the last 30 days</span>
      </div>
      <div className="mt-4 space-y-3">
        {steps.map((st, i) => {
          const prev = i === 0 ? st.n : steps[i - 1].n;
          const w = (st.n / top) * 100;
          return (
            <div key={st.label}>
              <div className="mb-1 flex items-center justify-between text-[12.5px]">
                <span className="text-muted-foreground">{st.label}</span>
                <span className="tabular-nums">
                  <span className="font-semibold">{st.n}</span>
                  {i > 0 && <span className="ml-2 text-[11.5px] text-muted-foreground">{pct(st.n, prev)}% of prev</span>}
                </span>
              </div>
              <div className="h-2.5 overflow-hidden rounded-full bg-muted">
                <div className="ov-grow h-full rounded-full bg-[var(--dz-green)]" style={{ width: `${Math.max(w, st.n > 0 ? 2 : 0)}%`, opacity: 1 - i * 0.13, animationDelay: `${i * 70}ms` }} />
              </div>
            </div>
          );
        })}
      </div>
      <p className="mt-auto pt-4 text-[12px] text-muted-foreground">
        Signup → paid: <span className="font-semibold text-foreground">{pct(f.paid, f.signups)}%</span>
        {f.deployed > 0 && <> · deployed → paid: <span className="font-semibold text-foreground">{pct(f.paid, f.deployed)}%</span></>}
      </p>
    </div>
  );
}

function PlanMixPanel({ i }: { i: Insights }) {
  const order = ["free", "hobby", "pro", "team", "premium"];
  const entries = Object.entries(i.plan_mix).sort((a, b) => (order.indexOf(a[0]) + 99 * +(order.indexOf(a[0]) < 0)) - (order.indexOf(b[0]) + 99 * +(order.indexOf(b[0]) < 0)));
  const total = Math.max(1, sum(entries.map(([, n]) => n)));
  const paid = total - (i.plan_mix.free || 0);
  return (
    <div className="ov-rise flex flex-col rounded-2xl surface p-4 sm:p-5">
      <div className="flex items-baseline justify-between gap-2">
        <p className="text-sm font-semibold">Plan mix</p>
        <span className="text-[12px] text-muted-foreground">{pct(paid, total)}% on a paid plan</span>
      </div>
      <div className="mt-4 flex h-3 overflow-hidden rounded-full bg-muted">
        {entries.map(([plan, n]) => (
          <div key={plan} className="ov-grow h-full" title={`${plan}: ${n}`} style={{ width: `${(n / total) * 100}%`, background: PLAN_COLORS[plan] || "#d4d4d8" }} />
        ))}
      </div>
      <div className="mt-4 space-y-2">
        {entries.map(([plan, n]) => (
          <div key={plan} className="flex items-center gap-2.5 text-[13px]">
            <span className="h-2.5 w-2.5 shrink-0 rounded-sm" style={{ background: PLAN_COLORS[plan] || "#d4d4d8" }} />
            <span className="flex-1 capitalize">{plan}</span>
            <span className="tabular-nums font-medium">{n.toLocaleString()}</span>
            <span className="w-16 text-right text-[12px] tabular-nums text-muted-foreground">{i.mrr_by_plan[plan] ? `${usd(i.mrr_by_plan[plan])}/mo` : "—"}</span>
          </div>
        ))}
      </div>
      <div className="mt-auto grid grid-cols-2 gap-2 pt-4 text-xs">
        <div className="rounded-lg bg-muted/40 px-3 py-2">
          <p className="text-[11px] text-muted-foreground">ARPU (paying)</p>
          <p className="mt-0.5 font-semibold tabular-nums">{i.paying_users ? usd(i.mrr / i.paying_users) : "—"}</p>
        </div>
        <div className="rounded-lg bg-muted/40 px-3 py-2">
          <p className="text-[11px] text-muted-foreground">AI credits used · 30d</p>
          <p className="mt-0.5 font-semibold tabular-nums">{Math.round(i.ai_credits_30d).toLocaleString()} <span className="font-normal text-muted-foreground">· {i.ai_users_30d} users</span></p>
        </div>
      </div>
    </div>
  );
}

// Free users most likely to pay, with the signals behind the score.
function LeadsPanel({ leads, onFindUser }: { leads: Lead[]; onFindUser?: (email: string) => void }) {
  const [all, setAll] = useState(false);
  const shown = all ? leads : leads.slice(0, 8);
  return (
    <div className="ov-rise overflow-hidden rounded-2xl surface">
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 pb-3 pt-4 sm:px-5">
        <div>
          <p className="flex items-center gap-2 text-sm font-semibold"><Sparkles className="h-4 w-4 text-[var(--dz-green-strong)] dark:text-brand" /> Upgrade leads</p>
          <p className="mt-0.5 text-[12px] text-muted-foreground">Free users showing intent: unpaid checkouts, plan-limit hits, heavy usage. Highest score first.</p>
        </div>
        <span className="text-[12px] text-muted-foreground">{leads.length} lead{leads.length === 1 ? "" : "s"}</span>
      </div>
      {leads.length === 0 ? (
        <p className="border-t border-[var(--dz-hairline)] px-5 py-10 text-center text-[13px] text-muted-foreground">No free users are showing upgrade signals right now.</p>
      ) : (
        <div className="overflow-x-auto border-t border-[var(--dz-hairline)]">
          <table className="w-full min-w-[760px] text-left text-[13px]">
            <thead>
              <tr className="text-[11px] uppercase tracking-wide text-muted-foreground">
                <th className="px-5 py-2 font-medium">User</th>
                <th className="px-3 py-2 font-medium">Signals</th>
                <th className="px-3 py-2 font-medium">Usage</th>
                <th className="px-3 py-2 font-medium">Last active</th>
                <th className="px-3 py-2 text-right font-medium">Score</th>
                <th className="px-5 py-2" />
              </tr>
            </thead>
            <tbody>
              {shown.map((l) => (
                <tr key={l.user_id} className="border-t border-[var(--dz-hairline)] align-middle hover:bg-foreground/[0.02]">
                  <td className="px-5 py-2.5">
                    <div className="flex items-center gap-2">
                      <span className="text-[15px] leading-none" title={l.country || "unknown"}>{flag(l.country)}</span>
                      <div className="min-w-0">
                        <p className="max-w-[240px] truncate font-medium">{l.email}</p>
                        <p className="text-[11.5px] text-muted-foreground">joined {timeAgo(l.created_at)}</p>
                      </div>
                    </div>
                  </td>
                  <td className="px-3 py-2.5">
                    <div className="flex max-w-[300px] flex-wrap gap-1">
                      {l.checkout_plan && <Chip tone="green" icon={ShoppingCart}>Unpaid {l.checkout_plan} checkout</Chip>}
                      {l.limit_hits > 0 && <Chip tone="violet" icon={ShieldAlert}>Hit plan limit ×{l.limit_hits}</Chip>}
                      {l.bandwidth_pct >= 50 && <Chip tone="amber" icon={HardDrive}>{Math.round(l.bandwidth_pct)}% bandwidth</Chip>}
                      {l.deploys_14d >= 5 && <Chip tone="sky" icon={Rocket}>{l.deploys_14d} deploys · 14d</Chip>}
                    </div>
                  </td>
                  <td className="px-3 py-2.5 text-[12.5px] tabular-nums text-muted-foreground">
                    {l.projects} project{l.projects === 1 ? "" : "s"} · {l.deploys_14d} deploy{l.deploys_14d === 1 ? "" : "s"}
                  </td>
                  <td className="px-3 py-2.5 text-[12.5px] text-muted-foreground">{l.last_active ? timeAgo(l.last_active) : "—"}</td>
                  <td className="px-3 py-2.5 text-right">
                    <span className="inline-flex min-w-[2.5rem] justify-center rounded-md bg-[var(--dz-green)]/15 px-1.5 py-0.5 text-[12px] font-semibold tabular-nums text-[var(--dz-green-strong)] dark:text-brand">{l.score}</span>
                  </td>
                  <td className="px-5 py-2.5">
                    <div className="flex justify-end gap-1">
                      <button type="button" onClick={() => onFindUser?.(l.email)} title="Open in Users"
                        className="flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground">
                        <Search className="h-3.5 w-3.5" />
                      </button>
                      <a href={`mailto:${l.email}`} title="Email this user"
                        className="flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground">
                        <Mail className="h-3.5 w-3.5" />
                      </a>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {leads.length > 8 && (
            <button type="button" onClick={() => setAll((v) => !v)} className="w-full border-t border-[var(--dz-hairline)] py-2.5 text-[12.5px] text-muted-foreground hover:text-foreground">
              {all ? "Show fewer" : `Show all ${leads.length}`}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

function Chip({ tone, icon: Icon, children }: { tone: string; icon: React.ComponentType<{ className?: string }>; children: React.ReactNode }) {
  const cls: Record<string, string> = {
    green: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
    violet: "bg-violet-500/10 text-violet-700 dark:text-violet-400",
    amber: "bg-amber-500/10 text-amber-700 dark:text-amber-400",
    sky: "bg-sky-500/10 text-sky-700 dark:text-sky-400",
  };
  return (
    <span className={`inline-flex items-center gap-1 whitespace-nowrap rounded-md px-1.5 py-0.5 text-[11.5px] font-medium ${cls[tone]}`}>
      <Icon className="h-3 w-3" />{children}
    </span>
  );
}

function CountriesPanel({ c }: { c: Insights["countries"] }) {
  const total = Math.max(1, sum(c.map((x) => x.users)));
  const max = Math.max(1, ...c.map((x) => x.users));
  return (
    <div className="ov-rise rounded-2xl surface p-4 sm:p-5">
      <p className="text-sm font-semibold">Where users sign up from</p>
      <div className="mt-3 space-y-2">
        {c.map((x, i) => (
          <div key={x.country} className="flex items-center gap-2.5 text-[12.5px]">
            <span className="w-5 text-[15px] leading-none">{flag(x.country)}</span>
            <span className="w-9 font-mono text-[11.5px] text-muted-foreground">{x.country === "??" ? "—" : x.country}</span>
            <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
              <div className="ov-grow h-full rounded-full bg-foreground/40" style={{ width: `${(x.users / max) * 100}%`, animationDelay: `${i * 50}ms` }} />
            </div>
            <span className="w-16 text-right tabular-nums text-muted-foreground">{x.users} · {pct(x.users, total)}%</span>
          </div>
        ))}
      </div>
    </div>
  );
}

// ── Page ──────────────────────────────────────────────────────────────────
export function OverviewDashboard({
  apiBase, headers, refreshKey, onNavigate, onFindUser,
}: {
  apiBase: string; headers: () => Record<string, string>; refreshKey?: number;
  onNavigate?: (tab: string) => void; onFindUser?: (email: string) => void;
}) {
  // Cached via SWR so returning to the admin Overview paints instantly;
  // keepPreviousData keeps the dashboard up during the Live/refresh revalidate.
  const fetcher = (path: string) => async () => {
    const res = await fetch(`${apiBase}/api/v1/admin/${path}`, { headers: headers() });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.json();
  };
  const { data: o, error, mutate } = useSWR<Overview>("admin:overview", fetcher("overview"), { keepPreviousData: true });
  const { data: ins, error: insErr, mutate: mutateIns } = useSWR<Insights>("admin:insights", fetcher("insights"), { keepPreviousData: true });
  const err = error ? "Couldn't load overview" : "";
  // The admin header's Live/refresh control bumps refreshKey → revalidate.
  useEffect(() => { if (refreshKey !== undefined) { void mutate(); void mutateIns(); } }, [refreshKey, mutate, mutateIns]);

  const k = useMemo(() => {
    if (!o) return null;
    const s = o.series;
    return {
      signups: halves(s.signups), deploys: halves(s.deploys_started), tunnels: halves(s.tunnel_sessions), traffic: halves(s.app_visitors),
    };
  }, [o]);

  if (err && !o) return <div className="rounded-2xl border border-red-500/30 bg-red-500/5 px-4 py-6 text-center text-sm text-red-600 dark:text-red-400">{err}</div>;
  if (!o || !k) {
    return (
      <div className="space-y-3">
        <div className="h-[132px] animate-pulse rounded-2xl bg-muted/50" />
        <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
          {Array.from({ length: 6 }).map((_, i) => <div key={i} className="h-[132px] animate-pulse rounded-2xl bg-muted/50" />)}
        </div>
        <div className="flex justify-center py-2"><Loader2 className="h-4 w-4 animate-spin text-muted-foreground" /></div>
      </div>
    );
  }

  const kpiGrid = "grid grid-cols-1 gap-3 @md:grid-cols-2 @3xl:grid-cols-3 @7xl:grid-cols-6";

  return (
    <div className="@container space-y-4">
      <DashMotion />

      {ins ? <AttentionQueue a={ins.attention} onNavigate={onNavigate} /> : insErr ? null : <div className="h-[132px] animate-pulse rounded-2xl bg-muted/50" />}

      {/* ── Business ── */}
      {ins && (
        <>
          <SectionLabel action={<button onClick={() => onNavigate?.("payments")} className="text-[12px] text-muted-foreground hover:text-foreground">Payments →</button>}>Business</SectionLabel>
          <div className={kpiGrid}>
            <KpiCard icon={DollarSign} label="MRR" value={ins.mrr} format={usd} delay={0}
              sub={<>{ins.paying_users} paying subscription{ins.paying_users === 1 ? "" : "s"}</>} onClick={() => onNavigate?.("payments")} />
            <KpiCard icon={CreditCard} label="Revenue" period="30d" value={ins.revenue_30d} format={usd} delay={40}
              cur={ins.revenue_30d} prev={ins.revenue_prev_30d} span={30}
              sub={<>prev 30d: {usd(ins.revenue_prev_30d)}</>} onClick={() => onNavigate?.("payments")} />
            <KpiCard icon={UserCheck} label="Paid conversion" value={pct(ins.paying_users, sum(Object.values(ins.plan_mix)))} format={(n) => `${n}%`} delay={80}
              sub={<>{ins.paying_users} of {sum(Object.values(ins.plan_mix)).toLocaleString()} users pay</>} onClick={() => onNavigate?.("users")} />
            <KpiCard icon={ShoppingCart} label="Abandoned checkouts" period="30d" value={ins.abandoned_30d} delay={120}
              sub={<><span className="text-foreground">{usd(ins.abandoned_value_30d)}</span>/mo left on the table · {ins.abandoned_users_30d} users</>} onClick={() => onNavigate?.("payments")} />
            <KpiCard icon={UserPlus} label="Signups" period="7d" value={ins.signups_7d} delay={160}
              cur={ins.signups_7d} prev={ins.signups_prev_7d} span={7}
              sub={<>prev 7d: {ins.signups_prev_7d}</>} onClick={() => onNavigate?.("users")} />
            <KpiCard icon={Activity} label="Active users" period="7d" value={ins.active_7d} delay={200}
              sub={<>deployed, tunnelled, used AI or signed in</>} onClick={() => onNavigate?.("users")} />
          </div>
        </>
      )}

      {/* ── Platform ── */}
      <SectionLabel action={<button onClick={() => onNavigate?.("analytics")} className="text-[12px] text-muted-foreground hover:text-foreground">Analytics →</button>}>Platform</SectionLabel>
      <div className={kpiGrid}>
        <KpiCard icon={Users} label="Users" value={o.users_total} delay={0}
          cur={k.signups.cur} prev={k.signups.prev} series={k.signups.recent}
          sub={<><span className="text-foreground">+{k.signups.cur}</span> in 14d · {o.users_paid} on paid plans</>}
          onClick={() => onNavigate?.("users")} />
        <KpiCard icon={Rocket} label="Deploys" period="14d" value={k.deploys.cur} delay={40}
          cur={k.deploys.cur} prev={k.deploys.prev} series={k.deploys.recent}
          sub={<>today: {o.deploys_ok_today}/{o.deploys_today} succeeded</>} onClick={() => onNavigate?.("projects")} />
        <KpiCard icon={Activity} label="Apps online" value={(o.projects_by_status.running || 0) + (o.projects_by_status.sleeping || 0)} delay={80}
          sub={<>{o.projects_by_status.sleeping || 0} asleep · {o.projects_total} total</>} onClick={() => onNavigate?.("projects")} />
        <KpiCard icon={Radio} label="Tunnel sessions" period="14d" value={k.tunnels.cur} delay={120}
          cur={k.tunnels.cur} prev={k.tunnels.prev} series={k.tunnels.recent}
          sub={<><span className="text-foreground">{o.tunnels_live}</span> live now</>} onClick={() => onNavigate?.("sessions")} />
        <KpiCard icon={Globe} label="App visitors" period="14d" value={k.traffic.cur} delay={160}
          cur={k.traffic.cur} prev={k.traffic.prev} series={k.traffic.recent}
          sub={<>daily uniques, all apps</>} onClick={() => onNavigate?.("website")} />
        <KpiCard icon={HardDrive} label="Bandwidth" period="month" value={o.bandwidth_month_bytes} format={fmtBytes} delay={200}
          sub={<>{o.servers_active}/{o.servers_total} platform servers up</>} onClick={() => onNavigate?.("infra")} />
      </div>

      <div className="grid gap-4 @5xl:grid-cols-3">
        <div className="min-w-0 @5xl:col-span-2"><ActivityChart o={o} /></div>
        <HealthRing o={o} onNavigate={onNavigate} />
      </div>

      {/* ── Growth ── */}
      {ins && (
        <>
          <SectionLabel>Growth</SectionLabel>
          <div className="grid gap-4 @3xl:grid-cols-2 @6xl:grid-cols-3">
            <FunnelPanel f={ins.funnel} />
            <PlanMixPanel i={ins} />
            <div className="@3xl:col-span-2 @6xl:col-span-1"><CountriesPanel c={ins.countries} /></div>
          </div>
          <LeadsPanel leads={ins.leads} onFindUser={onFindUser} />
        </>
      )}

      <SectionLabel>Activity</SectionLabel>
      <div className="grid gap-4 @3xl:grid-cols-2">
        <ActivityFeed o={o} />
        <Stacks o={o} />
      </div>
    </div>
  );
}
