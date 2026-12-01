"use client";

// Admin view of every sandbox on the platform: who owns it, their plan, status,
// age and idle time, with Stop / Delete. Rows whose owner's plan no longer
// includes sandboxes are flagged (the reaper stops those automatically).

import { useCallback, useEffect, useMemo, useState } from "react";
import { Box, Loader2, RefreshCw, Square, Trash2, Search, AlertTriangle } from "lucide-react";
import { timeAgo } from "@/components/admin/pager";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";
const authHeaders = () => ({
  Authorization: `Bearer ${typeof window !== "undefined" ? localStorage.getItem("sm_token") : ""}`,
  "Content-Type": "application/json",
});

interface AdminSandbox {
  id: string;
  user_id: string;
  name: string;
  image: string;
  status: string;
  container_id: string | null;
  memory_mb: number;
  cpu_limit: number;
  persist: boolean;
  error: string;
  last_active_at: string;
  expires_at: string | null;
  created_at: string;
  owner_email: string;
  owner_name: string;
  owner_plan: string;
  owner_is_admin: boolean;
  plan_allows: boolean;
}

const STATUS_STYLE: Record<string, string> = {
  running: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
  provisioning: "bg-sky-500/10 text-sky-700 dark:text-sky-400",
  stopped: "bg-foreground/[0.06] text-muted-foreground",
  error: "bg-red-500/10 text-red-700 dark:text-red-400",
  deleting: "bg-amber-500/10 text-amber-700 dark:text-amber-400",
};

type Filter = "all" | "running" | "stopped" | "off-plan";

