"use client";

// Workspace / account avatar: a flat tinted tile with initials, in the same
// visual language as the dashboard's icon tiles (soft tint + strong ink).
// The tone is picked deterministically from a stable seed (team id, email),
// so a workspace keeps its colour everywhere. No images, no gradients.

import { initials as toInitials } from "@/lib/use-me";
import { cn } from "@/lib/utils";

// [tint (RGB), ink on light, ink on dark] — muted tones that sit next to the
// brand blue without competing with it. Brand blue comes first and is the
// most common pick.
const TONES: [string, string, string][] = [
  ["43 89 255", "#2347d6", "#8aa4ff"], // brand blue
  ["43 89 255", "#2347d6", "#8aa4ff"],
  ["100 116 139", "#3f4b5c", "#b4bfcd"], // slate
  ["79 70 229", "#4338ca", "#a5b4fc"], // indigo
  ["13 148 136", "#0f6f66", "#7dd3c8"], // teal
  ["217 119 6", "#9a5208", "#f5c07a"], // amber
  ["190 64 98", "#9c2f4f", "#f4a3b9"], // rose
];

function hash(s: string): number {
  let h = 2166136261; // FNV-1a
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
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
  className?: string; // size + radius, e.g. "h-8 w-8 text-[11px]"
}) {
  const [tint, ink, inkDark] = TONES[hash(seed || "deployzy") % TONES.length];
  return (
    <span
      aria-hidden
      style={{ "--av": tint, "--av-ink": ink, "--av-ink-d": inkDark } as React.CSSProperties}
      className={cn(
        "inline-flex shrink-0 select-none items-center justify-center font-semibold leading-none tracking-[0.01em]",
        "bg-[rgb(var(--av)/0.12)] text-[var(--av-ink)] ring-1 ring-inset ring-[rgb(var(--av)/0.18)]",
        "dark:bg-[rgb(var(--av)/0.2)] dark:text-[var(--av-ink-d)] dark:ring-[rgb(var(--av)/0.28)]",
        shape === "circle" ? "rounded-full" : "rounded-[9px]",
        className,
      )}
    >
      {showInitials ? toInitials(label || seed) : null}
    </span>
  );
}
