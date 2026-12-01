// Shared upload-deploy plumbing for the New Project "Upload" step and the
// Re-upload button: turn a dropped/picked folder, loose files or a .zip into
// a clean file list, enforce the caps, tar+gzip it, and POST it with real
// progress. The server re-validates everything (server/internal/api/
// upload_safety.go); these checks exist to fail fast with a clear message.

import { detectFrameworkFromFiles, makeTarGz, shouldIgnore, type TarFile } from "./tar";

// Keep in sync with uploadMaxBytes* / defaultUploadLimits on the server.
export const UPLOAD_LIMITS = {
  compressedFree: 50 * 1024 * 1024,
  compressedPaid: 95 * 1024 * 1024, // Cloudflare rejects bodies over 100 MB
  unpacked: 600 * 1024 * 1024,
  maxFile: 200 * 1024 * 1024,
  maxFiles: 25000,
};

export function compressedCap(plan?: string | null): number {
  return !plan || plan === "free" ? UPLOAD_LIMITS.compressedFree : UPLOAD_LIMITS.compressedPaid;
}

export const fmtBytes = (b: number) =>
  b < 1024 ? `${b} B` : b < 1048576 ? `${(b / 1024).toFixed(0)} KB` : `${(b / 1048576).toFixed(1)} MB`;

/** A file before it is read: path relative to the project root. */
interface Picked {
  path: string;
  size: number;
  read: () => Promise<Uint8Array>;
}

export interface PreparedUpload {
  files: TarFile[];
  bytes: number;
  rootName: string;            // folder/zip name, used to guess a project name
  framework: string;
  hasDockerfile: boolean;
  hasEntry: boolean;           // Dockerfile / package.json / … at the top level
  ignored: { count: number; dirs: string[] }; // node_modules, .git, …
  envFiles: string[];          // .env-style files that are in the upload
  envText: string;             // KEY=value lines from those files (top level first)
}

const ENTRY_FILES = ["Dockerfile", "package.json", "requirements.txt", "pyproject.toml", "go.mod", "index.html", "Gemfile", "composer.json", "Cargo.toml", "pom.xml", "build.gradle"];
const ENV_RE = /^\.env(\.(?!example$|sample$|template$|dist$)[\w.-]+)?$/;

export const isEnvFile = (path: string) => ENV_RE.test(path.split("/").pop() || "");

class UploadError extends Error {}

// ── Path hygiene ────────────────────────────────────────────────────────────
function cleanPath(raw: string): string | null {
  const parts: string[] = [];
  for (const seg of raw.replace(/\\/g, "/").split("/")) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") return null; // never let a path climb out of the project
    if (/[\x00-\x1f\x7f]/.test(seg)) return null;
    parts.push(seg);
  }
  return parts.length ? parts.join("/") : null;
}

// ── ZIP reading (stored + deflate, no dependency) ───────────────────────────
async function inflateRaw(data: Uint8Array, expected: number): Promise<Uint8Array> {
  const stream = new Blob([data as BlobPart]).stream().pipeThrough(new DecompressionStream("deflate-raw"));
  const reader = stream.getReader();
  const out = new Uint8Array(expected);
  let off = 0;
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    // Never trust the declared size: stop a zip bomb as soon as it overflows.
    if (off + value.length > expected) { await reader.cancel(); throw new UploadError("The ZIP file is corrupt (a file is bigger than it claims)."); }
    out.set(value, off); off += value.length;
  }
  return off === expected ? out : out.subarray(0, off);
}

