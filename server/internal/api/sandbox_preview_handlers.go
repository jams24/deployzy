package api

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/billing"
	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/deploy"
)

// Sandbox → preview URLs + "Deploy this sandbox".

// withPreview fills the sandbox's preview URL template, minting its random
// preview token on first use.
func (s *Server) withPreview(ctx context.Context, sb *db.Sandbox) {
	if sb == nil || s.deployer == nil || sb.Trial {
		return // trial sandboxes get no public preview links (phishing surface)
	}
	if sb.PreviewToken == "" {
		tok, err := s.db.EnsureSandboxPreviewToken(ctx, sb.ID, randomToken(12))
		if err != nil {
			return
		}
		sb.PreviewToken = tok
	}
	sb.PreviewURL = "https://" + s.deployer.SandboxPreviewHost(sb.PreviewToken)
}

// randomToken: lowercase base36, DNS-label safe, ~62 bits for n=12.
func randomToken(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// handleSandboxPorts lists ports the sandbox is serving on (for preview links)
// and ports bound only to localhost (which a preview can't reach).
func (s *Server) handleSandboxPorts(w http.ResponseWriter, r *http.Request) {
	sb := s.sandboxOwnedByCaller(w, r)
	if sb == nil {
		return
	}
	if sb.Status != "running" || s.deployer == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ports": []int{}, "loopback": []int{}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	ports, err := s.deployer.SandboxListeningPorts(ctx, sb)
	if err != nil {
		ports = []int{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ports": ports, "loopback": s.deployer.SandboxLoopbackPorts(ctx, sb)})
}

// Folders that never belong in a deploy (rebuilt from manifests at build time).
var sandboxDeploySkip = map[string]bool{
	"node_modules": true, ".git": true, "__pycache__": true, ".venv": true, "venv": true,
	".cache": true, ".npm": true, ".home": true, ".pytest_cache": true, ".mypy_cache": true, ".turbo": true,
}

func skipSandboxPath(name string) bool {
	name = strings.TrimPrefix(name, "./")
	for _, seg := range strings.Split(name, "/") {
		if sandboxDeploySkip[seg] {
			return true
		}
	}
	// .next/cache can be huge; the build output itself is rebuilt anyway.
	return strings.HasPrefix(name, ".next/cache") || strings.Contains(name, "/.next/cache")
}

// filterSandboxTar copies a tar stream, dropping dependency/cache folders.
func filterSandboxTar(src io.Reader, dst io.Writer) (kept int, err error) {
	tr := tar.NewReader(src)
	tw := tar.NewWriter(dst)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return kept, err
		}
		if skipSandboxPath(hdr.Name) {
			continue
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return kept, err
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := io.Copy(tw, tr); err != nil {
				return kept, err
			}
			kept++
		}
	}
	return kept, tw.Close()
}

// handleDeploySandbox packs the sandbox's /workspace and deploys it as a
// project through the same sanitised upload path as `deployzy deploy ./dir`.
// The first deploy creates a project and links it; later deploys update it
// (unless "new": true).
func (s *Server) handleDeploySandbox(w http.ResponseWriter, r *http.Request) {
	sb := s.sandboxOwnedByCaller(w, r)
	if sb == nil {
		return
	}
	u := auth.GetUser(r)
	if sb.UserID != u.ID {
		writeError(w, http.StatusForbidden, "only the sandbox owner can deploy it")
		return
	}
	var req struct {
		Name string `json:"name"`
		New  bool   `json:"new"`
	}
	_ = decodeJSON(r, &req)
	if s.deployer == nil {
		writeError(w, http.StatusServiceUnavailable, "deploy engine unavailable")
		return
	}
	ctx := r.Context()

	// Update the linked project if it still exists and is ours.
	var project *db.Project
	if !req.New && sb.DeployedProjectID != "" {
		if p, _ := s.db.GetProject(ctx, sb.DeployedProjectID); p != nil && p.UserID == u.ID {
			project = p
		}
	}
	if project == nil {
		if err := billing.EnsureCanCreate(ctx, s.db, u, billing.DimProject); err != nil {
			writeError(w, http.StatusPaymentRequired, err.Error())
			return
		}
	}

	// 1) Export → filter → sanitise into a clean tar.gz.
	const stageDir = "/tmp/serverme-uploads"
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to stage files")
		return
	}
	clean, err := os.CreateTemp(stageDir, "sbx-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to stage files")
		return
	}
	cleanName := clean.Name()
	committed := false
	defer func() {
		if !committed {
			os.Remove(cleanName)
		}
	}()

	exportCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	rawR, rawW := io.Pipe()
	go func() { rawW.CloseWithError(s.deployer.ExportSandboxWorkspace(exportCtx, sb, rawW)) }()
	filtR, filtW := io.Pipe()
	go func() {
		_, ferr := filterSandboxTar(rawR, filtW)
		rawR.CloseWithError(ferr) // stop the exporter if filtering failed
		filtW.CloseWithError(ferr)
	}()
	stats, err := sanitizeUploadArchive(filtR, clean, defaultUploadLimits)
	filtR.CloseWithError(err)
	if cerr := clean.Close(); err == nil && cerr != nil {
		err = cerr
	}
	if err != nil {
		var bad errUnsafeUpload
		switch {
		case errors.Is(err, deploy.ErrWorkspaceGone):
			writeError(w, http.StatusConflict, deploy.ErrWorkspaceGone.Error())
		case errors.As(err, &bad):
			writeError(w, http.StatusBadRequest, "Can't deploy this workspace: "+bad.msg)
		default:
			s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("sandbox export failed")
			msg := err.Error()
			if strings.Contains(msg, deploy.ErrWorkspaceGone.Error()) {
				writeError(w, http.StatusConflict, deploy.ErrWorkspaceGone.Error())
				return
			}
			writeError(w, http.StatusBadGateway, "Couldn't read the sandbox's /workspace. Is it running?")
		}
		return
	}
	if stats.Files == 0 {
		writeError(w, http.StatusBadRequest, "/workspace is empty — put your app's files there (it's the folder your shell opens in), then deploy.")
		return
	}
	if fi, err := os.Stat(cleanName); err == nil && fi.Size() > uploadMaxBytesPaid {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Your /workspace is %d MB compressed; the limit is %d MB. Remove large media or build output.", fi.Size()>>20, uploadMaxBytesPaid>>20))
		return
	}

	// 2) Create (or reuse) the project.
	created := false
	if project == nil {
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = sb.Name
		}
		sub := s.uniqueSubdomain(ctx, name, u.ID)
		p, err := s.db.CreateProject(ctx, u.ID, sub, sub, "")
		if err != nil || p == nil {
			writeError(w, http.StatusInternalServerError, "couldn't create the project")
			return
		}
		project, created = p, true
		s.db.ReserveSubdomainAuto(ctx, u.ID, sub)
		_ = s.db.SetSandboxDeployedProject(ctx, sb.ID, p.ID)
	}

	// 3) Swap in the build context and deploy.
	tarPath := fmt.Sprintf("%s/%s.tar.gz", stageDir, project.ID)
	if err := os.Rename(cleanName, tarPath); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to stage files")
		return
	}
	committed = true
	if err := s.db.SetProjectSource(ctx, project.ID, "upload", ""); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to set deploy source")
		return
	}
	project.DeploySource = "upload"
	go func(p *db.Project) {
		if err := s.deployer.Deploy(context.Background(), p); err != nil {
			s.log.Warn().Err(err).Str("project", p.ID).Str("sandbox", sb.ID).Msg("sandbox deploy failed")
		}
	}(project)

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status": "deploying", "created": created,
		"project_id": project.ID, "subdomain": project.Subdomain,
		"url":   fmt.Sprintf("https://%s.%s", project.Subdomain, s.deployer.AppDomain),
		"files": stats.Files, "skipped": stats.Skipped,
	})
}
