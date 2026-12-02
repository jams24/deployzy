// Deployzy Wrapped — types, formatting and the share-card renderer.

export interface Wrapped {
  year: number;
  name: string;
  member_since: string;
  timezone: string;
  deploys: number;
  active_days: number;
  longest_streak: number;
  streak_end?: string;
  busiest_day?: string;
  busiest_day_deploys: number;
  days: Record<string, number>;
  months: number[];
  weekdays: number[];
  hours: number[];
  peak_hour: number;
  top_percent?: number;
  top_project?: string;
  top_project_deploys: number;
  projects_shipped: number;
  projects_created: number;
  first_project?: string;
  first_project_at?: string;
  top_framework?: string;
  databases_created: number;
  domains_added: number;
  build_minutes: number;
  builds: number;
  build_failures: number;
  ai_fixes: number;
  visitors: number;
  pageviews: number;
  top_visited?: string;
  top_visited_visitors: number;
  bandwidth_bytes: number;
  tunnel_sessions: number;
  tunnel_requests: number;
  tunnel_bytes: number;
  tunnel_hours: number;
  ai_calls: number;
  ai_tokens: number;
  persona: { id: string; title: string; line: string };
}

// The Deployzy rack mark (three server units), in a 0 0 22.58 24 box.
export const RACK_PATH =
  "M1 1H11A11 11 0 0 1 20.8 7H1Z M1 9H21.58A11 11 0 0 1 21.58 15H1Z M1 17H20.8A11 11 0 0 1 11 23H1Z";

export const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
export const MONTHS_LONG = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
export const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

export function fmtNum(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n >= 10_000_000 ? 0 : 1).replace(/\.0$/, "")}M`;
  if (n >= 10_000) return `${(n / 1000).toFixed(n >= 100_000 ? 0 : 1).replace(/\.0$/, "")}k`;
  return n.toLocaleString("en-US");
}

export function fmtBytes(b: number): string {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = b;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1).replace(/\.0$/, "")} ${u[i]}`;
}

export function fmtMinutes(m: number): string {
  if (m < 60) return `${m} min`;
  const h = Math.floor(m / 60);
  const r = m % 60;
  return r ? `${h}h ${r}m` : `${h}h`;
}

export function fmtDay(iso?: string): string {
  if (!iso) return "";
  const [y, mo, d] = iso.split("-").map(Number);
  if (!y || !mo || !d) return "";
  return `${MONTHS[mo - 1]} ${d}`;
}

export function fmtHour(h: number): string {
  if (h === 0) return "12 AM";
  if (h === 12) return "12 PM";
  return h < 12 ? `${h} AM` : `${h - 12} PM`;
}

export function firstName(name: string): string {
  return (name || "").trim().split(/\s+/)[0] || "You";
}

/** Week columns for the year heatmap: cols[w][dow] = deploys or -1 (outside the year). */
export function heatmapCols(year: number, days: Record<string, number>): number[][] {
  const start = new Date(Date.UTC(year, 0, 1));
  const end = new Date(Date.UTC(year + 1, 0, 1));
  const cols: number[][] = [];
  let col = new Array(7).fill(-1);
  for (let d = new Date(start); d < end; d.setUTCDate(d.getUTCDate() + 1)) {
    const dow = d.getUTCDay();
    if (dow === 0 && d > start) { cols.push(col); col = new Array(7).fill(-1); }
    col[dow] = days[d.toISOString().slice(0, 10)] || 0;
  }
  cols.push(col);
  return cols;
}

/** 0–4 intensity relative to the user's own busiest day. */
export function level(n: number, max: number): number {
  if (n <= 0 || max <= 0) return 0;
  const r = n / max;
  return r > 0.66 ? 4 : r > 0.33 ? 3 : r > 0.12 ? 2 : 1;
}

export function shareText(w: Wrapped): string {
  const bits = [`${fmtNum(w.deploys)} deploys`];
  if (w.longest_streak > 1) bits.push(`a ${w.longest_streak}-day streak`);
  if (w.projects_shipped > 0) bits.push(`${w.projects_shipped} project${w.projects_shipped === 1 ? "" : "s"}`);
  return w.deploys > 0
    ? `My ${w.year} on Deployzy: ${bits.join(", ")}. ${w.persona.title}.`
    : `My ${w.year} on Deployzy: ${w.persona.title}.`;
}

