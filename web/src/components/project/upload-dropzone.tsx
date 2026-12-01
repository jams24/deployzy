"use client";

// Drop zone for upload deploys: a folder, loose files or a .zip. Reads and
// checks the selection in the browser (caps, ignored folders, .env files) and
// hands the parent a PreparedUpload. Sending lives in lib/upload.ts.

import { useRef, useState } from "react";
import {
  ArrowCounterClockwiseIcon, CheckIcon, CircleNotchIcon, FileZipIcon, FolderOpenIcon,
  FolderSimpleIcon, KeyIcon, UploadSimpleIcon, WarningIcon,
} from "@phosphor-icons/react";
import { cn } from "@/lib/utils";
import {
  compressedCap, fmtBytes, friendlyUploadError, pickedFromDrop, pickedFromInput, prepareUpload,
  type PreparedUpload,
} from "@/lib/upload";

type Picked = Awaited<ReturnType<typeof pickedFromInput>>;

const FRAMEWORK_LABEL: Record<string, string> = {
  docker: "Dockerfile", node: "Node.js", python: "Python", static: "Static site",
};

export function UploadDropzone({ plan, prepared, onChange, onMoveEnv, disabled }: {
  plan?: string | null;
  prepared: PreparedUpload | null;
  onChange: (p: PreparedUpload | null) => void;
  /** Called with KEY=value text when the user moves .env files into env vars. */
  onMoveEnv?: (envText: string) => void;
  disabled?: boolean;
}) {
  const folderRef = useRef<HTMLInputElement>(null);
  const filesRef = useRef<HTMLInputElement>(null);
  const picked = useRef<Picked | null>(null);
  const [dragging, setDragging] = useState(false);
  const [reading, setReading] = useState(false);
  const [error, setError] = useState("");
  const [envMoved, setEnvMoved] = useState(false);
  const cap = compressedCap(plan);

  async function load(get: () => Promise<Picked>) {
    setError(""); setReading(true); setEnvMoved(false);
    try {
      const p = await get();
      const prep = await prepareUpload(p);
      picked.current = p;
      onChange(prep);
    } catch (e) {
      setError(friendlyUploadError(e, "Couldn't read those files."));
    } finally {
      setReading(false);
    }
  }

  function open(ref: React.RefObject<HTMLInputElement | null>) {
    if (disabled || reading) return;
    if (ref.current) ref.current.value = ""; // so picking the same folder fires change
    ref.current?.click();
  }

  async function moveEnv() {
    if (!picked.current || !prepared) return;
    setReading(true);
    try {
      const prep = await prepareUpload(picked.current, { excludeEnv: true });
      onMoveEnv?.(prepared.envText);
      setEnvMoved(true);
      onChange(prep);
    } catch (e) {
      setError(friendlyUploadError(e));
    } finally {
      setReading(false);
    }
  }

  const inputs = (
    <>
      {/* @ts-expect-error non-standard but universally supported folder picker */}
      <input ref={folderRef} type="file" webkitdirectory="" directory="" multiple className="hidden"
        onChange={(e) => { const f = e.target.files; if (f?.length) load(() => pickedFromInput(f)); }} />
      <input ref={filesRef} type="file" multiple className="hidden"
        onChange={(e) => { const f = e.target.files; if (f?.length) load(() => pickedFromInput(f)); }} />
    </>
  );

  return (
    <div className="overflow-hidden rounded-[18px] border border-border bg-card">
      {inputs}
      <div className="p-2.5 sm:p-3">
        <div
          onDragOver={(e) => { e.preventDefault(); if (!disabled) setDragging(true); }}
          onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setDragging(false); }}
          onDrop={(e) => { e.preventDefault(); setDragging(false); if (!disabled && !reading) { const dt = e.dataTransfer; load(() => pickedFromDrop(dt)); } }}
          className={cn(
            "relative flex min-h-[248px] flex-col items-center justify-center rounded-[14px] border border-dashed px-5 py-8 text-center transition-colors",
            dragging ? "border-brand bg-brand/[0.06]" : "border-border",
            prepared && !dragging && "items-stretch text-left",
          )}
        >
          {reading ? (
            <div className="flex flex-col items-center gap-3 text-sm text-muted-foreground">
              <CircleNotchIcon className="h-6 w-6 animate-spin text-brand" />
              Reading files…
            </div>
          ) : prepared && !dragging ? (
            <Summary prepared={prepared} envMoved={envMoved} onMoveEnv={onMoveEnv ? moveEnv : undefined}
              onReplace={() => open(folderRef)} onClear={() => { picked.current = null; onChange(null); }} disabled={disabled} />
          ) : (
            <>
              <div className="relative mb-5 h-16 w-16">
                <div className="absolute inset-0 translate-x-1.5 -translate-y-1.5 rotate-6 rounded-[14px] border border-border bg-muted/60" />
                <div className="absolute inset-0 flex items-center justify-center rounded-[14px] border border-border bg-background shadow-sm">
                  <UploadSimpleIcon className={cn("h-6 w-6", dragging ? "text-brand" : "text-muted-foreground")} />
                </div>
              </div>
              <p className="text-[15px] font-medium">
                {dragging ? "Drop to upload" : <>Drag &amp; drop a folder or ZIP, or{" "}
                  <button type="button" onClick={() => open(filesRef)} className="text-brand underline decoration-brand/40 underline-offset-4 hover:decoration-brand">browse</button></>}
              </p>
              <p className="mt-1 text-xs text-muted-foreground">node_modules, .git and build output are skipped automatically</p>
              <button type="button" onClick={() => open(folderRef)} disabled={disabled}
                className="mt-4 inline-flex h-9 items-center gap-2 rounded-full border border-border bg-background px-4 text-sm font-medium transition-colors hover:bg-muted disabled:opacity-50">
                <FolderOpenIcon className="h-4 w-4" /> Select folder
              </button>
            </>
          )}
        </div>

        {!prepared && !reading && (
          <div className="mt-2.5 flex items-center gap-3 rounded-[12px] bg-muted/50 px-3 py-3 sm:px-4">
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px] border border-border bg-background">
              <FileZipIcon className="h-4 w-4 text-muted-foreground" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="text-sm font-medium">Static site or a ZIP?</div>
              <div className="text-xs text-muted-foreground">HTML, CSS, JS and assets deploy with no build step.</div>
            </div>
            <button type="button" onClick={() => open(filesRef)} disabled={disabled}
              className="h-8 shrink-0 rounded-[9px] border border-border bg-background px-3 text-[13px] font-medium transition-colors hover:bg-muted disabled:opacity-50">
              Choose files
            </button>
          </div>
        )}

        {error && (
          <div role="alert" className="mt-2.5 flex items-start gap-2 rounded-[12px] border border-red-500/25 bg-red-500/[0.06] px-3 py-2.5 text-xs text-red-700 dark:text-red-300">
            <WarningIcon className="mt-px h-3.5 w-3.5 shrink-0" weight="fill" /> {error}
          </div>
        )}
      </div>

      <div className="flex flex-col gap-2 border-t border-border px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
        <span className="shrink-0 whitespace-nowrap text-[13px] font-medium">Upload tips</span>
        <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
          {[`${cap >> 20} MB max compressed`, "Folder, files or ZIP", "Dockerfile, package.json or index.html at the top"].map((t) => (
            <li key={t} className="inline-flex items-center gap-1.5"><CheckIcon className="h-3 w-3 text-[var(--dz-live)]" weight="bold" />{t}</li>
          ))}
        </ul>
      </div>
    </div>
  );
}

