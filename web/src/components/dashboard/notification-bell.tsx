"use client";

// Notification bell + dropdown feed (Brimble-style). Shows an unread badge, and
// on click a panel with "Mark all as read", a search box, and the user's recent
// notifications. Clicking an item marks it read and navigates to its link.

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  BellSimpleIcon,
  CheckCircleIcon,
  WarningIcon,
  WarningCircleIcon,
  InfoIcon,
  MagnifyingGlassIcon,
  GearSixIcon,
} from "@phosphor-icons/react";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";
const authHeaders = () => ({
  Authorization: `Bearer ${typeof window !== "undefined" ? localStorage.getItem("sm_token") : ""}`,
  "Content-Type": "application/json",
});

interface Notif {
  id: number;
  type: string;
  title: string;
  body: string;
  link: string;
  read: boolean;
  created_at: string;
}

function timeAgo(iso: string): string {
  const d = (Date.now() - new Date(iso).getTime()) / 1000;
  if (d < 60) return "just now";
  if (d < 3600) return `${Math.floor(d / 60)}m ago`;
  if (d < 86400) return `${Math.floor(d / 3600)}h ago`;
  if (d < 86400 * 30) return `${Math.floor(d / 86400)}d ago`;
  return new Date(iso).toLocaleDateString();
}

function TypeIcon({ t }: { t: string }) {
  const c = "h-4 w-4 shrink-0";
  if (t === "error") return <WarningIcon className={`${c} text-rose-500`} weight="fill" />;
  if (t === "success") return <CheckCircleIcon className={`${c} text-emerald-500`} weight="fill" />;
  if (t === "warning") return <WarningCircleIcon className={`${c} text-amber-500`} weight="fill" />;
  return <InfoIcon className={`${c} text-brand`} weight="fill" />;
}

const iconBtn =
  "relative flex h-9 w-9 items-center justify-center rounded-xl text-muted-foreground transition-colors hover:bg-foreground/[0.05] hover:text-foreground";

export function NotificationBell() {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [items, setItems] = useState<Notif[]>([]);
  const [unread, setUnread] = useState(0);
  const [q, setQ] = useState("");
  const [loading, setLoading] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);

  const load = useCallback(async () => {
    try {
      const r = await fetch(`${API}/api/v1/notifications`, { headers: authHeaders() });
      if (!r.ok) return;
      const d = await r.json();
      setItems(Array.isArray(d.items) ? d.items : []);
      setUnread(d.unread || 0);
    } catch {}
  }, []);

  // Badge on mount + a light poll so it stays current without a socket.
  useEffect(() => {
    load();
    const t = setInterval(load, 60000);
    return () => clearInterval(t);
  }, [load]);

  // Refresh the list whenever the panel opens.
  useEffect(() => {
    if (!open) return;
    setLoading(true);
    load().finally(() => setLoading(false));
  }, [open, load]);

  // Close on outside click / Escape.
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const markAll = async () => {
    setItems((xs) => xs.map((n) => ({ ...n, read: true })));
    setUnread(0);
    try {
      await fetch(`${API}/api/v1/notifications/read-all`, { method: "POST", headers: authHeaders() });
    } catch {}
  };

  const openItem = async (n: Notif) => {
    if (!n.read) {
      setItems((xs) => xs.map((x) => (x.id === n.id ? { ...x, read: true } : x)));
      setUnread((u) => Math.max(0, u - 1));
      try {
        await fetch(`${API}/api/v1/notifications/${n.id}/read`, { method: "POST", headers: authHeaders() });
      } catch {}
    }
    setOpen(false);
    if (n.link) router.push(n.link);
  };

  const filtered = q.trim()
    ? items.filter((n) => `${n.title} ${n.body}`.toLowerCase().includes(q.toLowerCase()))
    : items;

  return (
    <div ref={wrapRef} className="relative">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-label="Notifications"
        title="Notifications"
        className={iconBtn}
      >
        <BellSimpleIcon className="h-[18px] w-[18px]" />
        {unread > 0 && (
          <span className="absolute -right-0.5 -top-0.5 flex h-4 min-w-[16px] items-center justify-center rounded-full bg-rose-500 px-1 text-[10px] font-bold text-white">
            {unread > 9 ? "9+" : unread}
          </span>
        )}
      </button>

      {open && (
        <div className="absolute right-0 top-full z-50 mt-2 w-[min(92vw,380px)] overflow-hidden rounded-2xl border border-[var(--dz-hairline)] bg-background shadow-xl shadow-black/10">
          <div className="flex items-center justify-between border-b border-[var(--dz-hairline)] px-4 py-3">
            <span className="text-sm font-semibold">Notifications</span>
            <button
              type="button"
              onClick={markAll}
              disabled={unread === 0}
              className="text-[12.5px] font-medium text-brand hover:underline disabled:cursor-default disabled:text-muted-foreground disabled:no-underline"
            >
              Mark all as read
            </button>
          </div>

          <div className="border-b border-[var(--dz-hairline)] px-3 py-2">
            <div className="flex items-center gap-2 rounded-lg bg-foreground/[0.04] px-2.5 py-1.5">
              <MagnifyingGlassIcon className="h-3.5 w-3.5 text-muted-foreground" />
              <input
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder="Search notifications…"
                className="w-full bg-transparent text-[13px] outline-none placeholder:text-muted-foreground"
              />
            </div>
          </div>

          <div className="max-h-[min(70vh,420px)] overflow-y-auto">
            {loading && items.length === 0 ? (
              <div className="px-4 py-10 text-center text-[13px] text-muted-foreground">Loading…</div>
            ) : filtered.length === 0 ? (
              <div className="px-4 py-10 text-center text-[13px] text-muted-foreground">
                {q ? "No matches." : "You're all caught up."}
              </div>
            ) : (
              filtered.map((n) => (
                <button
                  key={n.id}
                  type="button"
                  onClick={() => openItem(n)}
                  className={`flex w-full items-start gap-3 border-b border-[var(--dz-hairline)] px-4 py-3 text-left transition-colors last:border-0 hover:bg-foreground/[0.03] ${
                    n.read ? "" : "bg-brand/[0.04]"
                  }`}
                >
                  <span className="mt-0.5">
                    <TypeIcon t={n.type} />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span
                      className={`block truncate text-[13.5px] ${
                        n.read ? "font-medium text-foreground/80" : "font-semibold text-foreground"
                      }`}
                    >
                      {n.title}
                    </span>
                    {n.body && (
                      <span className="mt-0.5 block truncate text-[12px] text-muted-foreground">{n.body}</span>
                    )}
                    <span className="mt-0.5 block text-[11px] text-muted-foreground">{timeAgo(n.created_at)}</span>
                  </span>
                  {!n.read && <span className="mt-1.5 h-2 w-2 shrink-0 rounded-full bg-brand" />}
                </button>
              ))
            )}
          </div>

          <Link
            href="/notifications"
            onClick={() => setOpen(false)}
            className="flex items-center justify-center gap-1.5 border-t border-[var(--dz-hairline)] px-4 py-2.5 text-[12.5px] font-medium text-muted-foreground transition-colors hover:text-foreground"
          >
            <GearSixIcon className="h-3.5 w-3.5" /> Notification settings
          </Link>
        </div>
      )}
    </div>
  );
}