// ---- Share card (1080×1350 PNG), drawn directly on a canvas ----------------

const INK = "#0B0C10";
const BRAND = "#2B59FF";
const BRAND_SOFT = "#6E8EFF";
const LIVE = "#2BD4A0";

function fontFamilies(): { sans: string; mono: string } {
  if (typeof document === "undefined") return { sans: "sans-serif", mono: "monospace" };
  const probe = document.createElement("span");
  probe.className = "font-mono";
  probe.style.position = "absolute";
  probe.style.visibility = "hidden";
  document.body.appendChild(probe);
  const mono = getComputedStyle(probe).fontFamily || "monospace";
  probe.remove();
  return { sans: getComputedStyle(document.body).fontFamily || "sans-serif", mono };
}

function roundRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.arcTo(x + w, y, x + w, y + h, r);
  ctx.arcTo(x + w, y + h, x, y + h, r);
  ctx.arcTo(x, y + h, x, y, r);
  ctx.arcTo(x, y, x + w, y, r);
  ctx.closePath();
}

function fitText(ctx: CanvasRenderingContext2D, text: string, maxW: number): string {
  if (ctx.measureText(text).width <= maxW) return text;
  let t = text;
  while (t.length > 1 && ctx.measureText(t + "…").width > maxW) t = t.slice(0, -1);
  return t + "…";
}

