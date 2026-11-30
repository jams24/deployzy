"use client";

// ProjectProvider powers every /projects/[id]/* route. It owns the single
// source of truth for the project object (fetched from GET /projects/{id}),
// slow-polls it (15s, 3s while building), and exposes the mutation actions
// (deploy / stop / move / delete) shared by the header, overview and settings.
// Tabs read the project via useProject() — no per-tab refetching of the core
// record.

import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { API, headers, type Project } from "./project-shared";
import { useApi } from "@/lib/swr";

interface ProjectCtxValue {
  project: Project;
  /** Re-fetch the project record immediately. */
  refresh: () => Promise<void>;
  deploying: boolean;
  deleting: boolean;
  /** Trigger a deploy (optionally pinned to a commit) and go watch the logs. */
  deploy: (opts?: { commitSha?: string; stay?: boolean }) => Promise<void>;
  stop: () => Promise<void>;
  move: (workerServerId: string) => Promise<void>;
  /** Delete the project and go back to the list. Returns false if blocked. */
  remove: () => Promise<void>;
}

interface ProjectResponse { project: Project; server?: Project["server"] }

const ProjectCtx = createContext<ProjectCtxValue | null>(null);

export function useProject(): ProjectCtxValue {
  const ctx = useContext(ProjectCtx);
  if (!ctx) throw new Error("useProject must be used inside <ProjectProvider>");
  return ctx;
}

export function ProjectProvider({ id, children }: { id: string; children: React.ReactNode }) {
  const router = useRouter();
  const [deploying, setDeploying] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const deployTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  // The project record is cached + shared via SWR, so returning to any
  // /projects/[id]/* tab paints instantly from cache. SWR owns the polling:
  // 3s while building (fast badge/button updates), 15s otherwise — the slow
  // poll also catches auto-deploys (GitHub webhook) the frontend didn't fire.
  const { data, error, mutate } = useApi<ProjectResponse>(`/api/v1/projects/${id}`, {
    refreshInterval: (latest) => (latest?.project?.status === "building" ? 3000 : 15000),
  });
  const project: Project | null = data?.project ? { ...data.project, server: data.server ?? null } : null;
  const notFound = error?.status === 404;

  const refresh = useCallback(async () => { await mutate(); }, [mutate]);

  useEffect(() => () => { if (deployTimer.current) clearTimeout(deployTimer.current); }, []);

  const deploy = useCallback(async (opts?: { commitSha?: string; stay?: boolean }) => {
    setDeploying(true);
    // Optimistic: flip the badge to "building" before the next revalidation.
    mutate((cur) => (cur ? { ...cur, project: { ...cur.project, status: "building" } } : cur), { revalidate: false });
    await fetch(`${API}/api/v1/projects/${id}/deploy`, {
      method: "POST", headers: headers(),
      body: opts?.commitSha ? JSON.stringify({ commit_sha: opts.commitSha }) : undefined,
    });
    mutate();
    if (!opts?.stay) router.push(`/projects/${id}/logs`);
    deployTimer.current = setTimeout(() => setDeploying(false), 3000);
  }, [id, mutate, router]);

  const stop = useCallback(async () => {
    mutate((cur) => (cur ? { ...cur, project: { ...cur.project, status: "stopped" } } : cur), { revalidate: false });
    await fetch(`${API}/api/v1/projects/${id}/stop`, { method: "POST", headers: headers() });
    mutate();
  }, [id, mutate]);

  const move = useCallback(async (workerServerId: string) => {
    setDeploying(true);
    const res = await fetch(`${API}/api/v1/projects/${id}/move`, {
      method: "POST", headers: headers(), body: JSON.stringify({ worker_server_id: workerServerId }),
    });
    if (!res.ok) {
      const e = await res.json().catch(() => ({}));
      alert(e.error || "Move failed");
      setDeploying(false);
      return;
    }
    mutate();
    deployTimer.current = setTimeout(() => setDeploying(false), 3000);
  }, [id, mutate]);

  const remove = useCallback(async () => {
    // Tearing down the container can take several seconds — keep the button
    // busy so it's clearly working instead of appearing frozen.
    setDeleting(true);
    try {
      const res = await fetch(`${API}/api/v1/projects/${id}`, { method: "DELETE", headers: headers() });
      // The delete succeeds even if container teardown couldn't be confirmed
      // (e.g. a BYOC server was unreachable) — surface that so the user knows
      // to check for an orphaned container.
      try {
        const data = await res.json();
        if (data?.warning) alert(data.warning);
      } catch {}
      router.push("/projects");
    } finally {
      setDeleting(false);
    }
  }, [id, router]);

  if (notFound) {
    return (
      <div className="animate-fade-in-up rounded-2xl surface p-10 text-center">
        <p className="text-sm text-muted-foreground">Project not found — it may have been deleted.</p>
        <button onClick={() => router.push("/projects")} className="mt-3 text-sm text-emerald-600 dark:text-emerald-400 hover:underline">
          ← Back to Projects
        </button>
      </div>
    );
  }

  if (!project) {
    return <p className="mt-8 text-sm text-muted-foreground animate-pulse">Loading project…</p>;
  }

  return (
    <ProjectCtx.Provider value={{ project, refresh, deploying, deleting, deploy, stop, move, remove }}>
      {children}
    </ProjectCtx.Provider>
  );
}
