"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import {
  ArrowSquareOutIcon, ArrowsClockwiseIcon, CircleNotchIcon, CubeIcon, GlobeHemisphereWestIcon, LockKeyIcon, PlayIcon, PlusIcon,
  RobotIcon, RocketLaunchIcon, SparkleIcon, StopIcon, TerminalWindowIcon, TrashIcon, WarningIcon, XIcon,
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
  preview_url?: string; // https://sbx-<token>-{port}.deployzy.app
  ai_usage?: { requests: number; input_tokens: number; output_tokens: number };
  trial?: boolean;
  deployed_project_id?: string;
}
interface SandboxImage { id: string; label: string; image: string; description?: string; agent_keys?: boolean }
interface TrialInfo {
  enabled: boolean; eligible: boolean; reason?: string;
  minutes_per_day: number; used_seconds: number; remaining_seconds: number;
}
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
  const [trial, setTrial] = useState<TrialInfo | null>(null);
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
  const [deployTarget, setDeployTarget] = useState<Sandbox | null>(null);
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
        setTrial(d.trial || null);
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
        body: JSON.stringify({
          name: name.trim(), image, persist,
        }),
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
  // Plans without sandboxes get a metered free trial (one sandbox, N min/day).
  const onTrial = !!gated && !!trial?.enabled;
  const liveTrial = sandboxes.some((s) => s.trial && s.status !== "deleting");
  const atCap = onTrial
    ? liveTrial || !trial?.eligible
    : limits && !limits.is_admin && limits.limits.max_sandboxes > 0
      && sandboxes.filter((s) => s.status !== "deleting").length >= limits.limits.max_sandboxes;
  const trialLeftMin = trial ? Math.floor(trial.remaining_seconds / 60) : 0;
  const imgLabel = (id: string) => images.find((i) => i.id === id)?.label || id;

  return (
    <div className="mx-auto w-full max-w-5xl px-4 py-6 sm:px-6">
      <PageHeader
        className="mb-7 animate-fade-in-up"
        title="Sandboxes"
        description="An isolated container with a shell. Run code, open a live preview of any port, and deploy /workspace as a project in one click. Auto-stops when idle."
        actions={
          <>
            <button type="button" onClick={load} title="Refresh" aria-label="Refresh"
              className="flex h-8 w-8 items-center justify-center rounded-full border border-[var(--dz-hairline)] text-muted-foreground transition-colors hover:text-foreground">
              <ArrowsClockwiseIcon className="h-4 w-4" />
            </button>
            {(!gated || onTrial) && (
              <button type="button" disabled={!!atCap} onClick={() => { setCreateErr(""); setShowCreate(true); }}
                className="pill pill-ink pill-xs disabled:opacity-40"
                title={atCap ? (onTrial ? (liveTrial ? "The free trial includes one sandbox at a time" : trial?.reason || "") : "You've reached your plan's sandbox limit") : ""}>
                <PlusIcon weight="bold" className="h-3.5 w-3.5" /> New sandbox
              </button>
            )}
          </>
        }
      />

      {loading ? (
        <div className="flex justify-center py-20 text-muted-foreground"><CircleNotchIcon className="h-6 w-6 animate-spin" /></div>
      ) : onTrial && sandboxes.length === 0 ? (
        <EmptyState
          icon={CubeIcon}
          title="Try sandboxes free"
          description={`${trial!.minutes_per_day} free minutes a day on your plan: one isolated sandbox with a shell, AI coding agents and one-click deploy. Upgrade for persistent storage, live previews and no time limit.`}
          action={
            <div className="flex flex-wrap justify-center gap-2">
              <button disabled={!trial!.eligible} onClick={() => { setCreateErr(""); setShowCreate(true); }} className="pill pill-ink pill-xs disabled:opacity-40">
                <PlusIcon weight="bold" className="h-3.5 w-3.5" /> Start free sandbox
              </button>
              <Link href="/billing" className="pill pill-xs"><SparkleIcon weight="fill" className="h-3.5 w-3.5" /> Upgrade</Link>
            </div>
          }
        />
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
        {onTrial && (
          <div className="mb-4 flex flex-wrap items-center gap-3 rounded-[14px] border border-[var(--dz-hairline)] bg-card px-4 py-3 text-[13px]">
            <div className="min-w-0 flex-1">
              <p className="font-medium">
                Free trial · <span className="tabular-nums">{trialLeftMin}</span> of {trial!.minutes_per_day} min left today
              </p>
              <div className="mt-1.5 h-[3px] w-full max-w-xs overflow-hidden rounded-full bg-foreground/[0.07]">
                <div className="h-full rounded-full bg-brand" style={{ width: `${Math.min(100, (trial!.remaining_seconds / (trial!.minutes_per_day * 60)) * 100)}%` }} />
              </div>
              <p className="mt-1.5 text-[12px] text-muted-foreground">
                {trial!.reason || "One sandbox, no persistent storage or preview links. Resets at midnight UTC."}
              </p>
            </div>
            <Link href="/billing" className="pill pill-ink pill-xs"><SparkleIcon weight="fill" className="h-3.5 w-3.5" /> Upgrade</Link>
          </div>
        )}
        {gated && !onTrial && (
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
                    {s.trial && <><span>·</span><span>free trial</span></>}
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
              {s.status === "running" && !gated && s.preview_url && <PreviewPorts sandbox={s} />}
              {s.ai_usage && s.ai_usage.requests > 0 && (
                <p className="flex items-center gap-1.5 text-[11.5px] text-muted-foreground">
                  <RobotIcon className="h-3.5 w-3.5" />
                  {s.ai_usage.requests.toLocaleString()} AI request{s.ai_usage.requests === 1 ? "" : "s"} via your key ·{" "}
                  {fmtTokens(s.ai_usage.input_tokens + s.ai_usage.output_tokens)} tokens
                </p>
              )}
              <div className="flex items-center gap-2">
                {gated && !(onTrial && s.trial) && (s.status === "running" || s.status === "stopped") ? (
                  <Link href="/billing" className="pill pill-xs">
                    <SparkleIcon weight="fill" className="h-3.5 w-3.5" /> Upgrade to use
                  </Link>
                ) : s.status === "running" ? (
                  <>
                    <button onClick={() => setShell(s)} className="pill pill-ink pill-xs">
                      <TerminalWindowIcon className="h-3.5 w-3.5" /> Shell
                    </button>
                    <button onClick={() => setDeployTarget(s)} className="pill pill-xs" title="Deploy /workspace as a project">
                      <RocketLaunchIcon className="h-3.5 w-3.5" /> Deploy
                    </button>
                    <button disabled={busyId === s.id} onClick={() => action(s.id, "stop")} className="pill pill-xs disabled:opacity-40">
                      <StopIcon className="h-3.5 w-3.5" /> Stop
                    </button>
                  </>
                ) : s.status === "stopped" ? (
                  <>
                    <button disabled={busyId === s.id} onClick={() => action(s.id, "start")} className="pill pill-ink pill-xs disabled:opacity-40">
                      {busyId === s.id ? <CircleNotchIcon className="h-3.5 w-3.5 animate-spin" /> : <PlayIcon className="h-3.5 w-3.5" />} Start
                    </button>
                    {s.persist && (
                      <button onClick={() => setDeployTarget(s)} className="pill pill-xs" title="Deploy /workspace as a project">
                        <RocketLaunchIcon className="h-3.5 w-3.5" /> Deploy
                      </button>
                    )}
                  </>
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
                  className={`rounded-[10px] border px-3 py-2 text-left text-[13px] transition-colors ${im.description ? "col-span-2" : ""} ${image === im.id ? "border-brand/60 bg-brand/[0.06] font-medium" : "border-[var(--dz-hairline)] hover:border-foreground/20"}`}>
                  <span className="flex items-center gap-1.5">
                    {im.agent_keys && <RobotIcon weight="duotone" className="h-4 w-4 text-[var(--dz-green-strong)] dark:text-brand" />}
                    {im.label}
                  </span>
                  {im.description && <span className="mt-0.5 block text-[11.5px] font-normal text-muted-foreground">{im.description}</span>}
                </button>
              ))}
            </div>
            {images.find((i) => i.id === image)?.agent_keys && <AgentKeys />}
            {onTrial ? (
              <p className="mb-4 rounded-[10px] bg-foreground/[0.04] px-3 py-2 text-[12px] leading-snug text-muted-foreground dark:bg-white/[0.05]">
                Free trial: stops when today&rsquo;s {trial!.minutes_per_day} minutes run out ({trialLeftMin} left) and doesn&rsquo;t keep files between runs. Deploy what you build before it stops.
              </p>
            ) : (
            <label className="mb-4 flex cursor-pointer items-center gap-2 text-[13px]">
              <input type="checkbox" checked={persist} onChange={(e) => setPersist(e.target.checked)} className="accent-[var(--dz-green-strong)]" />
              Keep a persistent <code className="rounded bg-foreground/[0.06] px-1">/workspace</code> volume <span className="text-muted-foreground">(survives stop/start)</span>
            </label>
            )}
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
              {deleteTarget.persist ? " and its /workspace volume" : ""}. This can’t be undone.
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

      {deployTarget && (
        <DeployModal sandbox={deployTarget} onClose={() => setDeployTarget(null)} onDone={load} />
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

const authHeaders = () => ({
  Authorization: `Bearer ${typeof window !== "undefined" ? localStorage.getItem("sm_token") : ""}`,
  "Content-Type": "application/json",
});

// Live preview links for whatever the sandbox is serving. Polls the ports the
// sandbox listens on; any port can also be opened by hand.
function PreviewPorts({ sandbox }: { sandbox: Sandbox }) {
  const [ports, setPorts] = useState<number[]>([]);
  const [loopback, setLoopback] = useState<number[]>([]);
  const [manual, setManual] = useState("");
  const url = (p: number | string) => (sandbox.preview_url || "").replace("{port}", String(p));

  useEffect(() => {
    let stop = false;
    let t: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const r = await fetch(`${API}/api/v1/sandboxes/${sandbox.id}/ports`, { headers: authHeaders() });
        if (r.ok && !stop) {
          const d = await r.json();
          setPorts(d.ports || []);
          setLoopback(d.loopback || []);
        }
      } catch { /* ignore */ }
      if (!stop) t = setTimeout(tick, document.visibilityState === "visible" ? 6000 : 20000);
    };
    tick();
    return () => { stop = true; clearTimeout(t); };
  }, [sandbox.id]);

  const manualPort = Number(manual);
  const manualOk = Number.isInteger(manualPort) && manualPort > 0 && manualPort < 65536;

  return (
    <div className="rounded-[12px] border border-[var(--dz-hairline)] bg-foreground/[0.02] px-3 py-2.5 dark:bg-white/[0.02]">
      <div className="flex items-center gap-1.5 text-[11.5px] font-medium text-muted-foreground">
        <GlobeHemisphereWestIcon className="h-3.5 w-3.5" /> Preview
      </div>
      <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
        {ports.length === 0 && (
          <span className="text-[12px] text-muted-foreground">Start a server on <span className="font-mono">0.0.0.0</span> and it shows up here.</span>
        )}
        {ports.map((p) => (
          <a key={p} href={url(p)} target="_blank" rel="noopener noreferrer"
            className="inline-flex h-7 items-center gap-1.5 rounded-full border border-[var(--dz-hairline)] bg-background px-2.5 text-[12px] font-medium transition-colors hover:border-foreground/25">
            <span className="h-1.5 w-1.5 rounded-full bg-[var(--dz-live)]" />
            <span className="font-mono">:{p}</span>
            <ArrowSquareOutIcon className="h-3 w-3 text-muted-foreground" />
          </a>
        ))}
        <span className="ml-auto inline-flex items-center gap-1">
          <input value={manual} onChange={(e) => setManual(e.target.value.replace(/\D/g, "").slice(0, 5))} placeholder="port"
            className="h-7 w-16 rounded-full border border-[var(--dz-hairline)] bg-background px-2.5 font-mono text-[12px] outline-none focus:border-foreground/30" />
          <a href={manualOk ? url(manualPort) : undefined} target="_blank" rel="noopener noreferrer" aria-disabled={!manualOk}
            className={`inline-flex h-7 items-center rounded-full px-2.5 text-[12px] font-medium ${manualOk ? "bg-foreground text-background" : "pointer-events-none bg-foreground/10 text-muted-foreground"}`}>
            Open
          </a>
        </span>
      </div>
      {loopback.length > 0 && (
        <p className="mt-1.5 flex items-start gap-1.5 text-[11.5px] text-amber-600 dark:text-amber-400">
          <WarningIcon className="mt-px h-3.5 w-3.5 shrink-0" />
          <span>Port{loopback.length > 1 ? "s" : ""} {loopback.join(", ")} only listen{loopback.length > 1 ? "" : "s"} on localhost, so previews can&rsquo;t reach {loopback.length > 1 ? "them" : "it"}. Bind to <span className="font-mono">0.0.0.0</span> (e.g. <span className="font-mono">--host 0.0.0.0</span>).</span>
        </p>
      )}
    </div>
  );
}

// "Deploy this sandbox": packs /workspace and deploys it as a project. The
// first deploy creates a project; later ones update it.
function DeployModal({ sandbox, onClose, onDone }: { sandbox: Sandbox; onClose: () => void; onDone: () => void }) {
  const linked = !!sandbox.deployed_project_id;
  const [name, setName] = useState(sandbox.name);
  const [asNew, setAsNew] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [res, setRes] = useState<{ project_id: string; url: string; subdomain: string; created: boolean; files: number } | null>(null);

  async function go() {
    setBusy(true); setErr("");
    try {
      const r = await fetch(`${API}/api/v1/sandboxes/${sandbox.id}/deploy`, {
        method: "POST", headers: authHeaders(), body: JSON.stringify({ name: name.trim(), new: asNew }),
      });
      const d = await r.json().catch(() => ({}));
      if (!r.ok) { setErr(d.error || "Deploy failed"); return; }
      setRes(d);
      onDone();
    } catch { setErr("Network error"); } finally { setBusy(false); }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm" onMouseDown={onClose}>
      <div className="w-full max-w-md rounded-[16px] border border-[var(--dz-hairline)] bg-card p-5 shadow-2xl" onMouseDown={(e) => e.stopPropagation()}>
        <div className="mb-1 flex items-center justify-between">
          <h2 className="text-[16px] font-semibold">{res ? "Deploying" : "Deploy this sandbox"}</h2>
          <button onClick={onClose} className="text-muted-foreground hover:text-foreground"><XIcon className="h-4 w-4" /></button>
        </div>
        {res ? (
          <>
            <p className="text-[13px] text-muted-foreground">
              Packed {res.files} file{res.files === 1 ? "" : "s"} from <span className="font-mono">/workspace</span> and {res.created ? "created" : "updated"} <span className="font-medium text-foreground">{res.subdomain}</span>. The build takes a minute or two.
            </p>
            <div className="mt-3 rounded-[10px] border border-[var(--dz-hairline)] px-3 py-2 font-mono text-[12.5px]">{res.url.replace(/^https?:\/\//, "")}</div>
            <div className="mt-4 flex gap-2">
              <Link href={`/projects/${res.project_id}`} className="pill pill-ink pill-xs flex-1 justify-center">Watch the build</Link>
              <a href={res.url} target="_blank" rel="noopener noreferrer" className="pill pill-xs flex-1 justify-center">Open site <ArrowSquareOutIcon className="h-3.5 w-3.5" /></a>
            </div>
          </>
        ) : (
          <>
            <p className="mb-4 text-[13px] text-muted-foreground">
              Packs everything in <span className="font-mono">/workspace</span> (skipping <span className="font-mono">node_modules</span>, <span className="font-mono">.git</span>, virtualenvs and caches) and deploys it. The framework is detected automatically, or your Dockerfile is used if there is one.
            </p>
            {linked && !asNew ? (
              <p className="mb-3 rounded-[10px] bg-foreground/[0.04] px-3 py-2 text-[12.5px] dark:bg-white/[0.05]">
                Updates the project you deployed from this sandbox before.
              </p>
            ) : (
              <>
                <label className="mb-1 block text-[12px] font-medium text-muted-foreground">Project name</label>
                <input value={name} onChange={(e) => setName(e.target.value)} maxLength={60}
                  className="mb-3 w-full rounded-[10px] border border-[var(--dz-hairline)] bg-background px-3 py-2 text-[14px] focus:border-brand/50 focus:outline-none" />
              </>
            )}
            {linked && (
              <label className="mb-3 flex cursor-pointer items-center gap-2 text-[13px]">
                <input type="checkbox" checked={asNew} onChange={(e) => setAsNew(e.target.checked)} className="accent-[var(--dz-green-strong)]" />
                Deploy as a new project instead
              </label>
            )}
            {err && <div className="mb-3 rounded-[10px] bg-rose-500/10 px-3 py-2 text-[12.5px] text-rose-500">{err}</div>}
            <button onClick={go} disabled={busy} className="pill pill-ink w-full justify-center disabled:opacity-50">
              {busy ? <><CircleNotchIcon className="h-4 w-4 animate-spin" /> Packing files…</> : <><RocketLaunchIcon className="h-4 w-4" /> {linked && !asNew ? "Redeploy" : "Deploy"}</>}
            </button>
          </>
        )}
      </div>
    </div>
  );
}

function fmtTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1).replace(/\.0$/, "")}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1).replace(/\.0$/, "")}k`;
  return String(n);
}

// Which saved provider keys an agents sandbox will be routed through. Keys stay
// on Deployzy's side: the sandbox only gets a token that dies with it.
const GATEWAY_PROVIDERS = [
  { id: "anthropic", label: "Anthropic", tool: "Claude Code", hint: "sk-ant-…" },
  { id: "openai", label: "OpenAI", tool: "Codex", hint: "sk-…" },
] as const;

function AgentKeys() {
  const [keys, setKeys] = useState<{ provider: string; preview: string }[] | null>(null);
  const [adding, setAdding] = useState<string | null>(null);
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const load = useCallback(async () => {
    try {
      const r = await fetch(`${API}/api/v1/ai/keys`, { headers: authHeaders() });
      if (r.ok) setKeys((await r.json()).keys || []);
    } catch { /* ignore */ }
  }, []);
  useEffect(() => {
    let live = true;
    fetch(`${API}/api/v1/ai/keys`, { headers: authHeaders() })
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => { if (live && d) setKeys(d.keys || []); })
      .catch(() => {});
    return () => { live = false; };
  }, []);

  const OPENCODE_LABELS: Record<string, string> = {
    anthropic: "Anthropic", openai: "OpenAI", deepseek: "DeepSeek", xai: "xAI", groq: "Groq", mistral: "Mistral", moonshot: "Moonshot",
  };
  const opencodeKeys = (keys || []).map((k) => OPENCODE_LABELS[k.provider]).filter(Boolean);

  async function save(provider: string) {
    setBusy(true); setErr("");
    try {
      const r = await fetch(`${API}/api/v1/ai/keys`, {
        method: "PUT", headers: authHeaders(), body: JSON.stringify({ provider, api_key: value.trim() }),
      });
      if (!r.ok) { setErr((await r.json().catch(() => ({}))).error || "Couldn't save the key"); return; }
      setAdding(null); setValue("");
      await load();
    } catch { setErr("Network error"); } finally { setBusy(false); }
  }

  return (
    <div className="mb-3 rounded-[12px] border border-[var(--dz-hairline)] p-3">
      <p className="mb-2 text-[12px] font-medium text-muted-foreground">Your AI keys</p>
      <div className="space-y-1.5">
        {GATEWAY_PROVIDERS.map((p) => {
          const k = keys?.find((x) => x.provider === p.id);
          return (
            <div key={p.id}>
              <div className="flex items-center gap-2 text-[12.5px]">
                <span className={`h-1.5 w-1.5 rounded-full ${k ? "bg-[var(--dz-live)]" : "bg-foreground/20"}`} />
                <span className="font-medium">{p.tool}</span>
                <span className="text-muted-foreground">· {p.label}</span>
                <span className="ml-auto">
                  {keys === null ? (
                    <CircleNotchIcon className="h-3.5 w-3.5 animate-spin text-muted-foreground" />
                  ) : k ? (
                    <span className="font-mono text-[11.5px] text-muted-foreground">{k.preview}</span>
                  ) : adding !== p.id ? (
                    <button type="button" onClick={() => { setAdding(p.id); setValue(""); setErr(""); }} className="text-[12px] font-medium text-[var(--dz-green-strong)] hover:underline dark:text-brand">
                      Add key
                    </button>
                  ) : null}
                </span>
              </div>
              {adding === p.id && (
                <div className="mt-1.5 flex gap-1.5">
                  <input type="password" autoFocus autoComplete="off" spellCheck={false} value={value} onChange={(e) => setValue(e.target.value)}
                    placeholder={`${p.label} API key · ${p.hint}`} aria-label={`${p.label} API key`}
                    className="min-w-0 flex-1 rounded-[10px] border border-[var(--dz-hairline)] bg-background px-3 py-1.5 font-mono text-[12.5px] focus:border-brand/50 focus:outline-none" />
                  <button type="button" disabled={busy || !value.trim()} onClick={() => save(p.id)} className="pill pill-ink pill-xs disabled:opacity-40">
                    {busy ? <CircleNotchIcon className="h-3.5 w-3.5 animate-spin" /> : "Save"}
                  </button>
                  <button type="button" onClick={() => setAdding(null)} className="pill pill-xs">Cancel</button>
                </div>
              )}
            </div>
          );
        })}
      </div>
      <div className="mt-1.5 flex items-center gap-2 text-[12.5px]">
        <span className={`h-1.5 w-1.5 rounded-full ${opencodeKeys.length ? "bg-[var(--dz-live)]" : "bg-foreground/20"}`} />
        <span className="font-medium">opencode</span>
        <span className="min-w-0 truncate text-muted-foreground">
          · {keys === null ? "…" : opencodeKeys.length ? opencodeKeys.join(", ") : "any key below, or DeepSeek, xAI, Groq, Mistral, Moonshot"}
        </span>
      </div>
      {err && <p className="mt-2 text-[11.5px] text-rose-500">{err}</p>}
      <p className="mt-2.5 text-[11.5px] leading-snug text-muted-foreground">
        Saved keys stay encrypted on Deployzy. The sandbox gets a token that only works while it runs, so your real key is never inside it. These are the same keys the Deployzy AI agent uses (<Link href="/api-keys" className="underline underline-offset-2">manage or add DeepSeek, xAI, Groq…</Link>).
        No key? Sign in from the shell with <span className="font-mono">claude</span> or <span className="font-mono">codex login</span>.
      </p>
    </div>
  );
}
