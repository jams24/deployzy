"use client";

// Deterministic gradient avatar: a soft mesh of three radial blobs picked from
// a curated palette, seeded by a stable key (team id, email). Pure inline SVG —
// no network, no canvas, ~1 KB — and the same seed always renders the same mark.

import { useId } from "react";
import { initials as toInitials } from "@/lib/use-me";
import { cn } from "@/lib/utils";

// Hand-picked so every combination looks intentional (brand blue leads).
const PALETTES: [string, string, string][] = [
  ["#2B59FF", "#8B5CF6", "#22D3EE"],
  ["#2B59FF", "#06B6D4", "#A7F3D0"],
  ["#6366F1", "#EC4899", "#FDBA74"],
  ["#0EA5E9", "#6366F1", "#C084FC"],
  ["#F43F5E", "#8B5CF6", "#60A5FA"],
  ["#F97316", "#F43F5E", "#FDE047"],
  ["#10B981", "#0EA5E9", "#A5F3FC"],
  ["#7C3AED", "#2B59FF", "#F0ABFC"],
  ["#14B8A6", "#84CC16", "#FEF08A"],
  ["#1E3A8A", "#2B59FF", "#67E8F9"],
  ["#DB2777", "#F59E0B", "#FDE68A"],
  ["#0F766E", "#22D3EE", "#C7D2FE"],
];

function hash(s: string): number {
  let h = 2166136261; // FNV-1a
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

function rng(seed: number) {
  let a = seed; // mulberry32
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export function GradientAvatar({
  seed,
  label,
  showInitials = true,
  shape = "circle",
  className,
}: {
  seed: string;
  label?: string; // text the initials come from (defaults to seed)
  showInitials?: boolean;
  shape?: "circle" | "square";
  className?: string; // size + radius tweaks, e.g. "h-8 w-8 text-[11px]"
}) {
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, "");
  const r = rng(hash(seed || "deployzy"));
  const [base, c1, c2] = PALETTES[Math.floor(r() * PALETTES.length)];
  const blobs = [
    { c: c1, x: 15 + r() * 30, y: 10 + r() * 35, s: 55 + r() * 25 },
    { c: c2, x: 55 + r() * 35, y: 50 + r() * 40, s: 45 + r() * 25 },
    { c: c1, x: 60 + r() * 30, y: r() * 30, s: 30 + r() * 20 },
  ];
  const text = showInitials ? toInitials(label || seed) : "";

  return (
    <span
      aria-hidden
      className={cn(
        "relative inline-flex shrink-0 select-none items-center justify-center overflow-hidden font-semibold text-white",
        shape === "circle" ? "rounded-full" : "rounded-[9px]",
        className,
      )}
    >
      <svg viewBox="0 0 100 100" preserveAspectRatio="none" className="absolute inset-0 h-full w-full">
        <defs>
          {blobs.map((b, i) => (
            <radialGradient key={i} id={`${uid}g${i}`} cx={`${b.x}%`} cy={`${b.y}%`} r={`${b.s}%`}>
              <stop offset="0%" stopColor={b.c} stopOpacity={0.95} />
              <stop offset="100%" stopColor={b.c} stopOpacity={0} />
            </radialGradient>
          ))}
        </defs>
        <rect width="100" height="100" fill={base} />
        {blobs.map((_, i) => (
          <rect key={i} width="100" height="100" fill={`url(#${uid}g${i})`} />
        ))}
      </svg>
      {/* hairline inner ring keeps light avatars defined on white surfaces */}
      <span className={cn("pointer-events-none absolute inset-0 ring-1 ring-inset ring-black/10 dark:ring-white/15", shape === "circle" ? "rounded-full" : "rounded-[inherit]")} />
      {text && <span className="relative leading-none tracking-[0.02em] [text-shadow:0_1px_2px_rgba(0,0,0,.28)]">{text}</span>}
    </span>
  );
}
