"use client";

import * as React from "react";
import dynamic from "next/dynamic";
import Link from "next/link";
import { BookOpen, Check, Copy, MousePointerClick } from "lucide-react";
import { useSignedIn } from "@/lib/use-signed-in";

const DeployField = dynamic(() => import("./deploy-field"), { ssr: false });

// Honest one-line facts rendered as a Greptile-style mono caps strip.
const FACTS = ["~30s git push → live", "4 managed databases", "Any VPS, or our cloud", "$0 to start"];

function InstallCopy() {
  const [copied, setCopied] = React.useState(false);
  const cmd = "npm i -g deployzy";
  return (
    <button
      type="button"
      onClick={() => navigator.clipboard?.writeText(cmd).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1600); })}
      className="group inline-flex items-center gap-2.5 rounded-full border border-foreground/12 bg-foreground/[0.03] py-1.5 pl-3.5 pr-2 font-mono text-[12.5px] text-muted-foreground transition-colors hover:border-foreground/25 hover:text-foreground"
      aria-label={`Copy ${cmd}`}
    >
      <span className="text-[var(--dz-green-strong)] dark:text-brand">$</span>
      {cmd}
      <span className="flex h-6 w-6 items-center justify-center rounded-full bg-foreground/[0.06]">
        {copied ? <Check className="h-3 w-3 text-[var(--dz-green-strong)] dark:text-brand" /> : <Copy className="h-3 w-3" />}
      </span>
    </button>
  );
}

// A small crop-mark cross, Greptile's blueprint detail.
function Tick({ className = "" }: { className?: string }) {
  return (
    <span aria-hidden className={`pointer-events-none absolute h-3 w-3 text-foreground/25 ${className}`}>
      <span className="absolute left-1/2 top-0 h-full w-px -translate-x-1/2 bg-current" />
      <span className="absolute top-1/2 left-0 h-px w-full -translate-y-1/2 bg-current" />
    </span>
  );
}

export function Hero() {
  const frame = React.useRef<HTMLDivElement>(null);
  const [deploys, setDeploys] = React.useState(0);
  const loggedIn = useSignedIn();
  const onDeploy = React.useCallback((byVisitor: boolean) => { if (byVisitor) setDeploys((n) => n + 1); }, []);
  const rise = (d: number) => ({ className: "rise", style: { animationDelay: `${d}s` } });

  return (
    <section className="px-2 pt-2 sm:px-3 sm:pt-3">
      <div className="relative overflow-hidden rounded-[22px] border border-foreground/10 bg-muted/50 sm:rounded-[28px]">
        {/* Blueprint guides */}
        <span aria-hidden className="pointer-events-none absolute inset-y-0 left-[max(1.25rem,4.5%)] hidden border-l border-dashed border-foreground/12 lg:block" />
        <span aria-hidden className="pointer-events-none absolute inset-y-0 right-[max(1.25rem,4.5%)] hidden border-r border-dashed border-foreground/12 lg:block" />
        <Tick className="left-[max(1.25rem,4.5%)] top-4 -translate-x-1/2" />
        <Tick className="right-[max(1.25rem,4.5%)] top-4 translate-x-1/2" />

        <div className="relative grid items-center gap-8 px-6 pb-7 pt-14 sm:px-10 sm:pt-16 lg:grid-cols-[1.08fr_0.92fr] lg:gap-6 lg:px-16 lg:pb-9 lg:pt-20">
          {/* ── Copy ── */}
          <div className="max-w-xl">
            <p {...rise(0)} className="rise eyebrow flex items-center gap-2 text-[var(--dz-green-strong)] dark:text-brand">
              <span className="live-dot" /> Apps · Databases · Tunnels
            </p>

            <h1 className="mt-5 text-[clamp(2.9rem,7.5vw,5.4rem)] font-semibold leading-[0.92] tracking-[-0.045em]">
              <span {...rise(0.05)} className="rise block">Push code.</span>
              <span {...rise(0.14)} className="rise block">It&rsquo;s <span className="accent-serif text-launch pr-2">live.</span></span>
            </h1>

            <p {...rise(0.22)} className="rise mt-6 max-w-md text-[16px] leading-relaxed text-muted-foreground sm:text-[17px]">
              Deploy apps, databases and localhost tunnels from one dashboard — on our cloud or your own server. Free to start, live in about 30 seconds.
            </p>

            <div {...rise(0.3)} className="rise mt-8 flex flex-wrap items-center gap-2.5">
              <Link href={loggedIn ? "/overview" : "/sign-up"} className="pill pill-launch pill-chev">
                {loggedIn ? "Open dashboard" : "Start deploying free"}
              </Link>
              <Link href="/docs" className="pill pill-ink pill-chev">
                <BookOpen className="h-4 w-4" /> Read the docs
              </Link>
            </div>

            <div {...rise(0.38)} className="rise mt-6"><InstallCopy /></div>
          </div>

          {/* ── Branded graphic (our deploy field, framed) ── */}
          <div {...rise(0.2)} className="rise relative">
            <div
              ref={frame}
              className="dark relative isolate aspect-[5/4] overflow-hidden rounded-[18px] border border-white/10 bg-[#0b0c10] shadow-[0_30px_80px_-40px_rgba(0,0,0,0.6)] sm:aspect-[16/11]"
            >
              <DeployField className="absolute inset-0" onDeploy={onDeploy} eventRef={frame} />
              <div className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_70%_60%_at_50%_45%,transparent_40%,rgba(11,12,16,0.5))]" />
              <span className="absolute left-3 top-3 font-mono text-[10.5px] uppercase tracking-[0.12em] text-white/40">the deploy field</span>
              <p className="absolute bottom-3 left-3 flex items-center gap-1.5 rounded-full bg-black/40 px-2.5 py-1 font-mono text-[11px] text-white/55 backdrop-blur-sm" aria-live="polite">
                <MousePointerClick className="h-3.5 w-3.5" />
                {deploys === 0 ? "Click the grid to ship a deploy" : <span className="text-brand">{deploys} shipped · real ones take ~30s</span>}
              </p>
            </div>
          </div>
        </div>

        {/* ── Mono fact strip ── */}
        <div {...rise(0.45)} className="rise relative flex flex-wrap items-center gap-x-6 gap-y-1.5 border-t border-dashed border-foreground/12 px-6 py-3.5 font-mono text-[11px] uppercase tracking-[0.1em] text-muted-foreground sm:px-10 lg:px-16">
          {FACTS.map((f, i) => (
            <span key={f} className="flex items-center gap-6">
              {i > 0 && <span className="hidden text-foreground/20 sm:inline">/</span>}
              {f}
            </span>
          ))}
        </div>
      </div>
    </section>
  );
}
