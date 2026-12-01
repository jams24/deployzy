"use client";

// "The Deployzy System" — a generative brand panel (Greptile-inspired, our
// palette). A woven lattice of flowing lines in brand blue→cyan, bulging like a
// cylinder down the centre, with a few floating wireframe-globe tiles over it.
// Canvas animates with rAF; under prefers-reduced-motion it paints one frame.

import { useEffect, useRef, type CSSProperties } from "react";
import { useMediaQuery } from "@/lib/use-media-query";

const GREEN = "110, 142, 255"; // brand blue #6E8EFF (name kept: lattice primary)
const CYAN = "34, 211, 238";  // #22d3ee

// Floating tiles laid down the central column (positions are % of the panel).
const TILES: { top: string; left: string; size: number; kind: "globe" | "grid" | "solid"; c: string; delay: number; dur: number }[] = [
  { top: "11%", left: "52%", size: 58, kind: "globe", c: GREEN, delay: 0,   dur: 7 },
  { top: "29%", left: "40%", size: 46, kind: "grid",  c: CYAN,  delay: 1.1, dur: 8 },
  { top: "47%", left: "58%", size: 15, kind: "solid", c: GREEN, delay: 0.5, dur: 6 },
  { top: "62%", left: "43%", size: 62, kind: "globe", c: CYAN,  delay: 1.9, dur: 9 },
  { top: "80%", left: "55%", size: 13, kind: "solid", c: CYAN,  delay: 0.3, dur: 6.5 },
];

function TileArt({ kind, c }: { kind: "globe" | "grid" | "solid"; c: string }) {
  if (kind === "solid") return <span className="block h-full w-full rounded-[4px]" style={{ background: `rgba(${c},0.9)`, boxShadow: `0 0 18px rgba(${c},0.5)` }} />;
  return (
    <svg viewBox="0 0 100 100" className="h-full w-full" fill="none" stroke={`rgba(${c},0.7)`} strokeWidth={1.4}>
      {kind === "globe" ? (
        <>
          <circle cx="50" cy="50" r="36" />
          <ellipse cx="50" cy="50" rx="36" ry="13" />
          <ellipse cx="50" cy="50" rx="13" ry="36" />
          <line x1="14" y1="50" x2="86" y2="50" />
          <line x1="50" y1="14" x2="50" y2="86" />
        </>
      ) : (
        <>
          <rect x="14" y="14" width="72" height="72" rx="3" />
          <line x1="38" y1="14" x2="38" y2="86" /><line x1="62" y1="14" x2="62" y2="86" />
          <line x1="14" y1="38" x2="86" y2="38" /><line x1="14" y1="62" x2="86" y2="62" />
        </>
      )}
    </svg>
  );
}

export function DeployzySystem({ className = "" }: { className?: string }) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const reduced = useMediaQuery("(prefers-reduced-motion: reduce)");

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    let raf = 0, W = 0, H = 0;

    const resize = () => {
      const r = canvas.getBoundingClientRect();
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      W = Math.max(1, r.width); H = Math.max(1, r.height);
      canvas.width = Math.floor(W * dpr); canvas.height = Math.floor(H * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    };
    resize();
    const ro = new ResizeObserver(resize);
    ro.observe(canvas);

    const N = 26;
    const draw = (time: number) => {
      const t = time / 1000;
      ctx.clearRect(0, 0, W, H);
      ctx.globalCompositeOperation = "lighter";
      ctx.lineWidth = 1;
      const cx = W * 0.5;
      const amp = Math.min(W * 0.33, 210);
      const steps = 46;
      for (let i = 0; i < N; i++) {
        const u = i / (N - 1);
        const phase = u * Math.PI * 2;
        const col = u < 0.5 ? GREEN : CYAN;
        ctx.beginPath();
        for (let s = 0; s <= steps; s++) {
          const y = (s / steps) * H;
          const env = 0.42 + 0.58 * Math.sin((y / H) * Math.PI); // cylinder bulge
          const x = cx
            + amp * env * Math.sin(y * 0.011 + phase + t * 0.55)
            + amp * 0.32 * env * Math.sin(y * 0.025 - t * 0.4 + phase * 0.5);
          s === 0 ? ctx.moveTo(x, y) : ctx.lineTo(x, y);
        }
        const a = 0.08 + 0.09 * (0.5 + 0.5 * Math.sin(t * 0.8 + phase));
        ctx.strokeStyle = `rgba(${col}, ${a})`;
        ctx.stroke();
      }
      ctx.globalCompositeOperation = "source-over";
    };

    const frame = (time: number) => { draw(time); raf = requestAnimationFrame(frame); };
    if (reduced) draw(0); else raf = requestAnimationFrame(frame);
    return () => { cancelAnimationFrame(raf); ro.disconnect(); };
  }, [reduced]);

  return (
    <div className={`pointer-events-none overflow-hidden ${className}`}>
      <style>{`@keyframes dz-sys-float{0%,100%{transform:translateY(-7px)}50%{transform:translateY(7px)}}`}</style>
      <canvas ref={canvasRef} className="h-full w-full" />
      {TILES.map((tl, i) => (
        <span
          key={i}
          className="absolute grid place-items-center rounded-[8px] border border-white/10 bg-white/[0.03] backdrop-blur-[2px]"
          style={{
            top: tl.top, left: tl.left, width: tl.size, height: tl.size,
            animation: reduced ? undefined : `dz-sys-float ${tl.dur}s ease-in-out ${tl.delay}s infinite`,
            ...(tl.kind === "solid" ? { border: "none", background: "transparent", backdropFilter: "none" } : {}),
          } as CSSProperties}
        >
          <span className="block h-[62%] w-[62%]" style={tl.kind === "solid" ? { height: "100%", width: "100%" } : undefined}>
            <TileArt kind={tl.kind} c={tl.c} />
          </span>
        </span>
      ))}
    </div>
  );
}