export async function renderShareCard(w: Wrapped): Promise<Blob | null> {
  if (typeof document !== "undefined" && document.fonts?.ready) await document.fonts.ready;
  const { sans, mono } = fontFamilies();
  const W = 1080, H = 1350, P = 84;
  const c = document.createElement("canvas");
  c.width = W; c.height = H;
  const ctx = c.getContext("2d");
  if (!ctx) return null;

  // Background: ink, brand glow, faint grid.
  ctx.fillStyle = INK; ctx.fillRect(0, 0, W, H);
  const g = ctx.createRadialGradient(W * 0.85, 0, 0, W * 0.85, 0, W * 0.9);
  g.addColorStop(0, "rgba(43,89,255,0.38)"); g.addColorStop(1, "rgba(43,89,255,0)");
  ctx.fillStyle = g; ctx.fillRect(0, 0, W, H);
  ctx.strokeStyle = "rgba(255,255,255,0.035)"; ctx.lineWidth = 1;
  for (let x = 0; x <= W; x += 54) { ctx.beginPath(); ctx.moveTo(x + 0.5, 0); ctx.lineTo(x + 0.5, H); ctx.stroke(); }
  for (let y = 0; y <= H; y += 54) { ctx.beginPath(); ctx.moveTo(0, y + 0.5); ctx.lineTo(W, y + 0.5); ctx.stroke(); }

  // Header: rack mark + wordmark + year.
  ctx.save(); ctx.translate(P, P); ctx.scale(2.1, 2.1); ctx.fillStyle = "#fff"; ctx.fill(new Path2D(RACK_PATH)); ctx.restore();
  ctx.fillStyle = "#fff"; ctx.font = `600 38px ${sans}`; ctx.textBaseline = "middle";
  ctx.fillText("deployzy", P + 66, P + 26);
  ctx.font = `500 26px ${mono}`; ctx.fillStyle = "rgba(255,255,255,0.5)"; ctx.textAlign = "right";
  ctx.fillText(`WRAPPED / ${w.year}`, W - P, P + 26); ctx.textAlign = "left";

  // Name + persona.
  let y = P + 170;
  ctx.textBaseline = "alphabetic"; ctx.fillStyle = "#fff"; ctx.font = `600 84px ${sans}`;
  ctx.fillText(fitText(ctx, `${firstName(w.name)}'s ${w.year}`, W - 2 * P), P, y);
  y += 56;
  ctx.font = `600 30px ${sans}`;
  const chip = (label: string, x: number, fill: string, stroke?: string) => {
    const tw = ctx.measureText(label).width + 40;
    roundRect(ctx, x, y, tw, 56, 28);
    if (stroke) { ctx.strokeStyle = stroke; ctx.lineWidth = 2; ctx.stroke(); } else { ctx.fillStyle = fill; ctx.fill(); }
    ctx.fillStyle = "#fff"; ctx.textBaseline = "middle"; ctx.fillText(label, x + 20, y + 29); ctx.textBaseline = "alphabetic";
    return x + tw + 14;
  };
  const cx = chip(w.persona.title, P, BRAND);
  if (w.top_percent) chip(`Top ${w.top_percent}%`, cx, "", "rgba(255,255,255,0.35)");

  // Stats: 2×2 rack units.
  y += 110;
  const stats: [string, string][] = [
    ["DEPLOYS", fmtNum(w.deploys)],
    ["LONGEST STREAK", `${w.longest_streak} day${w.longest_streak === 1 ? "" : "s"}`],
    ["BUILD TIME", fmtMinutes(w.build_minutes)],
    w.top_project ? ["MOST DEPLOYED", w.top_project] : ["PROJECTS", String(w.projects_shipped)],
  ];
  const colW = (W - 2 * P - 24) / 2, rowH = 168;
  stats.forEach(([label, value], i) => {
    const x = P + (i % 2) * (colW + 24), yy = y + Math.floor(i / 2) * (rowH + 24);
    roundRect(ctx, x, yy, colW, rowH, 26);
    ctx.fillStyle = "rgba(255,255,255,0.045)"; ctx.fill();
    ctx.strokeStyle = "rgba(255,255,255,0.09)"; ctx.lineWidth = 2; ctx.stroke();
    ctx.fillStyle = i === 0 ? LIVE : BRAND_SOFT; ctx.beginPath(); ctx.arc(x + 38, yy + 46, 7, 0, Math.PI * 2); ctx.fill();
    ctx.fillStyle = "rgba(255,255,255,0.55)"; ctx.font = `500 22px ${mono}`; ctx.fillText(label, x + 60, yy + 54);
    ctx.fillStyle = "#fff"; ctx.font = `${i === 3 && w.top_project ? `600 44px ${mono}` : `600 62px ${sans}`}`;
    ctx.fillText(fitText(ctx, value, colW - 64), x + 30, yy + 128);
  });

  // Heatmap.
  y += 2 * rowH + 24 + 70;
  const cols = heatmapCols(w.year, w.days);
  const max = Math.max(1, ...Object.values(w.days));
  const cell = (W - 2 * P) / cols.length;
  const shades = ["rgba(255,255,255,0.06)", "rgba(43,89,255,0.35)", "rgba(43,89,255,0.6)", "rgba(80,120,255,0.85)", BRAND_SOFT];
  cols.forEach((col, ci) => col.forEach((n, ri) => {
    if (n < 0) return;
    ctx.fillStyle = shades[level(n, max)];
    roundRect(ctx, P + ci * cell, y + ri * cell, cell - 3, cell - 3, 3); ctx.fill();
  }));
  y += 7 * cell + 40;
  ctx.font = `500 22px ${mono}`; ctx.fillStyle = "rgba(255,255,255,0.45)";
  ctx.fillText(`${w.active_days} ACTIVE DAYS`, P, y);
  ctx.textAlign = "right"; ctx.fillText(w.busiest_day ? `PEAK ${fmtDay(w.busiest_day).toUpperCase()} · ${w.busiest_day_deploys}` : "", W - P, y); ctx.textAlign = "left";

  // Footer.
  ctx.strokeStyle = "rgba(255,255,255,0.12)"; ctx.setLineDash([10, 10]); ctx.beginPath();
  ctx.moveTo(P, H - P - 60); ctx.lineTo(W - P, H - P - 60); ctx.stroke(); ctx.setLineDash([]);
  ctx.font = `500 26px ${mono}`; ctx.fillStyle = "#fff"; ctx.fillText("deployzy.com/wrapped", P, H - P);
  ctx.textAlign = "right"; ctx.fillStyle = "rgba(255,255,255,0.45)";
  const since = new Date(w.member_since);
  ctx.fillText(`SHIPPING SINCE ${MONTHS[since.getMonth()]?.toUpperCase() ?? ""} ${since.getFullYear() || ""}`, W - P, H - P);
  ctx.textAlign = "left";

  return new Promise((res) => c.toBlob((b) => res(b), "image/png"));
}
