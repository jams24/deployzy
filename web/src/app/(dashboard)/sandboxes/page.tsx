"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import {
  ArrowsClockwiseIcon, CircleNotchIcon, CubeIcon, LockKeyIcon, PlayIcon, PlusIcon,
  SparkleIcon, StopIcon, TerminalWindowIcon, TrashIcon, XIcon,
} from "@phosphor-icons/react";
import { EmptyState, IconTile, PageHeader, StatusPill } from "@/components/dashboard/kit";
import { TerminalModal } from "@/components/terminal-modal";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";

interface Sandbox {
  id: string;
  name: string;
  image: string;
  status: string; // provisioning|running|stopped|error|deleting
  persist: boolean;
  memory_mb: number;
  cpu_limit: number;
  error: string;
  expires_at: string | null;
  created_at: string;
}
interface SandboxImage { id: string; label: string; image: string; }
interface MyLimits {
  plan: string; is_admin: boolean;
  limits: { allow_sandboxes: boolean; max_sandboxes: number };
}

function relTime(iso: string): string {
  const t = new Date(iso).getTime();
  if (!t) return "";
  const s = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}
function expiresIn(iso: string | null): string {
  if (!iso) return "";
  const ms = new Date(iso).getTime() - Date.now();
  if (ms <= 0) return "expiring…";
  const h = Math.floor(ms / 3600000);
  const m = Math.floor((ms % 3600000) / 60000);
  return h > 0 ? `expires in ${h}h ${m}m` : `expires in ${m}m`;
}