async function readZip(file: File): Promise<Picked[]> {
  if (typeof DecompressionStream !== "function") throw new UploadError("This browser can't open ZIP files — drop the folder instead.");
  const buf = new Uint8Array(await file.arrayBuffer());
  const dv = new DataView(buf.buffer, buf.byteOffset, buf.byteLength);
  let eocd = -1;
  for (let i = buf.length - 22; i >= Math.max(0, buf.length - 65557); i--) {
    if (dv.getUint32(i, true) === 0x06054b50) { eocd = i; break; }
  }
  if (eocd < 0) throw new UploadError(`${file.name} isn't a valid ZIP file.`);
  const count = dv.getUint16(eocd + 10, true);
  let p = dv.getUint32(eocd + 16, true);
  if (count === 0xffff || p === 0xffffffff) throw new UploadError("That ZIP is too large (ZIP64). Zip a smaller folder or drop the folder itself.");
  const dec = new TextDecoder();
  const out: Picked[] = [];
  let declared = 0;
  for (let n = 0; n < count; n++) {
    if (p + 46 > buf.length || dv.getUint32(p, true) !== 0x02014b50) throw new UploadError(`${file.name} is corrupt.`);
    const flags = dv.getUint16(p + 8, true);
    const method = dv.getUint16(p + 10, true);
    const csize = dv.getUint32(p + 20, true);
    const usize = dv.getUint32(p + 24, true);
    const nlen = dv.getUint16(p + 28, true), elen = dv.getUint16(p + 30, true), clen = dv.getUint16(p + 32, true);
    const unixMode = dv.getUint32(p + 38, true) >>> 16;
    const lho = dv.getUint32(p + 42, true);
    const name = dec.decode(buf.subarray(p + 46, p + 46 + nlen));
    p += 46 + nlen + elen + clen;
    if (name.endsWith("/") || name.startsWith("__MACOSX/")) continue;
    if ((unixMode & 0o170000) === 0o120000) continue; // symlink: never followed
    if (flags & 1) throw new UploadError("Password-protected ZIPs aren't supported.");
    if (method !== 0 && method !== 8) throw new UploadError(`${name} uses a ZIP compression method we can't read. Re-zip with standard settings.`);
    if (usize > UPLOAD_LIMITS.maxFile) throw new UploadError(`${name} is larger than ${UPLOAD_LIMITS.maxFile >> 20} MB.`);
    declared += usize;
    if (declared > UPLOAD_LIMITS.unpacked) throw new UploadError(`The ZIP unpacks to more than ${UPLOAD_LIMITS.unpacked >> 20} MB.`);
    if (lho + 30 > buf.length || dv.getUint32(lho, true) !== 0x04034b50) throw new UploadError(`${file.name} is corrupt.`);
    const start = lho + 30 + dv.getUint16(lho + 26, true) + dv.getUint16(lho + 28, true);
    const comp = buf.subarray(start, start + csize);
    out.push({
      path: name, size: usize,
      read: () => (method === 0 ? Promise.resolve(comp.slice()) : inflateRaw(comp, usize)),
    });
  }
  return out;
}

