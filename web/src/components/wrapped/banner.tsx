"use client";

import { useSyncExternalStore, useState } from "react";
import Link from "next/link";
import { ArrowRightIcon, XIcon } from "@phosphor-icons/react";
import { RACK_PATH } from "@/lib/wrapped";

// Overview entry point for Wrapped: shown December–January, dismissible.

const KEY = "dz_wrapped_2026_dismissed";
const subscribe = () => () => {};

function visibleNow(): boolean {
  const d = new Date();
  const inSeason = (d.getFullYear() === 2026 && d.getMonth() === 11) || (d.getFullYear() === 2027 && d.getMonth() === 0);
  if (!inSeason) return false;
  try { return localStorage.getItem(KEY) !== "1"; } catch { return true; }
}

export function WrappedBanner() {
  const initial = useSyncExternalStore(subscribe, visibleNow, () => false);
  const [hidden, setHidden] = useState(false);
  if (!initial || hidden) return null;

  const dismiss = () => {
    try { localStorage.setItem(KEY, "1"); } catch { /* ignore */ }
    setHidden(true);
  };
  const units = RACK_PATH.split(" M").map((d, i) => (i ? "M" + d : d));

  return (
    <section className="rise relative overflow-hidden rounded-[16px] border border-white/[0.08] bg-[#0A0B0F] text-white">
      <div aria-hidden className="wr-grid pointer-events-none absolute inset-0" />
      <div aria-hidden className="pointer-events-none absolute -right-16 -top-20 h-56 w-56 rounded-full bg-[#2B59FF]/30 blur-3xl" />
      <div className="relative flex flex-col gap-4 p-4 sm:flex-row sm:items-center sm:gap-5 sm:p-5">
        <svg viewBox="0 0 22.58 24" className="h-10 w-10 shrink-0 text-[#6E8EFF]" aria-hidden>
          {units.map((d, i) => <path key={i} d={d} fill="currentColor" className="wr-unit" style={{ animationDelay: `${200 + i * 140}ms` }} />)}
        </svg>
        <div className="min-w-0 flex-1">
          <p className="font-mono text-[10.5px] uppercase tracking-[0.16em] text-white/45">deployzy wrapped</p>
          <p className="mt-1 text-[17px] font-semibold tracking-[-0.02em]">
            Your 2026, <span className="text-[#6E8EFF]">deployed.</span>
          </p>
          <p className="mt-0.5 text-[12.5px] text-white/55">Every deploy, streak and late-night fix from your year, replayed.</p>
        </div>
        <div className="flex items-center gap-2">
          <Link href="/wrapped" className="inline-flex h-9 items-center gap-1.5 rounded-full bg-[#2B59FF] px-4 text-[13px] font-semibold text-white transition-[filter] hover:brightness-110">
            Open Wrapped <ArrowRightIcon weight="bold" className="h-3.5 w-3.5" />
          </Link>
          <button type="button" onClick={dismiss} aria-label="Dismiss"
            className="flex h-9 w-9 items-center justify-center rounded-full text-white/50 transition-colors hover:bg-white/10 hover:text-white">
            <XIcon className="h-4 w-4" />
          </button>
        </div>
      </div>
    </section>
  );
}
