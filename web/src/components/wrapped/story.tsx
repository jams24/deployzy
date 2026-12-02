"use client";

import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import Link from "next/link";
import { ArrowClockwiseIcon, CaretLeftIcon, CaretRightIcon, DownloadSimpleIcon, PauseIcon, PlayIcon, ShareNetworkIcon, XIcon } from "@phosphor-icons/react";
import {
  MONTHS, MONTHS_LONG, RACK_PATH, WEEKDAYS, firstName, fmtBytes, fmtDay, fmtHour, fmtMinutes, fmtNum,
  heatmapCols, level, renderShareCard, shareText, type Wrapped,
} from "@/lib/wrapped";

// The Wrapped story player: full-screen, tap/arrow to move, hold to pause.

const SLIDE_MS = 7000;

function useReducedMotion() {
  const [r, setR] = useState(false);
  useEffect(() => {
    const m = window.matchMedia("(prefers-reduced-motion: reduce)");
    const on = () => setR(m.matches);
    on();
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return r;
}

function CountUp({ to, format = fmtNum, ms = 1300 }: { to: number; format?: (n: number) => string; ms?: number }) {
  const [v, setV] = useState(0);
  const reduced = useReducedMotion();
  useEffect(() => {
    if (reduced || to <= 0) return;
    let raf = 0;
    const t0 = performance.now();
    const tick = (t: number) => {
      const p = Math.min(1, (t - t0) / ms);
      setV(Math.round(to * (1 - Math.pow(1 - p, 3))));
      if (p < 1) raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [to, ms, reduced]);
  return <>{format(reduced || to <= 0 ? to : v)}</>;
}

function Rack({ className = "h-5 w-5", animate = false }: { className?: string; animate?: boolean }) {
  const units = RACK_PATH.split(" M").map((d, i) => (i ? "M" + d : d));
  return (
    <svg viewBox="0 0 22.58 24" className={className} aria-hidden>
      {units.map((d, i) => (
        <path key={i} d={d} fill="currentColor" className={animate ? "wr-unit" : undefined} style={animate ? { animationDelay: `${i * 140}ms` } : undefined} />
      ))}
    </svg>
  );
}

function Eyebrow({ children }: { children: ReactNode }) {
  return <p className="font-mono text-[11px] font-medium uppercase tracking-[0.16em] text-white/50">{children}</p>;
}

// A "rack unit" row: LED, mono label, value — the brand mark, as a stat.
function Unit({ label, value, tone = "brand", delay = 0 }: { label: string; value: ReactNode; tone?: "brand" | "live" | "dim"; delay?: number }) {
  const led = tone === "live" ? "bg-[#2BD4A0] shadow-[0_0_10px_#2BD4A0]" : tone === "dim" ? "bg-white/25" : "bg-[#6E8EFF] shadow-[0_0_10px_#6E8EFF]";
  return (
    <div className="wr-in flex items-center gap-3 rounded-[12px] border border-white/[0.08] bg-white/[0.035] px-3.5 py-2.5" style={{ animationDelay: `${delay}ms` }}>
      <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${led}`} />
      <span className="font-mono text-[10.5px] uppercase tracking-[0.14em] text-white/50">{label}</span>
      <span className="ml-auto min-w-0 truncate text-right text-[15px] font-semibold tabular-nums text-white">{value}</span>
    </div>
  );
}

function Heatmap({ w, compact = false }: { w: Wrapped; compact?: boolean }) {
  const cols = useMemo(() => heatmapCols(w.year, w.days), [w]);
  const max = Math.max(1, ...Object.values(w.days));
  const shade = ["bg-white/[0.06]", "bg-[#2B59FF]/35", "bg-[#2B59FF]/60", "bg-[#4F76FF]/85", "bg-[#8CA6FF]"];
  return (
    <div className="w-full">
      <div className="grid w-full gap-[2px]" style={{ gridTemplateColumns: `repeat(${cols.length}, minmax(0, 1fr))` }}>
        {cols.map((col, ci) => (
          <div key={ci} className="grid gap-[2px]" style={{ gridTemplateRows: "repeat(7, minmax(0, 1fr))" }}>
            {col.map((n, ri) => (
              <span
                key={ri}
                className={`aspect-square rounded-[1.5px] ${n < 0 ? "opacity-0" : shade[level(n, max)]} ${compact ? "" : "wr-cell"}`}
                style={compact ? undefined : { animationDelay: `${ci * 14}ms` }}
              />
            ))}
          </div>
        ))}
      </div>
      {!compact && (
        <div className="mt-1.5 flex justify-between font-mono text-[9.5px] uppercase tracking-[0.12em] text-white/35">
          <span>Jan</span><span>Apr</span><span>Jul</span><span>Oct</span><span>Dec</span>
        </div>
      )}
    </div>
  );
}

// Twelve mini calendars: the year at a size you can actually read.
function MonthGrid({ w }: { w: Wrapped }) {
  const max = Math.max(1, ...Object.values(w.days));
  const shade = ["bg-white/[0.06]", "bg-[#2B59FF]/35", "bg-[#2B59FF]/60", "bg-[#4F76FF]/85", "bg-[#8CA6FF]"];
  return (
    <div className="grid grid-cols-3 gap-x-4 gap-y-3">
      {MONTHS.map((m, mi) => {
        const first = new Date(Date.UTC(w.year, mi, 1)).getUTCDay();
        const len = new Date(Date.UTC(w.year, mi + 1, 0)).getUTCDate();
        const total = w.months[mi] ?? 0;
        return (
          <div key={m} className="wr-in" style={{ animationDelay: `${mi * 45}ms` }}>
            <div className="mb-1 flex items-baseline justify-between font-mono text-[9.5px] uppercase tracking-[0.12em]">
              <span className="text-white/55">{m}</span>
              <span className={total ? "text-white/80" : "text-white/25"}>{total}</span>
            </div>
            <div className="grid grid-cols-7 gap-[2px]">
              {Array.from({ length: first }).map((_, i) => <span key={`b${i}`} />)}
              {Array.from({ length: len }).map((_, d) => {
                const key = `${w.year}-${String(mi + 1).padStart(2, "0")}-${String(d + 1).padStart(2, "0")}`;
                return <span key={key} className={`aspect-square rounded-[2px] ${shade[level(w.days[key] || 0, max)]}`} />;
              })}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function Bars({ values, labels, peakText }: { values: number[]; labels: string[]; peakText?: (i: number) => string }) {
  const max = Math.max(1, ...values);
  const peak = values.indexOf(Math.max(...values));
  return (
    <div>
      <div className="flex h-28 items-end gap-[3px]">
        {values.map((v, i) => (
          <div key={i} className="flex h-full flex-1 flex-col justify-end">
            <div
              className={`wr-bar w-full rounded-t-[3px] ${i === peak && v > 0 ? "bg-[#6E8EFF]" : "bg-white/[0.14]"}`}
              style={{ height: `${Math.max(v > 0 ? 6 : 2, (v / max) * 100)}%`, animationDelay: `${i * 35}ms` }}
              title={peakText?.(i)}
            />
          </div>
        ))}
      </div>
      <div className="mt-1.5 flex gap-[3px] font-mono text-[9px] uppercase text-white/35">
        {labels.map((l, i) => <span key={i} className={`flex-1 text-center ${i === peak ? "text-white/80" : ""}`}>{l}</span>)}
      </div>
    </div>
  );
}

function Big({ children }: { children: ReactNode }) {
  return <p className="wr-in mt-2 text-[64px] font-semibold leading-[0.95] tracking-[-0.045em] tabular-nums text-white sm:text-[76px]">{children}</p>;
}

// ---- Slides -----------------------------------------------------------------

type Slide = { id: string; render: (w: Wrapped) => ReactNode; ms?: number };

function bootLines(w: Wrapped): [string, string][] {
  const l: [string, string][] = [["reading deploy logs", fmtNum(w.deploys)]];
  if (w.builds) l.push(["timing your builds", fmtMinutes(w.build_minutes)]);
  if (w.visitors) l.push(["counting visitors", fmtNum(w.visitors)]);
  if (w.tunnel_sessions) l.push(["replaying tunnels", fmtNum(w.tunnel_sessions)]);
  l.push(["finding your rhythm", "done"]);
  return l;
}

const SLIDES: Slide[] = [
  {
    id: "boot", ms: 6000,
    render: (w) => (
      <div className="flex h-full flex-col">
        <div className="rounded-[14px] border border-white/[0.08] bg-black/40 p-4 font-mono text-[12px] leading-[1.9]">
          <p className="wr-in text-white/80"><span className="text-[#6E8EFF]">$</span> deployzy wrapped --year {w.year}</p>
          {bootLines(w).map(([a, b], i) => (
            <p key={a} className="wr-in flex text-white/55" style={{ animationDelay: `${350 + i * 380}ms` }}>
              <span className="text-white/30">→&nbsp;</span>{a}
              <span className="ml-auto text-[#2BD4A0]">✓ {b}</span>
            </p>
          ))}
        </div>
        <div className="mt-auto pb-2">
          <Rack className="wr-in h-10 w-10 text-[#6E8EFF]" animate />
          <h2 className="wr-in mt-5 text-[46px] font-semibold leading-[1.02] tracking-[-0.04em] text-white sm:text-[54px]" style={{ animationDelay: "500ms" }}>
            Your {w.year},<br /><span className="text-[#6E8EFF]">deployed.</span>
          </h2>
          <p className="wr-in mt-3 text-[14px] text-white/55" style={{ animationDelay: "800ms" }}>
            {firstName(w.name)}, here&rsquo;s everything you shipped this year.
          </p>
        </div>
      </div>
    ),
  },
  {
    id: "deploys",
    render: (w) => (
      <div className="flex h-full flex-col">
        <Eyebrow>Deploys shipped</Eyebrow>
        <Big><CountUp to={w.deploys} /></Big>
        <p className="wr-in mt-3 text-[15px] leading-snug text-white/65" style={{ animationDelay: "200ms" }}>
          across <b className="font-semibold text-white">{w.projects_shipped} project{w.projects_shipped === 1 ? "" : "s"}</b> on{" "}
          <b className="font-semibold text-white">{w.active_days} day{w.active_days === 1 ? "" : "s"}</b>.
        </p>
        <div className="mt-auto pt-6">
          <MonthGrid w={w} />
        </div>
      </div>
    ),
  },
  {
    id: "rhythm",
    render: (w) => {
      const peakMonth = w.months.indexOf(Math.max(...w.months));
      return (
        <div className="flex h-full flex-col">
          <Eyebrow>Longest streak</Eyebrow>
          <Big><CountUp to={w.longest_streak} /> <span className="text-[30px] tracking-[-0.02em] text-white/60">day{w.longest_streak === 1 ? "" : "s"}</span></Big>
          <p className="wr-in mt-3 text-[15px] text-white/65" style={{ animationDelay: "200ms" }}>
            {w.longest_streak > 1 ? <>in a row, ending {fmtDay(w.streak_end)}.</> : <>One good day can be a streak too.</>}
          </p>
          <div className="mt-6 space-y-2">
            {w.busiest_day && <Unit label="Busiest day" value={`${fmtDay(w.busiest_day)} · ${w.busiest_day_deploys} deploys`} delay={300} />}
            <Unit label="Loudest month" value={MONTHS_LONG[peakMonth]} tone="live" delay={420} />
          </div>
          <div className="mt-auto">
            <Bars values={w.months} labels={MONTHS.map((m) => m[0])} />
          </div>
        </div>
      );
    },
  },
  {
    id: "clock",
    render: (w) => {
      const night = w.hours.reduce((a, n, h) => a + (h >= 22 || h < 5 ? n : 0), 0);
      const nightPct = w.deploys ? Math.round((night / w.deploys) * 100) : 0;
      const topDay = w.weekdays.indexOf(Math.max(...w.weekdays));
      return (
        <div className="flex h-full flex-col">
          <Eyebrow>Your shipping hour</Eyebrow>
          <Big>{fmtHour(w.peak_hour)}</Big>
          <p className="wr-in mt-3 text-[15px] text-white/65" style={{ animationDelay: "200ms" }}>
            {nightPct >= 25
              ? <><b className="font-semibold text-white">{nightPct}%</b> of your deploys went out after dark.</>
              : <><b className="font-semibold text-white">{WEEKDAYS[topDay]}s</b> were your day to ship.</>}
          </p>
          <div className="mt-auto space-y-6">
            <div>
              <Eyebrow>By hour</Eyebrow>
              <div className="mt-3"><Bars values={w.hours} labels={w.hours.map((_, h) => (h % 6 === 0 ? String(h) : ""))} /></div>
            </div>
            <div>
              <Eyebrow>By weekday</Eyebrow>
              <div className="mt-3"><Bars values={w.weekdays} labels={WEEKDAYS.map((d) => d.slice(0, 2))} /></div>
            </div>
          </div>
        </div>
      );
    },
  },
  {
    id: "projects",
    render: (w) => (
      <div className="flex h-full flex-col">
        <Eyebrow>Most deployed</Eyebrow>
        <p className="wr-in mt-3 flex items-center gap-2.5 break-all font-mono text-[30px] font-semibold leading-tight tracking-[-0.02em] text-white sm:text-[34px]">
          <span className="h-2.5 w-2.5 shrink-0 rounded-full bg-[#2BD4A0] shadow-[0_0_12px_#2BD4A0]" />
          {w.top_project || "—"}
        </p>
        <p className="wr-in mt-2 text-[15px] text-white/65" style={{ animationDelay: "150ms" }}>
          <b className="font-semibold text-white"><CountUp to={w.top_project_deploys} /> deploys</b>. You couldn&rsquo;t leave it alone.
        </p>
        <div className="mt-auto space-y-2">
          <Unit label="Projects started" value={w.projects_created} delay={200} />
          {w.first_project && <Unit label="First of the year" value={<><span className="font-mono">{w.first_project}</span> <span className="text-white/45">· {fmtDay(w.first_project_at)}</span></>} delay={300} />}
          {w.top_framework && <Unit label="Go-to stack" value={w.top_framework} tone="live" delay={400} />}
          {w.databases_created > 0 && <Unit label="Databases" value={w.databases_created} delay={500} />}
          {w.domains_added > 0 && <Unit label="Custom domains" value={w.domains_added} delay={600} />}
        </div>
      </div>
    ),
  },
  {
    id: "traffic",
    render: (w) => (
      <div className="flex h-full flex-col">
        <Eyebrow>People who showed up</Eyebrow>
        <Big><CountUp to={w.visitors} /></Big>
        <p className="wr-in mt-3 text-[15px] text-white/65" style={{ animationDelay: "200ms" }}>unique visitors across the apps you shipped.</p>
        <div className="mt-auto space-y-2">
          <Unit label="Page views" value={fmtNum(w.pageviews)} delay={200} />
          {w.bandwidth_bytes > 0 && <Unit label="Data served" value={fmtBytes(w.bandwidth_bytes)} delay={300} />}
          {w.top_visited && <Unit label="Crowd favourite" value={<span className="font-mono">{w.top_visited}</span>} tone="live" delay={400} />}
        </div>
      </div>
    ),
  },
  {
    id: "builds",
    render: (w) => (
      <div className="flex h-full flex-col">
        <Eyebrow>Time in the builder</Eyebrow>
        <Big>{fmtMinutes(w.build_minutes)}</Big>
        <p className="wr-in mt-3 text-[15px] text-white/65" style={{ animationDelay: "200ms" }}>
          {w.build_failures > 0
            ? <>You met <span className="font-mono text-[#FF8A8A]">Build failed</span> {w.build_failures} time{w.build_failures === 1 ? "" : "s"}. You shipped anyway.</>
            : <>Not a single failed build. Suspiciously clean.</>}
        </p>
        <div className="mt-auto space-y-2">
          <Unit label="Builds" value={fmtNum(w.builds)} delay={200} />
          {w.build_failures > 0 && <Unit label="Failures survived" value={w.build_failures} tone="dim" delay={300} />}
          {w.ai_fixes > 0 && <Unit label="Fixed by the AI" value={w.ai_fixes} tone="live" delay={400} />}
          {w.ai_calls > 0 && <Unit label="AI agent runs" value={fmtNum(w.ai_calls)} delay={500} />}
        </div>
      </div>
    ),
  },
  {
    id: "tunnels",
    render: (w) => (
      <div className="flex h-full flex-col">
        <Eyebrow>Localhost, online</Eyebrow>
        <Big><CountUp to={w.tunnel_sessions} /></Big>
        <p className="wr-in mt-3 text-[15px] text-white/65" style={{ animationDelay: "200ms" }}>tunnels opened from your machine to the internet.</p>
        <div className="mt-auto space-y-2">
          <Unit label="Requests through" value={fmtNum(w.tunnel_requests)} delay={200} />
          <Unit label="Data tunnelled" value={fmtBytes(w.tunnel_bytes)} delay={300} />
          <Unit label="Hours connected" value={fmtNum(Math.round(w.tunnel_hours))} tone="live" delay={400} />
        </div>
      </div>
    ),
  },
  {
    id: "persona",
    render: (w) => (
      <div className="flex h-full flex-col justify-center">
        <Rack className="h-14 w-14 text-[#6E8EFF]" animate />
        <div className="mt-8"><Eyebrow>Your {w.year} type</Eyebrow></div>
        <h2 className="wr-in mt-3 text-[48px] font-semibold leading-[1] tracking-[-0.04em] text-white sm:text-[56px]" style={{ animationDelay: "300ms" }}>
          {w.persona.title}
        </h2>
        <p className="wr-in mt-4 max-w-[30ch] text-[16px] leading-snug text-white/65" style={{ animationDelay: "500ms" }}>{w.persona.line}</p>
        {!!w.top_percent && (
          <p className="wr-in mt-6 inline-flex w-fit items-center gap-2 rounded-full border border-white/15 px-3 py-1.5 font-mono text-[12px] text-white/80" style={{ animationDelay: "700ms" }}>
            <span className="h-1.5 w-1.5 rounded-full bg-[#2BD4A0]" /> Top {w.top_percent}% of shippers on Deployzy
          </p>
        )}
      </div>
    ),
  },
];

function slidesFor(w: Wrapped): Slide[] {
  return SLIDES.filter((s) => {
    switch (s.id) {
      case "deploys": case "rhythm": case "clock": case "projects": return w.deploys > 0;
      case "traffic": return w.visitors > 0 || w.pageviews > 0;
      case "builds": return w.builds > 0 || w.build_failures > 0;
      case "tunnels": return w.tunnel_sessions > 0;
      default: return true;
    }
  });
}

// ---- Summary (the shareable card) -----------------------------------------

function Summary({ w, onReplay }: { w: Wrapped; onReplay: () => void }) {
  const [busy, setBusy] = useState<"" | "share" | "save">("");
  const [note, setNote] = useState("");

  async function save() {
    setBusy("save");
    try {
      const blob = await renderShareCard(w);
      if (blob) {
        const a = document.createElement("a");
        a.href = URL.createObjectURL(blob);
        a.download = `deployzy-wrapped-${w.year}.png`;
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href), 4000);
      }
    } finally { setBusy(""); }
  }

  async function share() {
    setBusy("share");
    const text = shareText(w);
    const url = "https://deployzy.com/wrapped";
    try {
      const blob = await renderShareCard(w);
      const file = blob ? new File([blob], `deployzy-wrapped-${w.year}.png`, { type: "image/png" }) : null;
      if (file && navigator.canShare?.({ files: [file] })) {
        await navigator.share({ files: [file], text: `${text} ${url}` });
      } else if (navigator.share) {
        await navigator.share({ text, url });
      } else {
        await navigator.clipboard.writeText(`${text} ${url}`);
        setNote("Copied to your clipboard");
        setTimeout(() => setNote(""), 2500);
      }
    } catch { /* cancelled */ }
    setBusy("");
  }

  const since = new Date(w.member_since);
  return (
    <div className="flex h-full flex-col">
      <div className="wr-in relative overflow-hidden rounded-[20px] border border-white/[0.1] bg-[#0B0C10] p-5">
        <div aria-hidden className="pointer-events-none absolute -right-20 -top-24 h-56 w-56 rounded-full bg-[#2B59FF]/35 blur-3xl" />
        <div className="relative flex items-center gap-2 text-white">
          <Rack className="h-[18px] w-[18px]" />
          <span className="text-[15px] font-semibold tracking-[-0.02em]">deployzy</span>
          <span className="ml-auto font-mono text-[10.5px] uppercase tracking-[0.16em] text-white/50">Wrapped / {w.year}</span>
        </div>
        <p className="relative mt-5 truncate text-[30px] font-semibold leading-tight tracking-[-0.035em] text-white">{firstName(w.name)}&rsquo;s {w.year}</p>
        <div className="relative mt-2.5 flex flex-wrap gap-1.5">
          <span className="rounded-full bg-[#2B59FF] px-2.5 py-1 text-[12px] font-semibold text-white">{w.persona.title}</span>
          {!!w.top_percent && <span className="rounded-full border border-white/25 px-2.5 py-1 text-[12px] font-semibold text-white">Top {w.top_percent}%</span>}
        </div>
        <div className="relative mt-4 grid grid-cols-2 gap-2">
          {([
            ["Deploys", fmtNum(w.deploys), "live"],
            ["Streak", `${w.longest_streak} day${w.longest_streak === 1 ? "" : "s"}`, "brand"],
            ["Build time", fmtMinutes(w.build_minutes), "brand"],
            w.top_project ? ["Top project", w.top_project, "brand"] : ["Projects", String(w.projects_shipped), "brand"],
          ] as const).map(([l, v, tone], i) => (
            <div key={l} className="rounded-[12px] border border-white/[0.08] bg-white/[0.04] px-3 py-2.5">
              <p className="flex items-center gap-1.5 font-mono text-[9.5px] uppercase tracking-[0.14em] text-white/50">
                <span className={`h-1.5 w-1.5 rounded-full ${tone === "live" ? "bg-[#2BD4A0]" : "bg-[#6E8EFF]"}`} />{l}
              </p>
              <p className={`mt-1 truncate font-semibold text-white ${i === 3 && w.top_project ? "font-mono text-[15px]" : "text-[22px] tracking-[-0.02em]"}`}>{v}</p>
            </div>
          ))}
        </div>
        <div className="relative mt-4"><Heatmap w={w} compact /></div>
        <div className="relative mt-4 flex items-center border-t border-dashed border-white/15 pt-3 font-mono text-[10.5px] uppercase tracking-[0.12em]">
          <span className="text-white/80 normal-case tracking-normal">deployzy.com/wrapped</span>
          <span className="ml-auto text-white/40">since {MONTHS[since.getMonth()]} {since.getFullYear()}</span>
        </div>
      </div>

      <div className="mt-auto space-y-2 pt-4">
        {w.deploys === 0 && (
          <Link href="/new" className="flex h-11 w-full items-center justify-center rounded-full bg-white text-[14px] font-semibold text-black transition-opacity hover:opacity-90">
            Deploy your first app
          </Link>
        )}
        <div className="grid grid-cols-2 gap-2">
          <button type="button" onClick={share} disabled={!!busy}
            className="flex h-11 items-center justify-center gap-2 rounded-full bg-[#2B59FF] text-[14px] font-semibold text-white transition-[filter] hover:brightness-110 disabled:opacity-60">
            <ShareNetworkIcon weight="bold" className="h-4 w-4" /> {busy === "share" ? "Preparing…" : "Share"}
          </button>
          <button type="button" onClick={save} disabled={!!busy}
            className="flex h-11 items-center justify-center gap-2 rounded-full border border-white/15 text-[14px] font-semibold text-white transition-colors hover:bg-white/[0.06] disabled:opacity-60">
            <DownloadSimpleIcon weight="bold" className="h-4 w-4" /> {busy === "save" ? "Saving…" : "Save image"}
          </button>
        </div>
        <button type="button" onClick={onReplay} className="flex h-9 w-full items-center justify-center gap-1.5 text-[12.5px] text-white/55 transition-colors hover:text-white">
          <ArrowClockwiseIcon className="h-3.5 w-3.5" /> {note || "Replay"}
        </button>
      </div>
    </div>
  );
}

// ---- Player -----------------------------------------------------------------

export function WrappedStory({ data, error, onClose }: { data: Wrapped | null; error?: string; onClose: () => void }) {
  const slides = useMemo<Slide[]>(() => {
    if (!data) return [];
    return [...slidesFor(data), { id: "summary", ms: 0, render: () => null }];
  }, [data]);
  const [idx, setIdx] = useState(0);
  const [paused, setPaused] = useState(false);
  const [progress, setProgress] = useState(0);
  const [run, setRun] = useState(0); // bumps to restart animations on replay
  const holdRef = useRef(false);
  const holdTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const reduced = useReducedMotion();

  const last = slides.length - 1;
  const current = slides[idx];
  const duration = current?.ms === 0 ? 0 : current?.ms ?? SLIDE_MS;

  const go = useCallback((n: number) => {
    setIdx((i) => Math.max(0, Math.min(last, i + n)));
    setProgress(0);
  }, [last]);

  useEffect(() => {
    if (!data || !duration || paused) return;
    let raf = 0;
    const startedAt = performance.now() - progress * duration;
    const tick = (t: number) => {
      const p = (t - startedAt) / duration;
      if (p >= 1) { go(1); return; }
      setProgress(p);
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- progress is the resume point, not a trigger
  }, [data, idx, duration, paused, go, run]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "ArrowRight") go(1);
      else if (e.key === "ArrowLeft") go(-1);
      else if (e.key === "Escape") onClose();
      else if (e.key === " " && !(e.target as HTMLElement)?.closest?.("button,a,input")) { e.preventDefault(); setPaused((p) => !p); }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [go, onClose]);

  useEffect(() => {
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => { document.body.style.overflow = prev; };
  }, []);

  const replay = () => { setIdx(0); setProgress(0); setRun((r) => r + 1); setPaused(false); };

  // Tap zones: left third back, rest forward. Press-and-hold pauses.
  const onPointerDown = () => {
    holdRef.current = false;
    holdTimer.current = setTimeout(() => { holdRef.current = true; setPaused(true); }, 220);
  };
  const onPointerUp = (e: React.PointerEvent<HTMLDivElement>) => {
    if (holdTimer.current) clearTimeout(holdTimer.current);
    if (holdRef.current) { holdRef.current = false; setPaused(false); return; }
    if ((e.target as HTMLElement).closest("button,a")) return;
    const r = e.currentTarget.getBoundingClientRect();
    go(e.clientX - r.left < r.width / 3 ? -1 : 1);
  };

  return (
    <div className="wr-root fixed inset-0 z-[80] flex items-center justify-center bg-[#06070A] text-white" role="dialog" aria-modal="true" aria-label={`Deployzy Wrapped ${data?.year ?? ""}`}>
      <div aria-hidden className="wr-grid pointer-events-none absolute inset-0" />
      <div aria-hidden className="pointer-events-none absolute left-1/2 top-[-20%] h-[70vh] w-[70vh] -translate-x-1/2 rounded-full bg-[#2B59FF]/20 blur-[120px]" />

      <button type="button" onClick={onClose} aria-label="Close"
        className="absolute right-4 top-4 z-10 hidden h-10 w-10 items-center justify-center rounded-full text-white/60 transition-colors hover:bg-white/10 hover:text-white sm:flex">
        <XIcon className="h-5 w-5" />
      </button>

      {data && idx > 0 && (
        <button type="button" onClick={() => go(-1)} aria-label="Previous"
          className="absolute left-[calc(50%-290px)] z-10 hidden h-11 w-11 items-center justify-center rounded-full border border-white/15 bg-white/[0.04] text-white/80 transition-colors hover:bg-white/10 md:flex">
          <CaretLeftIcon weight="bold" className="h-4 w-4" />
        </button>
      )}
      {data && idx < last && (
        <button type="button" onClick={() => go(1)} aria-label="Next"
          className="absolute right-[calc(50%-290px)] z-10 hidden h-11 w-11 items-center justify-center rounded-full border border-white/15 bg-white/[0.04] text-white/80 transition-colors hover:bg-white/10 md:flex">
          <CaretRightIcon weight="bold" className="h-4 w-4" />
        </button>
      )}

      <div className="relative flex h-[100dvh] w-full flex-col overflow-hidden bg-[#0A0B0F] sm:h-[min(820px,calc(100dvh-48px))] sm:max-w-[440px] sm:rounded-[28px] sm:border sm:border-white/[0.09] sm:shadow-[0_40px_120px_-30px_rgba(43,89,255,0.45)]">
        {/* Progress */}
        <div className="flex gap-1 px-5 pt-4">
          {(slides.length ? slides : [0]).map((_, i) => (
            <div key={i} className="h-[3px] flex-1 overflow-hidden rounded-full bg-white/15">
              <div className="h-full rounded-full bg-white" style={{ width: i < idx ? "100%" : i === idx ? `${(duration ? progress : 1) * 100}%` : "0%" }} />
            </div>
          ))}
        </div>
        <div className="flex items-center gap-2 px-5 pt-3 text-white">
          <Rack className="h-4 w-4" />
          <span className="text-[13px] font-semibold tracking-[-0.01em]">deployzy</span>
          <span className="font-mono text-[10.5px] uppercase tracking-[0.16em] text-white/45">wrapped</span>
          <span className="ml-auto font-mono text-[10.5px] tabular-nums text-white/45">
            {String(idx + 1).padStart(2, "0")}/{String(Math.max(1, slides.length)).padStart(2, "0")}
          </span>
          {data && duration > 0 && (
            <button type="button" onClick={() => setPaused((p) => !p)} aria-label={paused ? "Play" : "Pause"}
              className="ml-1 flex h-7 w-7 items-center justify-center rounded-full text-white/60 hover:bg-white/10 hover:text-white">
              {paused ? <PlayIcon weight="fill" className="h-3.5 w-3.5" /> : <PauseIcon weight="fill" className="h-3.5 w-3.5" />}
            </button>
          )}
          <button type="button" onClick={onClose} aria-label="Close" className="flex h-7 w-7 items-center justify-center rounded-full text-white/60 hover:bg-white/10 hover:text-white sm:hidden">
            <XIcon className="h-4 w-4" />
          </button>
        </div>

        <div
          className="relative min-h-0 flex-1 select-none px-6 pb-6 pt-7"
          onPointerDown={current?.id === "summary" ? undefined : onPointerDown}
          onPointerUp={current?.id === "summary" ? undefined : onPointerUp}
          onPointerCancel={() => { holdRef.current = false; setPaused(false); }}
        >
          {error ? (
            <div className="flex h-full flex-col items-center justify-center text-center">
              <p className="text-[15px] text-white/75">{error}</p>
              <button type="button" onClick={onClose} className="mt-4 rounded-full border border-white/20 px-4 py-2 text-[13px]">Close</button>
            </div>
          ) : !data ? (
            <div className="rounded-[14px] border border-white/[0.08] bg-black/40 p-4 font-mono text-[12px] leading-[1.9] text-white/70">
              <p><span className="text-[#6E8EFF]">$</span> deployzy wrapped</p>
              <p className="text-white/45">→ reading your year<span className="wr-caret">▍</span></p>
            </div>
          ) : (
            <div key={`${idx}-${run}`} className={`h-full ${reduced ? "" : "wr-slide"}`}>
              {current?.id === "summary" ? <Summary w={data} onReplay={replay} /> : current?.render(data)}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
