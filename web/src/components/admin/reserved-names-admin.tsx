"use client";

// Admin → Reserved names. Built-in reserved subdomains (app, login, admin…),
// admin blocklist rules that stop impersonation (exact / contains / starts
// with, compared look-alike-insensitively), refused-claim stats, and existing
// projects/tunnels that already break a rule.

import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, ArrowUpRight, Check, Loader2, Plus, RotateCcw, Search, ShieldAlert, ShieldCheck, Trash2, X } from "lucide-react";
import { useApi } from "@/lib/swr";
import { API, headers } from "@/components/project/project-shared";
import { cn } from "@/lib/utils";

type Match = "exact" | "contains" | "prefix" | "glob";
interface Rule { pattern: string; match: Match; reason: string; created_by: string; created_at: string }
interface Attempt { rule: string; attempt: string; user_email: string; created_at: string }
interface Conflict { subdomain: string; kind: "project" | "tunnel"; rule: string; user_email: string; status: string }
interface Holder extends Conflict { project_id?: string; project_name?: string; is_admin: boolean }
interface Data {
  system: string[];
  custom: Rule[];
  stats: { total: number; last_24h: number; last_7d: number; by_rule: Record<string, number>; top_rules: { rule: string; count: number }[]; recent: Attempt[] };
  conflicts: Conflict[];
}

const MATCH_LABEL: Record<Match, string> = { exact: "Exact", contains: "Contains", prefix: "Starts with", glob: "Wildcard" };
const PICKABLE: Match[] = ["exact", "contains", "prefix"];
const MATCH_HINT: Record<Match, string> = {
  glob: "Wildcard: * matches anything. paypa* = starts with, *paypal* = anywhere, *-login = ends with. Hyphens and digit look-alikes are ignored.",
  exact: "Blocks only this exact name.",
  contains: "Blocks any name containing it — also with hyphens or digit look-alikes (paypal → pay-pa1-login).",
  prefix: "Blocks names that start with it (binance → binance-support).",
};

