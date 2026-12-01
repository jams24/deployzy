"use client";

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  CheckCircleIcon,
  CircleNotchIcon,
  FileTextIcon,
  ImageIcon,
  LifebuoyIcon,
  PaperPlaneRightIcon,
  TrashIcon,
  UploadSimpleIcon,
  XIcon,
} from "@phosphor-icons/react";
import { API, headers } from "@/components/project/project-shared";
import { cn } from "@/lib/utils";

// ─────────────────────────────────────────────────────────────────────────────
// "Report a problem" — a topbar trigger + modal (our take on Brimble's report
// sheet). Message + up to 3 small image/log attachments → POST /api/v1/feedback,
// which stores it, pings every admin's bell and e-mails support. Self-contained:
// drop <ReportProblem /> anywhere; it owns its own open state and portals the
// modal to <body> so it's never trapped by a transformed wrapper.
// ─────────────────────────────────────────────────────────────────────────────

const MAX_FILES = 3;
const MAX_BYTES = 2 * 1024 * 1024; // 2 MB per file

const triggerCls =
  "flex h-9 w-9 items-center justify-center rounded-xl text-muted-foreground transition-colors hover:bg-foreground/[0.05] hover:text-foreground lg:w-auto lg:gap-1.5 lg:px-2.5 lg:text-[13.5px]";

type Att = { name: string; type: string; data: string; size: number };

const OPEN_EVENT = "dz:report-problem";

/** Open the Report-a-problem modal from anywhere (e.g. the account menu). */
export function openReportProblem() {
  window.dispatchEvent(new Event(OPEN_EVENT));
}

export function ReportProblem({ className = "" }: { className?: string }) {
  const [open, setOpen] = useState(false);
  useEffect(() => {
    const onOpen = () => setOpen(true);
    window.addEventListener(OPEN_EVENT, onOpen);
    return () => window.removeEventListener(OPEN_EVENT, onOpen);
  }, []);
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label="Report a problem"
        title="Report a problem"
        className={cn(triggerCls, className)}
      >
        <LifebuoyIcon className="h-[18px] w-[18px] lg:h-4 lg:w-4" />
        <span className="hidden lg:inline">Report</span>
      </button>
      {open && <ReportModal onClose={() => setOpen(false)} />}
    </>
  );
}

function readFile(file: File): Promise<Att> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () =>
      resolve({ name: file.name, type: file.type || "application/octet-stream", data: String(reader.result), size: file.size });
    reader.onerror = () => reject(new Error("read failed"));
    reader.readAsDataURL(file);
  });
}