export function SandboxesAdmin() {
  const [rows, setRows] = useState<AdminSandbox[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await fetch(`${API}/api/v1/admin/sandboxes`, { headers: authHeaders() });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const d = await res.json();
      setRows(d.sandboxes || []);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? `Loading sandboxes failed: ${e.message}` : "Loading sandboxes failed");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { load(); }, [load]);
  // Keep transient states fresh while something is spinning up or going away.
  useEffect(() => {
    if (!rows.some((r) => r.status === "provisioning" || r.status === "deleting")) return;
    const t = setTimeout(load, 3000);
    return () => clearTimeout(t);
  }, [rows, load]);

  const act = async (sb: AdminSandbox, verb: "stop" | "delete") => {
    setBusy(sb.id);
    try {
      const res = verb === "stop"
        ? await fetch(`${API}/api/v1/sandboxes/${sb.id}/stop`, { method: "POST", headers: authHeaders() })
        : await fetch(`${API}/api/v1/sandboxes/${sb.id}`, { method: "DELETE", headers: authHeaders() });
      if (!res.ok) {
        const d = await res.json().catch(() => ({}));
        throw new Error(d.error || `HTTP ${res.status}`);
      }
      setConfirmDelete(null);
      await load();
    } catch (e) {
      setError(e instanceof Error ? `${verb === "stop" ? "Stop" : "Delete"} failed: ${e.message}` : "Action failed");
    } finally {
      setBusy(null);
    }
  };

  const counts = useMemo(() => ({
    all: rows.length,
    running: rows.filter((r) => r.status === "running").length,
    stopped: rows.filter((r) => r.status === "stopped").length,
    "off-plan": rows.filter((r) => !r.plan_allows && r.status === "running").length,
  }), [rows]);

  const shown = rows.filter((r) => {
    if (filter === "running" && r.status !== "running") return false;
    if (filter === "stopped" && r.status !== "stopped") return false;
    if (filter === "off-plan" && (r.plan_allows || r.status !== "running")) return false;
    const s = q.trim().toLowerCase();
    if (s && !`${r.owner_email} ${r.owner_name} ${r.name} ${r.image}`.toLowerCase().includes(s)) return false;
    return true;
  });

  const chip = (id: Filter, label: string) => (
    <button
      key={id}
      type="button"
      onClick={() => setFilter(id)}
      className={`flex h-8 items-center gap-1.5 rounded-lg border px-3 text-[13px] transition-colors ${
        filter === id ? "border-foreground/20 bg-foreground/[0.06] font-medium text-foreground" : "border-border text-muted-foreground hover:text-foreground"
      }`}
    >
      {label}
      <span className="tabular-nums text-muted-foreground">{counts[id]}</span>
    </button>
  );

  return (
    <div className="space-y-4">
      <div className="rounded-2xl border border-border bg-card">
        <div className="flex flex-wrap items-center gap-3 border-b border-border px-5 py-4">
          <div className="flex items-center gap-2.5">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-foreground/[0.05]">
              <Box className="h-4 w-4" />
            </span>
            <div>
              <h2 className="text-[15px] font-semibold">Sandboxes</h2>
              <p className="text-[12.5px] text-muted-foreground">Every sandbox on the platform. Idle ones stop after 45 min; stopped ones are deleted after 48 h.</p>
            </div>
          </div>
          <button
            type="button"
            onClick={load}
            disabled={loading}
            className="ml-auto flex h-8 items-center gap-1.5 rounded-lg border border-border px-3 text-[13px] text-muted-foreground hover:text-foreground disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} /> Refresh
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2 px-5 py-3">
          {chip("all", "All")}
          {chip("running", "Running")}
          {chip("stopped", "Stopped")}
          {chip("off-plan", "Off-plan")}
          <div className="relative ml-auto w-full sm:w-64">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
            <input
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="Owner, name or image"
              className="h-8 w-full rounded-lg border border-border bg-transparent pl-8 pr-3 text-[13px] outline-none focus:border-foreground/30"
            />
          </div>
        </div>

        {error && <p className="mx-5 mb-3 rounded-lg bg-red-500/10 px-3 py-2 text-[13px] text-red-700 dark:text-red-400">{error}</p>}

        {loading && rows.length === 0 ? (
          <div className="flex justify-center py-16 text-muted-foreground"><Loader2 className="h-5 w-5 animate-spin" /></div>
        ) : shown.length === 0 ? (
          <p className="px-5 py-14 text-center text-[13px] text-muted-foreground">
            {rows.length === 0 ? "No sandboxes have been created yet." : "No sandboxes match this filter."}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[820px] text-left text-[13px]">
              <thead>
                <tr className="border-y border-border text-[11.5px] uppercase tracking-wide text-muted-foreground">
                  <th className="px-5 py-2.5 font-medium">Owner</th>
                  <th className="px-3 py-2.5 font-medium">Sandbox</th>
                  <th className="px-3 py-2.5 font-medium">Status</th>
                  <th className="px-3 py-2.5 font-medium">Resources</th>
                  <th className="px-3 py-2.5 font-medium">Created</th>
                  <th className="px-3 py-2.5 font-medium">Last active</th>
                  <th className="px-3 py-2.5 font-medium">Expires</th>
                  <th className="px-5 py-2.5" />
                </tr>
              </thead>
              <tbody>
                {shown.map((r) => (
                  <tr key={r.id} className="border-b border-border/60 last:border-0 align-top">
                    <td className="px-5 py-3">
                      <div className="font-medium text-foreground">{r.owner_email || r.user_id.slice(0, 8)}</div>
                      <div className="mt-0.5 flex items-center gap-1.5 text-[12px] text-muted-foreground">
                        <span className="rounded bg-foreground/[0.06] px-1.5 py-px font-medium capitalize">{r.owner_is_admin ? "admin" : r.owner_plan}</span>
                        {!r.plan_allows && (
                          <span className="flex items-center gap-1 text-amber-600 dark:text-amber-400" title="This owner's plan doesn't include sandboxes">
                            <AlertTriangle className="h-3 w-3" /> not on plan
                          </span>
                        )}
                      </div>
                    </td>
                    <td className="px-3 py-3">
                      <div className="font-medium">{r.name}</div>
                      <div className="mt-0.5 font-mono text-[11.5px] text-muted-foreground">{r.image}{r.container_id ? ` · ${r.container_id.slice(0, 12)}` : ""}</div>
                    </td>
                    <td className="px-3 py-3">
                      <span className={`inline-flex rounded-md px-1.5 py-0.5 text-[12px] font-medium ${STATUS_STYLE[r.status] ?? STATUS_STYLE.stopped}`}>{r.status}</span>
                      {r.error && <div className="mt-1 max-w-[220px] text-[11.5px] text-muted-foreground">{r.error}</div>}
                    </td>
                    <td className="px-3 py-3 tabular-nums text-muted-foreground">
                      {r.memory_mb} MB · {r.cpu_limit} vCPU{r.persist ? " · persistent" : ""}
                    </td>
                    <td className="px-3 py-3 text-muted-foreground">{timeAgo(r.created_at)}</td>
                    <td className="px-3 py-3 text-muted-foreground">{timeAgo(r.last_active_at)}</td>
                    <td className="px-3 py-3 text-muted-foreground">{r.expires_at ? new Date(r.expires_at).toLocaleString() : "—"}</td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1.5">
                        {(r.status === "running" || r.status === "provisioning") && (
                          <button
                            type="button"
                            disabled={busy === r.id}
                            onClick={() => act(r, "stop")}
                            className="flex h-7 items-center gap-1 rounded-md border border-border px-2 text-[12px] hover:bg-foreground/[0.04] disabled:opacity-50"
                          >
                            {busy === r.id ? <Loader2 className="h-3 w-3 animate-spin" /> : <Square className="h-3 w-3" />} Stop
                          </button>
                        )}
                        {r.status !== "deleting" && (confirmDelete === r.id ? (
                          <>
                            <button
                              type="button"
                              disabled={busy === r.id}
                              onClick={() => act(r, "delete")}
                              className="flex h-7 items-center gap-1 rounded-md bg-red-600 px-2 text-[12px] font-medium text-white hover:bg-red-700 disabled:opacity-50"
                            >
                              Delete for good
                            </button>
                            <button type="button" onClick={() => setConfirmDelete(null)} className="h-7 rounded-md px-2 text-[12px] text-muted-foreground hover:text-foreground">
                              Cancel
                            </button>
                          </>
                        ) : (
                          <button
                            type="button"
                            onClick={() => setConfirmDelete(r.id)}
                            className="flex h-7 items-center gap-1 rounded-md border border-border px-2 text-[12px] text-red-600 hover:bg-red-500/10 dark:text-red-400"
                          >
                            <Trash2 className="h-3 w-3" /> Delete
                          </button>
                        ))}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