// ── Collecting from inputs / drag-and-drop ─────────────────────────────────
const relPath = (f: File) => (f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name;
const fromFile = (f: File, path = relPath(f)): Picked => ({ path, size: f.size, read: async () => new Uint8Array(await f.arrayBuffer()) });

/** Files from an <input type=file> (folder picker or multi-file picker). */
export async function pickedFromInput(list: FileList | File[]): Promise<{ items: Picked[]; rootHint: string }> {
  const files = Array.from(list);
  if (files.length === 1 && /\.zip$/i.test(files[0].name)) {
    return { items: await readZip(files[0]), rootHint: files[0].name.replace(/\.zip$/i, "") };
  }
  return { items: files.map((f) => fromFile(f)), rootHint: relPath(files[0] || ({} as File))?.split("/")[0] || "" };
}

/** Files from a drop: folders are walked, a single .zip is opened. */
export async function pickedFromDrop(dt: DataTransfer): Promise<{ items: Picked[]; rootHint: string }> {
  const entries = Array.from(dt.items).map((it) => it.webkitGetAsEntry?.()).filter(Boolean) as FileSystemEntry[];
  if (entries.length === 0) return pickedFromInput(Array.from(dt.files));
  if (entries.length === 1 && entries[0].isFile && /\.zip$/i.test(entries[0].name)) {
    const f = await new Promise<File>((res, rej) => (entries[0] as FileSystemFileEntry).file(res, rej));
    return { items: await readZip(f), rootHint: f.name.replace(/\.zip$/i, "") };
  }
  const items: Picked[] = [];
  const walk = async (entry: FileSystemEntry, prefix: string): Promise<void> => {
    if (items.length > UPLOAD_LIMITS.maxFiles * 4) throw new UploadError("That folder has far too many files. Drop the project folder, not a parent folder.");
    if (entry.isFile) {
      const f = await new Promise<File>((res, rej) => (entry as FileSystemFileEntry).file(res, rej));
      items.push(fromFile(f, prefix + entry.name));
    } else if (entry.isDirectory) {
      const path = prefix + entry.name + "/";
      if (shouldIgnore(path)) return; // don't even walk node_modules
      const reader = (entry as FileSystemDirectoryEntry).createReader();
      const all: FileSystemEntry[] = await new Promise((res, rej) => {
        const acc: FileSystemEntry[] = [];
        const read = () => reader.readEntries((batch) => { if (!batch.length) res(acc); else { acc.push(...batch); read(); } }, rej);
        read();
      });
      for (const child of all) await walk(child, path);
    }
  };
  for (const e of entries) await walk(e, "");
  return { items, rootHint: entries.length === 1 && entries[0].isDirectory ? entries[0].name : "" };
}

// ── Preparing ──────────────────────────────────────────────────────────────
export async function prepareUpload(
  picked: { items: Picked[]; rootHint: string },
  opts: { excludeEnv?: boolean } = {},
): Promise<PreparedUpload> {
  let items = picked.items
    .map((it) => ({ ...it, path: cleanPath(it.path) }))
    .filter((it): it is Picked => it.path !== null);
  if (!items.length) throw new UploadError("Nothing to upload — that selection was empty.");

  // Strip one shared top-level folder so the archive root is the project root.
  let rootName = picked.rootHint;
  const first = items[0].path.split("/")[0];
  if (items.every((it) => it.path.includes("/") && it.path.split("/")[0] === first)) {
    rootName = rootName || first;
    items = items.map((it) => ({ ...it, path: it.path.slice(first.length + 1) }));
  }

  const ignoredDirs = new Set<string>();
  let ignoredCount = 0;
  const kept: Picked[] = [];
  const envFiles: string[] = [];
  for (const it of items) {
    if (shouldIgnore(it.path)) {
      ignoredCount++;
      const seg = it.path.split("/").find((s) => shouldIgnore(s + "/"));
      if (seg) ignoredDirs.add(seg);
      continue;
    }
    if (isEnvFile(it.path)) envFiles.push(it.path);
    kept.push(it);
  }
  if (!kept.length) throw new UploadError("Everything in that folder is ignored (node_modules, .git, build output…). Pick the project folder itself.");
  if (kept.length > UPLOAD_LIMITS.maxFiles) throw new UploadError(`Too many files (${kept.length.toLocaleString()}; limit ${UPLOAD_LIMITS.maxFiles.toLocaleString()}). Leave out dependencies and build output.`);
  let bytes = 0;
  for (const it of kept) {
    if (it.size > UPLOAD_LIMITS.maxFile) throw new UploadError(`${it.path} is ${fmtBytes(it.size)} — files over ${UPLOAD_LIMITS.maxFile >> 20} MB can't be uploaded.`);
    bytes += it.size;
  }
  if (bytes > UPLOAD_LIMITS.unpacked) throw new UploadError(`Project is ${fmtBytes(bytes)} after ignoring dependencies — the limit is ${UPLOAD_LIMITS.unpacked >> 20} MB. Leave out large media or build output.`);

  // Read the bytes (zip entries inflate here).
  const files: TarFile[] = [];
  const dec = new TextDecoder();
  const envTop: string[] = [], envNested: string[] = [];
  for (const it of kept.sort((a, b) => a.path.localeCompare(b.path))) {
    const data = await it.read();
    if (isEnvFile(it.path)) {
      // Top-level .env files first; nested ones (monorepos) after.
      const txt = dec.decode(data).trim();
      if (txt) (it.path.includes("/") ? envNested : envTop).push(txt);
      if (opts.excludeEnv) continue;
    }
    files.push({ path: it.path, data });
  }

  const paths = files.map((f) => f.path);
  return {
    files, bytes: files.reduce((n, f) => n + f.data.length, 0), rootName,
    framework: detectFrameworkFromFiles(paths),
    hasDockerfile: paths.includes("Dockerfile"),
    hasEntry: ENTRY_FILES.some((f) => paths.includes(f)),
    ignored: { count: ignoredCount, dirs: [...ignoredDirs].slice(0, 6) },
    envFiles, envText: [...envTop, ...envNested].join("\n"),
  };
}

export function friendlyUploadError(e: unknown, fallback = "Upload failed"): string {
  return e instanceof Error && e.message ? e.message : fallback;
}

// ── Sending ────────────────────────────────────────────────────────────────
export async function packUpload(files: TarFile[], plan?: string | null): Promise<Blob> {
  const blob = await makeTarGz(files);
  const cap = compressedCap(plan);
  if (blob.size > cap) {
    throw new UploadError(
      `Compressed upload is ${fmtBytes(blob.size)}; your plan allows ${cap >> 20} MB.` +
        (cap < UPLOAD_LIMITS.compressedPaid ? " Upgrade for 95 MB, or leave out large files." : " Leave out large media or build output."),
    );
  }
  return blob;
}

/** POST the archive with upload progress (fetch can't report it). */
export function sendUpload(url: string, token: string | null, blob: Blob, onProgress?: (fraction: number) => void): Promise<{ files: number; skipped: number }> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", url);
    if (token) xhr.setRequestHeader("Authorization", `Bearer ${token}`);
    xhr.setRequestHeader("Content-Type", "application/gzip");
    xhr.upload.onprogress = (e) => { if (e.lengthComputable) onProgress?.(e.loaded / e.total); };
    xhr.onload = () => {
      let body: { error?: string; files?: number; skipped?: number } = {};
      try { body = JSON.parse(xhr.responseText); } catch { /* Cloudflare/HTML error page */ }
      if (xhr.status >= 200 && xhr.status < 300) resolve({ files: body.files ?? 0, skipped: body.skipped ?? 0 });
      else if (xhr.status === 413) reject(new UploadError(body.error || "Upload is too large."));
      else reject(new UploadError(body.error || `Upload failed (HTTP ${xhr.status}).`));
    };
    xhr.onerror = () => reject(new UploadError("Network error while uploading — check your connection and try again."));
    xhr.ontimeout = () => reject(new UploadError("Upload timed out."));
    xhr.timeout = 15 * 60 * 1000;
    xhr.send(blob);
  });
}