function ReportModal({ onClose }: { onClose: () => void }) {
  const [msg, setMsg] = useState("");
  const [atts, setAtts] = useState<Att[]>([]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [done, setDone] = useState(false);
  const [drag, setDrag] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") onClose(); };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const addFiles = async (list: FileList | null) => {
    if (!list || list.length === 0) return;
    setErr("");
    const picked: Att[] = [];
    for (const file of Array.from(list)) {
      if (atts.length + picked.length >= MAX_FILES) { setErr(`Up to ${MAX_FILES} files.`); break; }
      const okType = (t: string) => (t.startsWith("image/") && t !== "image/svg+xml") || t === "text/plain";
      if (!okType(file.type)) { setErr("Only images (PNG/JPG/GIF/WebP) or plain-text logs."); continue; }
      if (file.size > MAX_BYTES) { setErr(`“${file.name}” is over 2 MB.`); continue; }
      try { picked.push(await readFile(file)); } catch { setErr("Couldn’t read that file."); }
    }
    if (picked.length) setAtts((prev) => [...prev, ...picked].slice(0, MAX_FILES));
  };

  const submit = async () => {
    const message = msg.trim();
    if (message.length < 2) { setErr("Please describe what went wrong."); return; }
    setBusy(true); setErr("");
    try {
      const res = await fetch(`${API}/api/v1/feedback`, {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({
          message,
          page_url: typeof window !== "undefined" ? window.location.pathname + window.location.search : "",
          attachments: atts.map((a) => ({ name: a.name, type: a.type, data: a.data })),
        }),
      });
      if (res.ok) {
        setDone(true);
        setTimeout(onClose, 1500);
      } else {
        const d = await res.json().catch(() => ({}));
        setErr(d.error || "Could not submit your report.");
      }
    } catch { setErr("Network error — please try again."); }
    setBusy(false);
  };

  // Portal to <body>: the dashboard wrapper animates with a transform, which
  // would make `fixed` relative to it and strand the sheet off-screen.
  return createPortal(
    <div
      className="fixed inset-0 z-[60] flex items-end justify-center bg-black/40 backdrop-blur-sm sm:items-center sm:px-4"
      style={{ animation: "dz-fade .2s ease both" }}
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="report-title"
        className="flex max-h-[92dvh] w-full max-w-lg flex-col rounded-t-[26px] border border-[var(--dz-hairline)] bg-background pb-[env(safe-area-inset-bottom)] shadow-2xl sm:rounded-[26px]"
        style={{ animation: "dz-pop .25s cubic-bezier(.2,.7,.2,1) both" }}
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-start justify-between gap-4 border-b border-[var(--dz-hairline)] px-5 py-4 sm:px-6">
          <div className="flex items-start gap-3">
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-brand/[0.1] text-brand">
              <LifebuoyIcon weight="duotone" className="h-5 w-5" />
            </span>
            <div>
              <h2 id="report-title" className="text-[16px] font-semibold tracking-tight">Report a problem</h2>
              <p className="mt-0.5 text-[13px] text-muted-foreground">
                Tell us what went wrong. Add screenshots or logs if they help us reproduce it.
              </p>
            </div>
          </div>
          <button type="button" onClick={onClose} aria-label="Close" className="-mr-1.5 -mt-1 flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-foreground/[0.05] hover:text-foreground">
            <XIcon className="h-4 w-4" />
          </button>
        </div>

        {done ? (
          <div className="flex flex-col items-center gap-3 px-6 py-12 text-center">
            <CheckCircleIcon weight="fill" className="h-12 w-12 text-[var(--dz-green-strong)] dark:text-brand" />
            <div>
              <p className="text-[15px] font-semibold">Thanks — report sent</p>
              <p className="mt-0.5 text-[13px] text-muted-foreground">Our team will take a look. We may follow up by email.</p>
            </div>
          </div>
        ) : (
          <>
            <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4 sm:px-6">
              <div>
                <label htmlFor="report-msg" className="mb-1.5 block text-[13px] font-medium">What happened?</label>
                <textarea
                  id="report-msg"
                  value={msg}
                  onChange={(e) => setMsg(e.target.value)}
                  autoFocus
                  rows={5}
                  placeholder="Describe the issue and what you were doing when it happened."
                  className="w-full resize-none rounded-xl border border-[var(--dz-hairline)] bg-background/70 px-3.5 py-2.5 text-[14px] outline-none transition-colors placeholder:text-muted-foreground/70 focus:border-foreground/20 dark:bg-white/[0.03]"
                />
              </div>

              <div>
                <p className="mb-1.5 text-[13px] font-medium">
                  Attachments <span className="font-normal text-muted-foreground">(optional, up to {MAX_FILES} files)</span>
                </p>
                {atts.length < MAX_FILES && (
                  <button
                    type="button"
                    onClick={() => fileRef.current?.click()}
                    onDragOver={(e) => { e.preventDefault(); setDrag(true); }}
                    onDragLeave={() => setDrag(false)}
                    onDrop={(e) => { e.preventDefault(); setDrag(false); addFiles(e.dataTransfer.files); }}
                    className={`flex w-full flex-col items-center gap-1 rounded-xl border border-dashed px-4 py-5 text-center transition-colors ${drag ? "border-brand/60 bg-brand/[0.05]" : "border-[var(--dz-hairline)] hover:border-foreground/25 hover:bg-foreground/[0.02]"}`}
                  >
                    <UploadSimpleIcon className="h-5 w-5 text-muted-foreground" />
                    <span className="text-[13.5px] font-medium">Click to upload</span>
                    <span className="text-[12px] text-muted-foreground">Images or log files — up to {MAX_FILES}, 2 MB each</span>
                  </button>
                )}
                <input ref={fileRef} type="file" multiple accept="image/png,image/jpeg,image/gif,image/webp,text/plain,.log,.txt" className="hidden" onChange={(e) => { addFiles(e.target.files); e.target.value = ""; }} />

                {atts.length > 0 && (
                  <ul className="mt-2 space-y-1.5">
                    {atts.map((a, i) => (
                      <li key={i} className="flex items-center gap-2.5 rounded-xl border border-[var(--dz-hairline)] bg-foreground/[0.02] px-3 py-2">
                        {a.type.startsWith("image/")
                          ? <ImageIcon className="h-4 w-4 shrink-0 text-muted-foreground" />
                          : <FileTextIcon className="h-4 w-4 shrink-0 text-muted-foreground" />}
                        <span className="min-w-0 flex-1 truncate text-[13px]">{a.name}</span>
                        <span className="shrink-0 font-mono text-[11px] text-muted-foreground">{(a.size / 1024).toFixed(0)} KB</span>
                        <button type="button" onClick={() => setAtts((p) => p.filter((_, j) => j !== i))} aria-label="Remove" className="shrink-0 text-muted-foreground transition-colors hover:text-red-500">
                          <TrashIcon className="h-3.5 w-3.5" />
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              {err && <p className="text-[13px] text-red-500">{err}</p>}
            </div>

            {/* Footer */}
            <div className="flex items-center justify-end gap-2.5 border-t border-[var(--dz-hairline)] px-5 py-3.5 sm:px-6">
              <button type="button" onClick={onClose} className="rounded-xl border border-[var(--dz-hairline)] px-4 py-2 text-[13.5px] font-medium text-muted-foreground transition-colors hover:border-foreground/25 hover:text-foreground">
                Cancel
              </button>
              <button
                type="button"
                onClick={submit}
                disabled={busy || msg.trim().length < 2}
                className="inline-flex items-center gap-2 rounded-xl bg-foreground px-4 py-2 text-[13.5px] font-semibold text-background transition-opacity hover:opacity-90 disabled:opacity-40"
              >
                {busy ? <CircleNotchIcon className="h-4 w-4 animate-spin" /> : <PaperPlaneRightIcon weight="fill" className="h-3.5 w-3.5" />}
                Send report
              </button>
            </div>
          </>
        )}
      </div>
    </div>,
    document.body,
  );
}