function Summary({ prepared: p, envMoved, onMoveEnv, onReplace, onClear, disabled }: {
  prepared: PreparedUpload; envMoved: boolean; onMoveEnv?: () => void;
  onReplace: () => void; onClear: () => void; disabled?: boolean;
}) {
  return (
    <div className="w-full space-y-3">
      <div className="flex items-start gap-3">
        <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-[12px] bg-brand/10 text-brand">
          <FolderSimpleIcon className="h-5 w-5" weight="duotone" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="truncate text-[15px] font-medium">{p.rootName || "Your project"}</div>
          <div className="mt-0.5 text-xs text-muted-foreground">
            {p.files.length.toLocaleString()} file{p.files.length === 1 ? "" : "s"} · {fmtBytes(p.bytes)}
          </div>
        </div>
        <span className="shrink-0 rounded-full border border-border px-2.5 py-1 text-[11px] font-medium">
          {FRAMEWORK_LABEL[p.framework] || p.framework}
        </span>
      </div>

      <ul className="space-y-1.5 text-xs">
        {p.hasDockerfile ? (
          <Line ok>Dockerfile found — we&rsquo;ll build with it.</Line>
        ) : p.hasEntry ? (
          <Line ok>No Dockerfile — we&rsquo;ll build it as a {FRAMEWORK_LABEL[p.framework] || p.framework} app.</Line>
        ) : (
          <Line warn>No Dockerfile, package.json, requirements.txt or index.html at the top level. Make sure you picked the project folder itself.</Line>
        )}
        {p.ignored.count > 0 && (
          <Line ok>Skipped {p.ignored.count.toLocaleString()} file{p.ignored.count === 1 ? "" : "s"}{p.ignored.dirs.length ? ` in ${p.ignored.dirs.join(", ")}` : ""}.</Line>
        )}
        {envMoved ? (
          <Line ok>.env left out — its values were added to Environment variables below.</Line>
        ) : p.envFiles.length > 0 && (
          <li className="flex items-start gap-2 rounded-[10px] border border-amber-500/25 bg-amber-500/[0.06] px-2.5 py-2 text-amber-800 dark:text-amber-200">
            <KeyIcon className="mt-px h-3.5 w-3.5 shrink-0" weight="fill" />
            <span className="flex-1">
              {p.envFiles.slice(0, 3).join(", ")}{p.envFiles.length > 3 ? "…" : ""} will be uploaded with your code.
              {onMoveEnv && <> Secrets are safer as environment variables.{" "}
                <button type="button" onClick={onMoveEnv} disabled={disabled} className="font-medium underline underline-offset-2">Move to env vars</button></>}
            </span>
          </li>
        )}
      </ul>

      <div className="flex gap-2 pt-1">
        <button type="button" onClick={onReplace} disabled={disabled}
          className="inline-flex h-8 items-center gap-1.5 rounded-[9px] border border-border bg-background px-3 text-[13px] font-medium hover:bg-muted disabled:opacity-50">
          <ArrowCounterClockwiseIcon className="h-3.5 w-3.5" /> Choose another
        </button>
        <button type="button" onClick={onClear} disabled={disabled}
          className="h-8 rounded-[9px] px-3 text-[13px] text-muted-foreground hover:text-foreground disabled:opacity-50">
          Clear
        </button>
      </div>
    </div>
  );
}

function Line({ ok, warn, children }: { ok?: boolean; warn?: boolean; children: React.ReactNode }) {
  return (
    <li className={cn("flex items-start gap-2", warn ? "text-amber-700 dark:text-amber-300" : "text-muted-foreground")}>
      {warn ? <WarningIcon className="mt-px h-3.5 w-3.5 shrink-0" weight="fill" />
        : ok ? <CheckIcon className="mt-px h-3.5 w-3.5 shrink-0 text-[var(--dz-live)]" weight="bold" /> : null}
      <span>{children}</span>
    </li>
  );
}