export default function SandboxesPage() {
  const [sandboxes, setSandboxes] = useState<Sandbox[]>([]);
  const [images, setImages] = useState<SandboxImage[]>([]);
  const [limits, setLimits] = useState<MyLimits | null>(null);
  const [loading, setLoading] = useState(true);
  const [showCreate, setShowCreate] = useState(false);
  const [name, setName] = useState("");
  const [image, setImage] = useState("python");
  const [persist, setPersist] = useState(true);
  const [creating, setCreating] = useState(false);
  const [createErr, setCreateErr] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Sandbox | null>(null);
  const [shell, setShell] = useState<Sandbox | null>(null);
  const pollRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const headers = () => {
    const token = localStorage.getItem("sm_token");
    return { Authorization: `Bearer ${token}`, "Content-Type": "application/json" };
  };

  const load = useCallback(async () => {
    try {
      const [sRes, lRes] = await Promise.all([
        fetch(`${API}/api/v1/sandboxes`, { headers: headers() }),
        fetch(`${API}/api/v1/users/me/limits`, { headers: headers() }),
      ]);
      if (sRes.ok) {
        const d = await sRes.json();
        setSandboxes(d.sandboxes || []);
        if (d.images) setImages(d.images);
      }
      if (lRes.ok) setLimits(await lRes.json());
    } catch { /* ignore */ }
    setLoading(false);
  }, []);

  useEffect(() => { load(); }, [load]);

  // Poll while anything is mid-flight so provisioning/deleting resolves live.
  useEffect(() => {
    const transient = sandboxes.some((s) => s.status === "provisioning" || s.status === "deleting");
    if (pollRef.current) { clearTimeout(pollRef.current); pollRef.current = null; }
    if (transient) pollRef.current = setTimeout(load, 3000);
    return () => { if (pollRef.current) clearTimeout(pollRef.current); };
  }, [sandboxes, load]);

  async function create() {
    setCreating(true); setCreateErr("");
    try {
      const res = await fetch(`${API}/api/v1/sandboxes`, {
        method: "POST", headers: headers(),
        body: JSON.stringify({ name: name.trim(), image, persist }),
      });
      if (!res.ok) {
        const d = await res.json().catch(() => ({}));
        setCreateErr(d.error || "Failed to create sandbox");
        setCreating(false);
        return;
      }
      setShowCreate(false); setName(""); setPersist(true);
      await load();
    } catch { setCreateErr("Network error"); }
    setCreating(false);
  }

  async function action(id: string, verb: "stop" | "start") {
    setBusyId(id);
    try {
      await fetch(`${API}/api/v1/sandboxes/${id}/${verb}`, { method: "POST", headers: headers() });
      await load();
    } catch { /* ignore */ }
    setBusyId(null);
  }

  async function confirmDelete() {
    if (!deleteTarget) return;
    setBusyId(deleteTarget.id);
    try {
      await fetch(`${API}/api/v1/sandboxes/${deleteTarget.id}`, { method: "DELETE", headers: headers() });
      setDeleteTarget(null);
      await load();
    } catch { /* ignore */ }
    setBusyId(null);
  }

  const gated = limits && !limits.limits.allow_sandboxes && !limits.is_admin;
  const atCap = limits && !limits.is_admin && limits.limits.max_sandboxes > 0
    && sandboxes.filter((s) => s.status !== "deleting").length >= limits.limits.max_sandboxes;
  const imgLabel = (id: string) => images.find((i) => i.id === id)?.label || id;

  return (
    <div className="mx-auto w-full max-w-5xl px-4 py-6 sm:px-6">
      <PageHeader
        className="mb-7 animate-fade-in-up"
        title="Sandboxes"
        description="Spin up an isolated container from a base image and get a shell — run scripts, test code, poke at a REPL. Auto-stops when idle."
        actions={
          <>
            <button type="button" onClick={load} title="Refresh" aria-label="Refresh"
              className="flex h-8 w-8 items-center justify-center rounded-full border border-[var(--dz-hairline)] text-muted-foreground transition-colors hover:text-foreground">
              <ArrowsClockwiseIcon className="h-4 w-4" />
            </button>
            {!gated && (
              <button type="button" disabled={!!atCap} onClick={() => { setCreateErr(""); setShowCreate(true); }}
                className="pill pill-ink pill-xs disabled:opacity-40" title={atCap ? "You've reached your plan's sandbox limit" : ""}>
                <PlusIcon weight="bold" className="h-3.5 w-3.5" /> New sandbox
              </button>
            )}
          </>
        }
      />

      {loading ? (
        <div className="flex justify-center py-20 text-muted-foreground"><CircleNotchIcon className="h-6 w-6 animate-spin" /></div>
      ) : gated && sandboxes.length === 0 ? (
        <EmptyState
          icon={LockKeyIcon}
          title="Sandboxes aren't on your plan"
          description="Upgrade to spin up isolated environments and run code on demand."
          action={<Link href="/billing" className="pill pill-ink pill-xs"><SparkleIcon weight="fill" className="h-3.5 w-3.5" /> Upgrade plan</Link>}
        />
      ) : sandboxes.length === 0 ? (
        <EmptyState
          icon={CubeIcon}
          title="No sandboxes yet"
          description="Create one from a base image — it stays up for you to shell into, and auto-stops when idle."
          action={<button onClick={() => setShowCreate(true)} className="pill pill-ink pill-xs"><PlusIcon weight="bold" className="h-3.5 w-3.5" /> New sandbox</button>}
        />
      ) : (
        <>
        {gated && (
          <div className="mb-4 flex flex-wrap items-center gap-3 rounded-[14px] border border-amber-500/25 bg-amber-500/[0.07] px-4 py-3 text-[13px]">
            <LockKeyIcon className="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
            <span className="flex-1 text-foreground/85">
              Sandboxes aren&rsquo;t on your current plan, so these are stopped and can&rsquo;t be started again. You can still delete them.
            </span>
            <Link href="/billing" className="pill pill-ink pill-xs"><SparkleIcon weight="fill" className="h-3.5 w-3.5" /> Upgrade plan</Link>
          </div>
        )}
        <div className="grid gap-3 sm:grid-cols-2">
          {sandboxes.map((s) => (
            <div key={s.id} className="flex flex-col gap-3 rounded-[16px] border border-[var(--dz-hairline)] bg-card p-4">
              <div className="flex items-start gap-3">
                <IconTile icon={CubeIcon} tone="brand" size="sm" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate text-[14px] font-semibold tracking-[-0.01em]">{s.name}</span>
                    <StatusPill status={s.status} />
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[12px] text-muted-foreground">
                    <span>{imgLabel(s.image)}</span>
                    <span>·</span>
                    <span>{s.memory_mb}MB · {s.cpu_limit} vCPU</span>
                    {s.persist && <><span>·</span><span>persistent</span></>}
                  </div>
                  <div className="mt-0.5 text-[11.5px] text-muted-foreground/70">
                    created {relTime(s.created_at)}
                    {s.status === "running" && s.expires_at ? ` · ${expiresIn(s.expires_at)}` : ""}
                  </div>
                  {(s.status === "error" || s.status === "stopped") && s.error && (
                    <div className="mt-1 text-[11.5px] text-rose-500">{s.error}</div>
                  )}
                </div>
              </div>
              <div className="flex items-center gap-2">
                {gated && (s.status === "running" || s.status === "stopped") ? (
                  <Link href="/billing" className="pill pill-xs">
                    <SparkleIcon weight="fill" className="h-3.5 w-3.5" /> Upgrade to use
                  </Link>
                ) : s.status === "running" ? (
                  <>
                    <button onClick={() => setShell(s)} className="pill pill-ink pill-xs">
                      <TerminalWindowIcon className="h-3.5 w-3.5" /> Shell
                    </button>
                    <button disabled={busyId === s.id} onClick={() => action(s.id, "stop")} className="pill pill-xs disabled:opacity-40">
                      <StopIcon className="h-3.5 w-3.5" /> Stop
                    </button>
                  </>
                ) : s.status === "stopped" ? (
                  <button disabled={busyId === s.id} onClick={() => action(s.id, "start")} className="pill pill-ink pill-xs disabled:opacity-40">
                    {busyId === s.id ? <CircleNotchIcon className="h-3.5 w-3.5 animate-spin" /> : <PlayIcon className="h-3.5 w-3.5" />} Start
                  </button>
                ) : (
                  <span className="inline-flex items-center gap-1.5 text-[12px] text-muted-foreground">
                    <CircleNotchIcon className="h-3.5 w-3.5 animate-spin" /> {s.status}
                  </span>
                )}
                <div className="flex-1" />
                <button disabled={busyId === s.id || s.status === "deleting"} onClick={() => setDeleteTarget(s)}
                  className="flex h-7 w-7 items-center justify-center rounded-full text-muted-foreground transition-colors hover:text-rose-500 disabled:opacity-40" title="Delete">
                  <TrashIcon className="h-4 w-4" />
                </button>
              </div>
            </div>
          ))}
        </div>
        </>
      )}

      {/* Create modal */}
      {showCreate && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm" onMouseDown={() => setShowCreate(false)}>
          <div className="w-full max-w-md rounded-[16px] border border-[var(--dz-hairline)] bg-card p-5 shadow-2xl" onMouseDown={(e) => e.stopPropagation()}>
            <div className="mb-4 flex items-center justify-between">
              <h2 className="text-[16px] font-semibold">New sandbox</h2>
              <button onClick={() => setShowCreate(false)} className="text-muted-foreground hover:text-foreground"><XIcon className="h-4 w-4" /></button>
            </div>
            <label className="mb-1 block text-[12px] font-medium text-muted-foreground">Name</label>
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder="my-sandbox" maxLength={60}
              className="mb-3 w-full rounded-[10px] border border-[var(--dz-hairline)] bg-background px-3 py-2 text-[14px] focus:border-brand/50 focus:outline-none" />
            <label className="mb-1 block text-[12px] font-medium text-muted-foreground">Base image</label>
            <div className="mb-3 grid grid-cols-2 gap-2">
              {images.map((im) => (
                <button key={im.id} type="button" onClick={() => setImage(im.id)}
                  className={`rounded-[10px] border px-3 py-2 text-left text-[13px] transition-colors ${image === im.id ? "border-brand/60 bg-brand/[0.06] font-medium" : "border-[var(--dz-hairline)] hover:border-foreground/20"}`}>
                  {im.label}
                </button>
              ))}
            </div>
            <label className="mb-4 flex cursor-pointer items-center gap-2 text-[13px]">
              <input type="checkbox" checked={persist} onChange={(e) => setPersist(e.target.checked)} className="accent-[var(--dz-green-strong)]" />
              Keep a persistent <code className="rounded bg-foreground/[0.06] px-1">/workspace</code> volume
            </label>
            {createErr && <div className="mb-3 rounded-[10px] bg-rose-500/10 px-3 py-2 text-[12.5px] text-rose-500">{createErr}</div>}
            <button onClick={create} disabled={creating} className="pill pill-ink w-full justify-center disabled:opacity-50">
              {creating ? <><CircleNotchIcon className="h-4 w-4 animate-spin" /> Creating…</> : <><PlusIcon weight="bold" className="h-4 w-4" /> Create sandbox</>}
            </button>
          </div>
        </div>
      )}

      {/* Delete confirm */}
      {deleteTarget && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm" onMouseDown={() => setDeleteTarget(null)}>
          <div className="w-full max-w-sm rounded-[16px] border border-[var(--dz-hairline)] bg-card p-5 shadow-2xl" onMouseDown={(e) => e.stopPropagation()}>
            <h2 className="mb-1 text-[16px] font-semibold">Delete sandbox</h2>
            <p className="mb-4 text-[13px] text-muted-foreground">
              Permanently remove <span className="font-medium text-foreground">{deleteTarget.name}</span>
              {deleteTarget.persist ? " and its /workspace volume" : ""}. This can't be undone.
            </p>
            <div className="flex gap-2">
              <button onClick={() => setDeleteTarget(null)} className="pill pill-xs flex-1 justify-center">Cancel</button>
              <button onClick={confirmDelete} disabled={busyId === deleteTarget.id}
                className="pill pill-xs flex-1 justify-center border-rose-500/40 text-rose-500 hover:bg-rose-500/10 disabled:opacity-50">
                {busyId === deleteTarget.id ? <CircleNotchIcon className="h-3.5 w-3.5 animate-spin" /> : <TrashIcon className="h-3.5 w-3.5" />} Delete
              </button>
            </div>
          </div>
        </div>
      )}

      {shell && (
        <TerminalModal
          projectId={shell.id}
          projectName={shell.name}
          wsPath={`/api/v1/ws/sandboxes/${shell.id}/terminal`}
          onClose={() => setShell(null)}
        />
      )}
    </div>
  );
}
