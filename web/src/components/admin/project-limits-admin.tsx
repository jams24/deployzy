"use client";

// Admin → Plans: switch for enforcing each plan's project cap on EXISTING
// projects. While on, running projects beyond a user's cap are stopped (their
// most recently deployed ones keep running) and redeploying an extra one is
// blocked until they upgrade or stop another. Shows exactly who is affected.

import { useCallback, useEffect, useState } from "react";
import { Loader2, ShieldAlert, ChevronDown } from "lucide-react";
import { timeAgo } from "@/components/admin/pager";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";
const authHeaders = () => ({
  Authorization: `Bearer ${typeof window !== "undefined" ? localStorage.getItem("sm_token") : ""}`,
  "Content-Type": "application/json",
});

interface OverCap {
  id: string;
  name: string;
  subdomain: string;
  status: string;
  user_id: string;
  owner_email: string;
  owner_plan: string;
  cap: number;
  last_deploy_at: string | null;
}

export function ProjectLimitsAdmin() {
  const [enabled, setEnabled] = useState<boolean | null>(null);
  const [over, setOver] = useState<OverCap[]>([]);
  const [users, setUsers] = useState(0);
  const [saving, setSaving] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [open, setOpen] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const res = await fetch(`${API}/api/v1/admin/project-limits`, { headers: authHeaders() });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const d = await res.json();
      setEnabled(!!d.enabled);
      setOver(d.over_cap || []);
      setUsers(d.users || 0);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "failed to load");
    }
  }, []);

  useEffect(() => { load(); }, [load]);

  const save = async (next: boolean) => {
    setSaving(true);
    try {
      const res = await fetch(`${API}/api/v1/admin/project-limits`, {
        method: "PUT", headers: authHeaders(), body: JSON.stringify({ enabled: next }),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      setEnabled(next);
      setConfirming(false);
      // The initial sweep runs in the background; give it a moment, then refresh.
      setTimeout(load, next ? 4000 : 0);
    } catch (e) {
      setError(e instanceof Error ? `Save failed: ${e.message}` : "Save failed");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="rounded-2xl border border-border bg-card p-5">
      <div className="flex flex-wrap items-start gap-4">
        <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-amber-500/10 text-amber-600 dark:text-amber-400">
          <ShieldAlert className="h-4 w-4" />
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="text-[15px] font-semibold">Enforce project limits on existing projects</h3>
          <p className="mt-0.5 text-[13px] text-muted-foreground">
            When on, users running more projects than their plan allows have the extras stopped (their most recently
            deployed ones keep running), and can&rsquo;t redeploy an extra until they upgrade or stop another. Owners get an
            in-app notice. Stopped projects keep their settings and come back with a redeploy.
          </p>
        </div>
        {enabled === null ? (
          <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
        ) : confirming ? (
          <div className="flex items-center gap-2">
            <button type="button" disabled={saving} onClick={() => save(true)}
              className="flex h-8 items-center gap-1.5 rounded-lg bg-red-600 px-3 text-[13px] font-medium text-white hover:bg-red-700 disabled:opacity-50">
              {saving && <Loader2 className="h-3.5 w-3.5 animate-spin" />} Stop {over.length} project{over.length === 1 ? "" : "s"} now
            </button>
            <button type="button" onClick={() => setConfirming(false)} className="h-8 rounded-lg px-2 text-[13px] text-muted-foreground hover:text-foreground">Cancel</button>
          </div>
        ) : (
          <button
            type="button"
            role="switch"
            aria-checked={enabled}
            disabled={saving}
            onClick={() => (enabled ? save(false) : over.length > 0 ? setConfirming(true) : save(true))}
            className={`relative h-6 w-11 shrink-0 rounded-full transition-colors disabled:opacity-50 ${enabled ? "bg-emerald-500" : "bg-foreground/15"}`}
          >
            <span className={`absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-transform ${enabled ? "translate-x-[22px]" : "translate-x-0.5"}`} />
          </button>
        )}
      </div>

      {error && <p className="mt-3 rounded-lg bg-red-500/10 px-3 py-2 text-[13px] text-red-700 dark:text-red-400">{error}</p>}

      {enabled !== null && (
        <div className="mt-4 rounded-xl border border-border">
          <button type="button" onClick={() => setOpen((o) => !o)} className="flex w-full items-center gap-2 px-4 py-2.5 text-left text-[13px]">
            <span className="font-medium">
              {over.length === 0
                ? "No running projects are over their plan's cap."
                : `${over.length} running project${over.length === 1 ? "" : "s"} over cap, across ${users} user${users === 1 ? "" : "s"}${enabled ? " — being stopped" : " — would be stopped"}`}
            </span>
            {over.length > 0 && <ChevronDown className={`ml-auto h-4 w-4 text-muted-foreground transition-transform ${open ? "rotate-180" : ""}`} />}
          </button>
          {open && over.length > 0 && (
            <div className="max-h-80 overflow-y-auto border-t border-border">
              <table className="w-full text-left text-[12.5px]">
                <thead>
                  <tr className="text-[11px] uppercase tracking-wide text-muted-foreground">
                    <th className="px-4 py-2 font-medium">Owner</th>
                    <th className="px-3 py-2 font-medium">Project</th>
                    <th className="px-3 py-2 font-medium">Plan cap</th>
                    <th className="px-4 py-2 font-medium">Last deploy</th>
                  </tr>
                </thead>
                <tbody>
                  {over.map((p) => (
                    <tr key={p.id} className="border-t border-border/60">
                      <td className="px-4 py-2">{p.owner_email}</td>
                      <td className="px-3 py-2"><span className="font-medium">{p.name}</span>{p.subdomain && <span className="ml-1.5 text-muted-foreground">{p.subdomain}</span>}</td>
                      <td className="px-3 py-2 capitalize text-muted-foreground">{p.owner_plan} · {p.cap}</td>
                      <td className="px-4 py-2 text-muted-foreground">{timeAgo(p.last_deploy_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