function ago(iso: string) {
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

function Stat({ label, value, sub, tone }: { label: string; value: number | string; sub?: string; tone?: "warn" }) {
  return (
    <div className="surface rounded-[14px] p-4">
      <p className="eyebrow">{label}</p>
      <p className={cn("figure mt-2 text-[22px] font-semibold leading-none tabular-nums", tone === "warn" && "text-amber-600 dark:text-amber-400")}>{value}</p>
      {sub && <p className="mt-1.5 text-[12px] text-muted-foreground">{sub}</p>}
    </div>
  );
}

const inputCls = "h-9 w-full rounded-lg border border-[var(--dz-hairline)] bg-background px-3 text-[13.5px] outline-none transition-colors placeholder:text-muted-foreground/70 focus:border-foreground/30";

export function ReservedNamesAdmin() {
  const { data, isLoading, mutate } = useApi<Data>("/api/v1/admin/reserved-names");
  const [pattern, setPattern] = useState("");
  const [match, setMatch] = useState<Match>("contains");
  const [reason, setReason] = useState("");
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");
  const [confirmDel, setConfirmDel] = useState<string | null>(null);
  const [showAll, setShowAll] = useState(false);
  const isGlob = pattern.includes("*");
  const [sysFilter, setSysFilter] = useState("");

  // Live "would this name be blocked?" checker.
  const [test, setTest] = useState("");
  const [verdict, setVerdict] = useState<{ name: string; blocked: boolean; rule: string } | null>(null);
  useEffect(() => {
    const q = test.trim();
    if (!q) return;
    const t = setTimeout(() => {
      fetch(`${API}/api/v1/admin/reserved-names?test=${encodeURIComponent(q)}`, { headers: headers() })
        .then((r) => (r.ok ? r.json() : null)).then((v) => v && setVerdict(v)).catch(() => {});
    }, 250);
    return () => clearTimeout(t);
  }, [test, data]);

  const byRule = useMemo(() => data?.stats.by_rule ?? {}, [data]);
  const system = useMemo(() => {
    const q = sysFilter.trim().toLowerCase();
    const list = (data?.system ?? []).filter((n) => !q || n.includes(q));
    // Most-attempted first, so the names people actually try to grab surface.
    return list.sort((a, b) => (byRule[b] ?? 0) - (byRule[a] ?? 0) || a.localeCompare(b));
  }, [data, sysFilter, byRule]);

  async function addRule(e: React.FormEvent) {
    e.preventDefault();
    setErr("");
    setSaving(true);
    try {
      const r = await fetch(`${API}/api/v1/admin/reserved-names`, {
        method: "POST", headers: { ...headers(), "Content-Type": "application/json" },
        body: JSON.stringify({ pattern: pattern.trim().toLowerCase(), match: isGlob ? "glob" : match, reason }),
      });
      if (!r.ok) {
        setErr((await r.json().catch(() => ({})))?.error || "Couldn’t save the rule");
        return;
      }
      setPattern(""); setReason("");
      mutate();
    } finally {
      setSaving(false);
    }
  }

  async function del(p: string) {
    setConfirmDel(null);
    await fetch(`${API}/api/v1/admin/reserved-names/${encodeURIComponent(p)}`, { method: "DELETE", headers: headers() }).catch(() => {});
    mutate();
  }

  if (isLoading && !data) {
    return <div className="flex h-40 items-center justify-center text-muted-foreground"><Loader2 className="h-5 w-5 animate-spin" /></div>;
  }
  const custom = data?.custom ?? [];
  const conflicts = data?.conflicts ?? [];
  const stats = data?.stats;
  const shown = showAll || sysFilter ? system : system.slice(0, 36);
  const showVerdict = verdict && test.trim() && verdict.name === test.trim().toLowerCase();

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat label="Built-in names" value={data?.system.length ?? 0} sub="app, login, admin, billing…" />
        <Stat label="Your rules" value={custom.length} sub={`${custom.filter((c) => c.match !== "exact").length} pattern rules`} />
        <Stat label="Blocked · 7 days" value={stats?.last_7d ?? 0} sub={`${stats?.last_24h ?? 0} today · ${stats?.total ?? 0} all time`} />
        <Stat label="Existing conflicts" value={conflicts.length} sub={conflicts.length ? "names that break a rule" : "nothing to review"} tone={conflicts.length ? "warn" : undefined} />
      </div>

      <div className="grid gap-5 lg:grid-cols-[1.15fr_1fr]">
        {/* Add rule */}
        <form onSubmit={addRule} className="surface rounded-[14px] p-4">
          <div className="flex items-center gap-2">
            <ShieldAlert className="h-4 w-4 text-[var(--dz-green-strong)] dark:text-brand" />
            <h3 className="text-[14px] font-semibold">Block a name</h3>
          </div>
          <p className="mt-1 text-[12.5px] text-muted-foreground">Stop users claiming subdomains that impersonate a brand or a Deployzy page. Admins can still use blocked names.</p>
          <div className="mt-3.5 flex flex-col gap-2.5 sm:flex-row">
            <input value={pattern} onChange={(e) => setPattern(e.target.value.toLowerCase().replace(/[^a-z0-9*-]/g, ""))}
              placeholder="paypal, paypa*, *-login" maxLength={63} className={cn(inputCls, "font-mono sm:flex-1")} required />
            <div className={cn("inline-flex h-9 shrink-0 rounded-lg border border-[var(--dz-hairline)] p-0.5", isGlob && "opacity-40")}>
              {PICKABLE.map((m) => (
                <button key={m} type="button" disabled={isGlob} onClick={() => setMatch(m)}
                  className={cn("rounded-md px-2.5 text-[12.5px] transition-colors", !isGlob && match === m ? "bg-foreground text-background" : "text-muted-foreground hover:text-foreground")}>
                  {MATCH_LABEL[m]}
                </button>
              ))}
            </div>
          </div>
          <p className="mt-2 text-[12px] text-muted-foreground">{MATCH_HINT[isGlob ? "glob" : match]}</p>
          <div className="mt-2.5 flex gap-2.5">
            <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Reason (optional) — e.g. phishing brand" maxLength={200} className={inputCls} />
            <button type="submit" disabled={saving || !pattern} className="pill pill-xs pill-ink shrink-0 disabled:opacity-50">
              {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Plus className="h-3.5 w-3.5" />} Add rule
            </button>
          </div>
          {err && <p className="mt-2 text-[12.5px] text-red-600 dark:text-red-400">{err}</p>}
        </form>

        {/* Tester */}
        <div className="surface rounded-[14px] p-4">
          <div className="flex items-center gap-2">
            <Search className="h-4 w-4 text-muted-foreground" />
            <h3 className="text-[14px] font-semibold">Test a name</h3>
          </div>
          <p className="mt-1 text-[12.5px] text-muted-foreground">Check whether a user could claim a name, before or after adding a rule.</p>
          <input value={test} onChange={(e) => setTest(e.target.value)} placeholder="secure-paypa1-login" className={cn(inputCls, "mt-3.5 font-mono")} />
          {showVerdict && (
            <div className={cn("mt-2.5 flex items-center gap-2 rounded-lg px-3 py-2 text-[13px]",
              verdict.blocked ? "bg-red-500/[0.08] text-red-700 dark:text-red-300" : "bg-emerald-500/[0.08] text-emerald-700 dark:text-emerald-300")}>
              {verdict.blocked ? <X className="h-4 w-4 shrink-0" /> : <Check className="h-4 w-4 shrink-0" />}
              <span className="min-w-0">
                <span className="font-mono">{verdict.name}</span>{" "}
                {verdict.blocked ? <>is blocked by <span className="font-mono font-medium">{verdict.rule}</span></> : "is allowed"}
              </span>
            </div>
          )}
        </div>
      </div>

      {/* Custom rules */}
      <section className="surface overflow-hidden rounded-[14px]">
        <header className="flex items-center justify-between border-b border-[var(--dz-hairline)] px-4 py-3">
          <h3 className="text-[14px] font-semibold">Blocklist rules</h3>
          <span className="text-[12px] text-muted-foreground">{custom.length} rules</span>
        </header>
        {custom.length === 0 ? (
          <p className="px-4 py-6 text-center text-[13px] text-muted-foreground">No rules yet — add brands people might impersonate.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-[13px]">
              <thead className="text-left text-[11.5px] text-muted-foreground">
                <tr className="border-b border-[var(--dz-hairline)]">
                  <th className="px-4 py-2 font-medium">Name</th><th className="px-4 py-2 font-medium">Match</th>
                  <th className="px-4 py-2 font-medium">Reason</th><th className="px-4 py-2 text-right font-medium">Blocked</th>
                  <th className="px-4 py-2 font-medium">Added</th><th className="w-24" />
                </tr>
              </thead>
              <tbody>
                {custom.map((c) => (
                  <tr key={c.pattern} className="border-b border-[var(--dz-hairline)] last:border-0">
                    <td className="px-4 py-2.5 font-mono font-medium">{c.pattern}</td>
                    <td className="px-4 py-2.5"><span className="rounded-md bg-foreground/[0.05] px-1.5 py-0.5 text-[11.5px] text-foreground/75 dark:bg-white/[0.07]">{MATCH_LABEL[c.match]}</span></td>
                    <td className="max-w-[260px] truncate px-4 py-2.5 text-muted-foreground">{c.reason || "—"}</td>
                    <td className="px-4 py-2.5 text-right tabular-nums">{byRule[c.pattern] ?? 0}</td>
                    <td className="whitespace-nowrap px-4 py-2.5 text-muted-foreground">{ago(c.created_at)}{c.created_by && c.created_by !== "system" ? ` · ${c.created_by.split("@")[0]}` : c.created_by === "system" ? " · default" : ""}</td>
                    <td className="px-4 py-2.5 text-right">
                      {confirmDel === c.pattern ? (
                        <span className="inline-flex items-center gap-1">
                          <button onClick={() => del(c.pattern)} className="rounded-md bg-red-500/10 px-2 py-1 text-[12px] font-medium text-red-600 hover:bg-red-500/15 dark:text-red-400">Remove</button>
                          <button onClick={() => setConfirmDel(null)} className="rounded-md p-1 text-muted-foreground hover:text-foreground"><X className="h-3.5 w-3.5" /></button>
                        </span>
                      ) : (
                        <button onClick={() => setConfirmDel(c.pattern)} aria-label={`Remove ${c.pattern}`} className="rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-foreground/[0.05] hover:text-foreground"><Trash2 className="h-3.5 w-3.5" /></button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* Conflicts */}
      <section className="surface overflow-hidden rounded-[14px]">
        <header className="flex items-center justify-between border-b border-[var(--dz-hairline)] px-4 py-3">
          <div className="flex items-center gap-2">
            {conflicts.length ? <AlertTriangle className="h-4 w-4 text-amber-500" /> : <ShieldCheck className="h-4 w-4 text-emerald-500" />}
            <h3 className="text-[14px] font-semibold">Existing names that break a rule</h3>
          </div>
          <span className="text-[12px] text-muted-foreground">Rules apply to new claims — review these by hand</span>
        </header>
        {conflicts.length === 0 ? (
          <p className="px-4 py-6 text-center text-[13px] text-muted-foreground">No user project or tunnel uses a reserved or blocked name.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-[13px]">
              <thead className="text-left text-[11.5px] text-muted-foreground">
                <tr className="border-b border-[var(--dz-hairline)]">
                  <th className="px-4 py-2 font-medium">Subdomain</th><th className="px-4 py-2 font-medium">Type</th>
                  <th className="px-4 py-2 font-medium">Owner</th><th className="px-4 py-2 font-medium">Rule</th><th className="px-4 py-2 font-medium">Status</th><th />
                </tr>
              </thead>
              <tbody>
                {conflicts.map((c) => (
                  <HolderRow key={c.kind + c.subdomain} h={c} onDone={() => mutate()} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <FindAndReclaim onDone={() => mutate()} />


      <div className="grid gap-5 lg:grid-cols-2">
        {/* Recent attempts */}
        <section className="surface overflow-hidden rounded-[14px]">
          <header className="border-b border-[var(--dz-hairline)] px-4 py-3"><h3 className="text-[14px] font-semibold">Recent blocked attempts</h3></header>
          {(stats?.recent ?? []).length === 0 ? (
            <p className="px-4 py-6 text-center text-[13px] text-muted-foreground">No one has tried to claim a reserved name yet.</p>
          ) : (
            <ul className="divide-y divide-[var(--dz-hairline)]">
              {stats!.recent.map((a, i) => (
                <li key={i} className="flex items-center justify-between gap-3 px-4 py-2.5 text-[13px]">
                  <span className="min-w-0">
                    <span className="font-mono font-medium">{a.attempt}</span>
                    <span className="block truncate text-[12px] text-muted-foreground">{a.user_email || "unknown user"} · rule <span className="font-mono">{a.rule}</span></span>
                  </span>
                  <span className="shrink-0 text-[12px] text-muted-foreground">{ago(a.created_at)}</span>
                </li>
              ))}
            </ul>
          )}
        </section>

        {/* Built-in names */}
        <section className="surface rounded-[14px] p-4">
          <div className="flex items-center justify-between gap-3">
            <h3 className="text-[14px] font-semibold">Built-in reserved names</h3>
            <input value={sysFilter} onChange={(e) => setSysFilter(e.target.value)} placeholder="Filter" className={cn(inputCls, "h-8 w-32 text-[12.5px]")} />
          </div>
          <p className="mt-1 text-[12.5px] text-muted-foreground">Platform hosts nobody but admins can claim. Edited in code (<span className="font-mono">db/subdomains.go</span>).</p>
          <div className="mt-3 flex flex-wrap gap-1.5">
            {shown.map((n) => (
              <span key={n} className="inline-flex h-6 items-center gap-1 rounded-md bg-foreground/[0.045] px-1.5 font-mono text-[11.5px] text-foreground/75 dark:bg-white/[0.06]">
                {n}{byRule[n] ? <span className="rounded bg-red-500/10 px-1 text-[10.5px] text-red-600 dark:text-red-400">{byRule[n]}</span> : null}
              </span>
            ))}
          </div>
          {!sysFilter && system.length > 36 && (
            <button onClick={() => setShowAll((v) => !v)} className="mt-3 text-[12.5px] font-medium text-muted-foreground hover:text-foreground">
              {showAll ? "Show fewer" : `Show all ${system.length}`}
            </button>
          )}
        </section>
      </div>
    </div>
  );
}

// One subdomain holder, with an inline "Reclaim" panel: move a project to a
// new subdomain (blank = generate one) or release a tunnel reservation.
function HolderRow({ h, onDone }: { h: Conflict | Holder; onDone: () => void }) {
  const [open, setOpen] = useState(false);
  const [newSub, setNewSub] = useState("");
  const [blockOld, setBlockOld] = useState(true);
  const [notifyOwner, setNotifyOwner] = useState(true);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [done, setDone] = useState<string | null>(null);
  const isProject = h.kind === "project";
  const admin = "is_admin" in h && h.is_admin;

  async function reclaim() {
    setBusy(true); setErr("");
    try {
      const r = await fetch(`${API}/api/v1/admin/reserved-names/reclaim`, {
        method: "POST", headers: { ...headers(), "Content-Type": "application/json" },
        body: JSON.stringify({ subdomain: h.subdomain, new_subdomain: newSub.trim(), block_old: blockOld, notify: notifyOwner, reason }),
      });
      const d = await r.json().catch(() => ({}));
      if (!r.ok) { setErr(d?.error || "Couldn’t reclaim it"); return; }
      setDone(d.result?.new ? `Moved to ${d.result.new}` : "Released");
      setOpen(false);
      onDone();
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <tr className="border-b border-[var(--dz-hairline)] last:border-0">
        <td className="px-4 py-2.5">
          <a href={`https://${h.subdomain}.deployzy.app`} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 font-mono hover:underline">
            {h.subdomain}<ArrowUpRight className="h-3 w-3 text-muted-foreground" />
          </a>
          {"project_name" in h && h.project_name && h.project_name !== h.subdomain && <span className="block text-[11.5px] text-muted-foreground">{h.project_name}</span>}
        </td>
        <td className="px-4 py-2.5 capitalize text-muted-foreground">{h.kind}</td>
        <td className="px-4 py-2.5">{h.user_email}{admin && <span className="ml-1.5 rounded bg-brand/10 px-1 text-[10.5px] text-[var(--dz-green-strong)] dark:text-brand">admin</span>}</td>
        <td className="px-4 py-2.5 font-mono text-muted-foreground">{h.rule || "—"}</td>
        <td className="px-4 py-2.5 text-muted-foreground">{h.status || "—"}</td>
        <td className="whitespace-nowrap px-4 py-2.5 text-right">
          {done ? <span className="text-[12px] text-emerald-600 dark:text-emerald-400">{done}</span> : (
            <button onClick={() => setOpen((v) => !v)} className="inline-flex items-center gap-1 rounded-md border border-[var(--dz-hairline)] px-2 py-1 text-[12px] font-medium hover:bg-foreground/[0.04]">
              <RotateCcw className="h-3 w-3" /> Reclaim
            </button>
          )}
        </td>
      </tr>
      {open && (
        <tr className="border-b border-[var(--dz-hairline)] bg-foreground/[0.02] dark:bg-white/[0.02]">
          <td colSpan={6} className="px-4 py-3">
            <div className="flex flex-col gap-2.5 lg:flex-row lg:items-end">
              {isProject ? (
                <label className="min-w-0 flex-1">
                  <span className="mb-1 block text-[11.5px] text-muted-foreground">New subdomain for this project</span>
                  <span className="flex items-center gap-1.5">
                    <input value={newSub} onChange={(e) => setNewSub(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ""))} placeholder="leave blank to generate one" maxLength={63} className={cn(inputCls, "font-mono")} />
                    <span className="shrink-0 font-mono text-[12px] text-muted-foreground">.deployzy.app</span>
                  </span>
                </label>
              ) : (
                <p className="flex-1 text-[12.5px] text-muted-foreground">This releases the tunnel reservation and cuts any live tunnel using it.</p>
              )}
              <label className="min-w-0 flex-1">
                <span className="mb-1 block text-[11.5px] text-muted-foreground">Reason (shown to the owner)</span>
                <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="e.g. impersonates a brand" maxLength={200} className={inputCls} />
              </label>
              <button onClick={reclaim} disabled={busy} className="pill pill-xs pill-ink shrink-0 disabled:opacity-50">
                {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <RotateCcw className="h-3.5 w-3.5" />} {isProject ? "Move & reclaim" : "Release"}
              </button>
            </div>
            <div className="mt-2.5 flex flex-wrap gap-x-5 gap-y-1.5 text-[12.5px] text-muted-foreground">
              <label className="inline-flex items-center gap-1.5"><input type="checkbox" checked={blockOld} onChange={(e) => setBlockOld(e.target.checked)} className="accent-[var(--dz-green-strong)]" /> Block <span className="font-mono">{h.subdomain}</span> afterwards</label>
              <label className="inline-flex items-center gap-1.5"><input type="checkbox" checked={notifyOwner} onChange={(e) => setNotifyOwner(e.target.checked)} className="accent-[var(--dz-green-strong)]" /> Tell the owner (in-app + email)</label>
              {isProject && <span>The app keeps running — only its address changes.</span>}
            </div>
            {err && <p className="mt-2 text-[12.5px] text-red-600 dark:text-red-400">{err}</p>}
          </td>
        </tr>
      )}
    </>
  );
}

// Search every project + tunnel subdomain by pattern (paypa*, *-login, or a
// plain fragment) and reclaim from the results.
function FindAndReclaim({ onDone }: { onDone: () => void }) {
  const [q, setQ] = useState("");
  const [res, setRes] = useState<{ results: Holder[]; total: number } | null>(null);
  const [loading, setLoading] = useState(false);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const term = q.trim();
    if (term.replace(/\*/g, "").length < 2) return;
    const t = setTimeout(() => {
      setLoading(true);
      fetch(`${API}/api/v1/admin/reserved-names?search=${encodeURIComponent(term)}`, { headers: headers() })
        .then((r) => (r.ok ? r.json() : null)).then((d) => d && setRes(d)).catch(() => {}).finally(() => setLoading(false));
    }, 300);
    return () => clearTimeout(t);
  }, [q, tick]);
  const active = q.trim().replace(/\*/g, "").length >= 2;

  return (
    <section className="surface overflow-hidden rounded-[14px]">
      <header className="flex flex-col gap-2.5 border-b border-[var(--dz-hairline)] px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h3 className="text-[14px] font-semibold">Find &amp; reclaim names</h3>
          <p className="text-[12px] text-muted-foreground">Search every project and tunnel subdomain. Use * as a wildcard: <span className="font-mono">paypa*</span>, <span className="font-mono">*-login</span>, <span className="font-mono">deployzy*</span>.</p>
        </div>
        <div className="relative sm:w-72">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <input value={q} onChange={(e) => setQ(e.target.value.toLowerCase())} placeholder="paypa*" className={cn(inputCls, "pl-8 font-mono")} />
          {loading && <Loader2 className="absolute right-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 animate-spin text-muted-foreground" />}
        </div>
      </header>
      {!active ? (
        <p className="px-4 py-6 text-center text-[13px] text-muted-foreground">Type at least 2 characters to search.</p>
      ) : !res || res.results.length === 0 ? (
        <p className="px-4 py-6 text-center text-[13px] text-muted-foreground">{loading ? "Searching…" : "No subdomain matches."}</p>
      ) : (
        <div className="overflow-x-auto">
          <p className="px-4 pt-2.5 text-[12px] text-muted-foreground">{res.total} match{res.total === 1 ? "" : "es"}{res.total > res.results.length ? ` · showing ${res.results.length}` : ""}</p>
          <table className="w-full text-[13px]">
            <thead className="text-left text-[11.5px] text-muted-foreground">
              <tr className="border-b border-[var(--dz-hairline)]">
                <th className="px-4 py-2 font-medium">Subdomain</th><th className="px-4 py-2 font-medium">Type</th>
                <th className="px-4 py-2 font-medium">Owner</th><th className="px-4 py-2 font-medium">Blocked by</th><th className="px-4 py-2 font-medium">Status</th><th />
              </tr>
            </thead>
            <tbody>
              {res.results.map((h) => (
                <HolderRow key={h.kind + h.subdomain} h={h} onDone={() => { onDone(); setTick((t) => t + 1); }} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
