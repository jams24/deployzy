package api

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Upload deploys hand us a user-built tarball that the deploy engine later
// extracts AS ROOT on the API host or a worker. Nothing from the client is
// trusted: every upload is streamed through sanitizeUploadArchive, which
// rewrites it into a fresh tar.gz containing only plain files and folders with
// safe relative paths and fixed modes/owners, within size/count limits. The
// engine only ever sees that rewritten archive.

// Compressed request-body caps. api.deployzy.com sits behind Cloudflare, which
// rejects bodies over 100 MB with its own 413 page, so the paid cap stays
// under that. Keep in sync with UPLOAD_LIMITS in web/src/lib/upload.ts.
const (
	uploadMaxBytesFree = 50 << 20 // 50 MB
	uploadMaxBytesPaid = 95 << 20 // 95 MB
)

// uploadLimits bound what an archive may expand to (zip-bomb / disk guard).
type uploadLimits struct {
	MaxTotal   int64 // sum of file sizes once extracted
	MaxFile    int64 // any single file
	MaxFiles   int   // number of files
	MaxDepth   int   // path segments
	MaxPathLen int
}

var defaultUploadLimits = uploadLimits{
	MaxTotal:   600 << 20, // 600 MB extracted
	MaxFile:    200 << 20,
	MaxFiles:   25000,
	MaxDepth:   40,
	MaxPathLen: 1024,
}

type uploadStats struct {
	Files   int   `json:"files"`
	Bytes   int64 `json:"bytes"`
	Skipped int   `json:"skipped"` // symlinks, devices, etc. dropped
}

// errUnsafeUpload is returned for archives that are rejected outright; its
// message is safe to show the user.
type errUnsafeUpload struct{ msg string }

func (e errUnsafeUpload) Error() string { return e.msg }

func unsafeUpload(format string, a ...any) error { return errUnsafeUpload{fmt.Sprintf(format, a...)} }

// cleanUploadPath normalises one member name, returning "" for entries that
// are just the archive root. Absolute paths, ".." escapes, NULs and control
// characters are rejected.
func cleanUploadPath(name string, lim uploadLimits) (string, error) {
	if strings.ContainsAny(name, "\x00\\") {
		return "", unsafeUpload("invalid file name %q", truncateName(name))
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", unsafeUpload("invalid file name %q", truncateName(name))
		}
	}
	if strings.HasPrefix(name, "/") {
		return "", unsafeUpload("absolute path not allowed: %q", truncateName(name))
	}
	p := path.Clean(name)
	if p == "." {
		return "", nil
	}
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", unsafeUpload("path escapes the project folder: %q", truncateName(name))
	}
	if len(p) > lim.MaxPathLen {
		return "", unsafeUpload("path too long: %q", truncateName(name))
	}
	if strings.Count(p, "/")+1 > lim.MaxDepth {
		return "", unsafeUpload("folders nested too deeply: %q", truncateName(name))
	}
	return p, nil
}

func truncateName(s string) string {
	if len(s) > 80 {
		return s[:80] + "…"
	}
	return s
}

// sanitizeUploadArchive reads a tar or tar.gz from src and writes a normalised
// tar.gz to dst. Only regular files and directories survive; symlinks, hard
// links, devices and FIFOs are dropped (counted in Skipped). Files get mode
// 0644 (0755 if any exec bit was set), dirs 0755, owner 0:0, no setuid.
func sanitizeUploadArchive(src io.Reader, dst io.Writer, lim uploadLimits) (uploadStats, error) {
	var st uploadStats
	br := bufio.NewReader(src)
	var r io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return st, unsafeUpload("upload is not a valid gzip archive")
		}
		gz.Multistream(false)
		defer gz.Close()
		r = gz
	}
	tr := tar.NewReader(r)

	gzw, _ := gzip.NewWriterLevel(dst, gzip.BestSpeed)
	tw := tar.NewWriter(gzw)
	seen := make(map[string]bool)
	now := time.Now()

	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return st, unsafeUpload("upload is not a valid tar archive")
		}
		name, err := cleanUploadPath(h.Name, lim)
		if err != nil {
			return st, err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if name == "" || seen[name+"/"] {
				continue
			}
			seen[name+"/"] = true
			if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0o755, ModTime: now, Format: tar.FormatPAX}); err != nil {
				return st, err
			}
		case tar.TypeReg, tar.TypeRegA:
			if name == "" {
				continue
			}
			if seen[name] {
				return st, unsafeUpload("duplicate file in upload: %q", truncateName(name))
			}
			seen[name] = true
			if h.Size < 0 || h.Size > lim.MaxFile {
				return st, unsafeUpload("%s is larger than %d MB", truncateName(name), lim.MaxFile>>20)
			}
			st.Files++
			st.Bytes += h.Size
			if st.Files > lim.MaxFiles {
				return st, unsafeUpload("too many files (limit %d) — leave out build output and dependencies", lim.MaxFiles)
			}
			if st.Bytes > lim.MaxTotal {
				return st, unsafeUpload("project is larger than %d MB once unpacked — leave out build output and dependencies", lim.MaxTotal>>20)
			}
			mode := int64(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Size: h.Size, Mode: mode, ModTime: now, Format: tar.FormatPAX}); err != nil {
				return st, err
			}
			// CopyN: the tar reader already refuses to read past h.Size, but
			// being explicit keeps the limit tied to what we checked above.
			if _, err := io.CopyN(tw, tr, h.Size); err != nil {
				return st, unsafeUpload("upload is truncated or corrupt")
			}
		case tar.TypeXGlobalHeader, tar.TypeXHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue // metadata records; the reader already applied them
		default:
			// Symlinks, hard links, devices, FIFOs: never extracted. A symlink
			// pointing at /etc or the host's secrets is the classic way to make
			// a root-run `tar x` or a later file read escape the build folder.
			st.Skipped++
		}
	}
	if st.Files == 0 {
		return st, unsafeUpload("upload contains no files")
	}
	if err := tw.Close(); err != nil {
		return st, err
	}
	return st, gzw.Close()
}

// diskFreeBytes reports free space for unprivileged users on the filesystem
// holding dir (0 if it can't tell, which callers treat as "don't block").
func diskFreeBytes(dir string) uint64 {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0
	}
	return uint64(s.Bavail) * uint64(s.Bsize)
}

// One upload at a time per user: each can stage ~95 MB + a rewritten copy,
// so parallel uploads from one account are the easiest way to fill the disk.
var activeUploads sync.Map // userID → struct{}

func beginUpload(userID string) (done func(), ok bool) {
	if _, loaded := activeUploads.LoadOrStore(userID, struct{}{}); loaded {
		return nil, false
	}
	return func() { activeUploads.Delete(userID) }, true
}
