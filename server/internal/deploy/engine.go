package deploy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/notify"
)

// Engine handles building and deploying projects as Docker containers.
type Engine struct {
	db          *db.DB
	Domain      string
	AppDomain   string // user-facing domain for deployed app URLs (e.g. deployzy.app), isolated from the brand Domain (deployzy.com). Falls back to Domain.
	ServiceHost string // public IP/host for raw TCP services (DB, Redis) — may differ from Domain when domain is behind Cloudflare
	GitHub      *GitHubApp
	// UnsubURL builds a signed one-click unsubscribe link (set by the API
	// layer, which holds the signing key). nil → emails go out without one.
	UnsubURL     func(userID, kind string) string
	emailSvc     notify.Mailer
	log          zerolog.Logger
	deployLocks  sync.Map       // per-project mutex to prevent concurrent deploys
	buildLimiter *buildLimiter  // caps platform-wide concurrent docker builds
	idle         *idleManager   // idle sleep/wake tracker for free-tier apps
	registry     registryConfig // optional registry for a shared, persistent BuildKit cache
}

// registryConfig holds the credentials for the self-hosted Docker registry used
// as a shared, persistent BuildKit cache (so a build-cache eviction or a build
// on a different host no longer forces a cold ~9-min build). Empty URL disables
// it entirely. Read from env so it never lands in the repo.
type registryConfig struct {
	URL  string // e.g. registry.deployzy.com
	User string
	Pass string
}

func (r registryConfig) enabled() bool { return r.URL != "" && r.User != "" && r.Pass != "" }

// NewEngine creates a new deploy engine.
func NewEngine(database *db.DB, domain, appDomain, serviceHost string, github *GitHubApp, emailSvc notify.Mailer, log zerolog.Logger) *Engine {
	if serviceHost == "" {
		serviceHost = domain
	}
	if appDomain == "" {
		appDomain = domain
	}
	return &Engine{
		db:           database,
		Domain:       domain,
		AppDomain:    appDomain,
		ServiceHost:  serviceHost,
		GitHub:       github,
		emailSvc:     emailSvc,
		log:          log.With().Str("component", "deploy").Logger(),
		buildLimiter: newBuildLimiter(settingBuildLimit(database)),
		idle:         newIdleManager(),
		registry: registryConfig{
			URL:  strings.TrimSpace(os.Getenv("REGISTRY_URL")),
			User: strings.TrimSpace(os.Getenv("REGISTRY_USER")),
			Pass: os.Getenv("REGISTRY_PASS"),
		},
	}
}

// Deploy builds and runs a project.
func (e *Engine) Deploy(ctx context.Context, project *db.Project) (retErr error) {
	// Per-project lock: prevent concurrent deploys for the same project
	val, _ := e.deployLocks.LoadOrStore(project.ID, &sync.Mutex{})
	mu := val.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

	// Any deploy that aborts with an error (clone/build/pull/run failure) raises
	// an in-app "Deploy failed" notification for the owner — the unhealthy/crash
	// paths already notify and return nil, so this covers the earlier failures
	// that previously only landed in the deploy log.
	defer func() {
		if retErr != nil && !errors.Is(retErr, ErrProjectLimit) {
			_ = e.db.CreateNotification(context.Background(), project.UserID, "error",
				fmt.Sprintf("Deploy failed — %s", project.Name),
				"The latest deploy didn't finish. Open the deploy logs to see what failed.",
				"/projects/"+project.ID+"/logs")
		}
	}()

	e.logMsg(ctx, project.ID, "Starting deployment...", "deploy")

	// Plan cap on running projects (Admin → Plans → enforce project limits).
	if msg, ok := e.checkProjectLimit(ctx, project); !ok {
		e.logMsg(ctx, project.ID, msg, "error")
		_ = e.db.CreateNotification(context.Background(), project.UserID, "warning",
			fmt.Sprintf("Deploy blocked — %s", project.Name), msg, "/billing")
		if project.Status != "running" && project.Status != "building" {
			_ = e.db.UpdateProjectStatus(ctx, project.ID, "stopped", "", 0)
		}
		return ErrProjectLimit
	}

	// Determine if deploying locally or to a remote server.
	// This must happen BEFORE updating project status so we know whether the
	// runner is remote (BYOC) or local (platform).
	var runner *Runner
	var assignedServer *db.WorkerServer

	if project.WorkerServerID != "" {
		// Project already assigned to a server (BYOC or previously assigned)
		server, err := e.db.GetWorkerServer(ctx, project.WorkerServerID)
		if err != nil {
			e.log.Error().Err(err).Str("project", project.ID).Str("worker_server_id", project.WorkerServerID).Msg("failed to load assigned worker server — deploy may fall back to local")
		}
		if server != nil {
			assignedServer = server
		}
	}

	// If no server assigned, try to auto-select a platform server
	if assignedServer == nil {
		server, _ := e.db.SelectServerForProject(ctx, nil)
		if server != nil {
			assignedServer = server
			e.db.AssignProjectServer(ctx, project.ID, server.ID)
			// Reserve actual plan-aware resources, not a hard-coded 0.5/512
			planMemMax, planCPUMax := e.planResourceCeiling(ctx, project.UserID)
			reserveMem := 512
			if planMemMax > 0 && planMemMax < reserveMem {
				reserveMem = planMemMax
			}
			if project.MemoryMB > 0 {
				reserveMem = project.MemoryMB
				if planMemMax > 0 && reserveMem > planMemMax {
					reserveMem = planMemMax
				}
			}
			reserveCPU := 0.5
			if planCPUMax > 0 && planCPUMax < reserveCPU {
				reserveCPU = planCPUMax
			}
			if project.CPUs > 0 {
				reserveCPU = project.CPUs
				if planCPUMax > 0 && reserveCPU > planCPUMax {
					reserveCPU = planCPUMax
				}
			}
			project.WorkerServerID = server.ID
			// Allocation is recomputed from reality by ReconcileServerAllocation
			// at the end of this deploy, so no need to manually add here.
			_ = reserveCPU
			_ = reserveMem
		}
	}

	// Failover: a project pinned to a server that is down (heartbeat says
	// offline, or SSH doesn't answer) is moved to a healthy server instead of
	// timing out on the dead box on every redeploy.
	if assignedServer != nil && !isLocalServer(assignedServer) && !serverReachable(ctx, assignedServer) {
		replacement := e.failoverProject(ctx, project, assignedServer)
		if replacement == nil {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Server %s is down and no other server has room right now — try again in a few minutes.", assignedServer.Label), "error")
			return fmt.Errorf("server %s is down and no replacement server is available", assignedServer.Label)
		}
		assignedServer = replacement
	}

	// isRemoteBYOC is true when the project lives on a user's own server (not
	// a platform-local host). For remote projects the platform proxy cannot
	if assignedServer != nil {
		isLocalHost := assignedServer.IsLocal ||
			assignedServer.Host == "localhost" ||
			assignedServer.Host == "127.0.0.1" ||
			assignedServer.Host == ""
		if isLocalHost {
			runner = NewLocalRunner()
			e.logMsg(ctx, project.ID, fmt.Sprintf("Deploying to %s (local Docker)", assignedServer.Label), "deploy")
		} else {
			runner = NewRemoteRunner(assignedServer)
			// Never surface the raw host IP in user-visible logs — show the
			// friendly server label / region only.
			e.logMsg(ctx, project.ID, fmt.Sprintf("Deploying to server: %s", assignedServer.Label), "deploy")
		}
	} else {
		runner = NewLocalRunner()
		if project.WorkerServerID != "" {
			e.logMsg(ctx, project.ID, "Assigned server unavailable — building on the primary (local) host as a fallback.", "deploy")
		}
	}

	// Overlapping deploys (e.g. two GitHub pushes seconds apart) each carry their
	// own project snapshot and serialize on the deploy lock above. Re-read the
	// CURRENT serving container/port here, under the lock, so the blue-green
	// preservation below points at the container that is actually live right now
	// — not a stale port that an earlier deploy in the chain has already retired
	// (which left the proxy routing to a dead port and 502'd the site mid-build).
	if fresh, ferr := e.db.GetProject(ctx, project.ID); ferr == nil && fresh != nil {
		project.ContainerID = fresh.ContainerID
		project.ContainerPort = fresh.ContainerPort
	}

	// Always mark "building" so the UI shows the correct state during a redeploy.
	// The proxy allows both 'building' and 'running', and we preserve the old
	// container_port, so traffic keeps flowing to the old container throughout
	// the build — both on local/platform and BYOC servers.
	e.db.UpdateProjectStatus(ctx, project.ID, "building", project.ContainerID, project.ContainerPort)

	// Blue-green: build new container while old one keeps serving traffic.
	containerName := fmt.Sprintf("sm-%s", project.ID[:8])
	newContainerName := containerName + "-next"
	oldContainerID := project.ContainerID
	oldHostPort := project.ContainerPort

	// Called on any failure path: restores old container to 'running' so the
	// service keeps serving if it was up before, or marks it failed if this
	// was a first deploy.
	restoreOldState := func() {
		if oldHostPort > 0 {
			e.db.UpdateProjectStatus(ctx, project.ID, "running", oldContainerID, oldHostPort)
		} else {
			e.db.UpdateProjectStatus(ctx, project.ID, "failed", "", 0)
		}
	}

	// Clean up any leftover "-next" container from a previous interrupted deploy
	runner.Exec(ctx, "docker", "stop", "-t", "2", newContainerName)
	runner.Exec(ctx, "docker", "rm", "-f", newContainerName)

	// Ensure data directory exists for persistence. ensureDataRoot first makes
	// /opt/deployzy usable on hosts that still only have the legacy
	// /opt/serverme tree (France, BYOC boxes), so the mount below keeps
	// pointing at the same data.
	ensureDataRoot(ctx, runner)
	runner.Exec(ctx, "mkdir", "-p", fmt.Sprintf("%s/project-data/%s", DataRoot, project.ID[:8]))

	// Clean build directory — defer ensures temp files are always removed,
	// even when an early failure path returns before the bottom of Deploy.
	buildDir := fmt.Sprintf("%s/%s", BuildTmpRoot, project.ID)
	runner.Exec(ctx, "rm", "-rf", buildDir)
	runner.Exec(ctx, "mkdir", "-p", buildDir)
	defer runner.Exec(ctx, "rm", "-rf", buildDir)

	// Deploy source flags (declared early — the clone step branches on upload).
	imageSource := project.DeploySource == "image" && project.ImageRef != ""
	uploadSource := project.DeploySource == "upload"

	// Build context: clone a repo, untar an upload, or (image) leave it empty.
	buildCtx := buildDir
	if uploadSource {
		// Upload deploy: the API host staged the build context as a tarball. For a
		// LOCAL worker we untar it directly; for a REMOTE worker we SCP the tarball
		// over first (it lives on the API host, not the worker), then extract there.
		tarPath := fmt.Sprintf("/tmp/serverme-uploads/%s.tar.gz", project.ID)
		if !fileExists(tarPath) {
			e.logMsg(ctx, project.ID, "No uploaded build context found — upload your directory before deploying.", "error")
			restoreOldState()
			return fmt.Errorf("no upload found")
		}
		cloneDir := buildDir + "/app"
		runner.Exec(ctx, "mkdir", "-p", cloneDir)
		e.logMsg(ctx, project.ID, "Extracting uploaded build context...", "build")

		extractTar := tarPath
		if runner.IsRemote() {
			// Ship the tarball to the worker, then extract from there.
			remoteTar := fmt.Sprintf("/tmp/sm-upload-%s.tar.gz", project.ID)
			workerLabel := "the worker"
			if assignedServer != nil {
				workerLabel = assignedServer.Label
			}
			if err := runner.SCPTo(ctx, tarPath, remoteTar); err != nil {
				e.logMsg(ctx, project.ID, fmt.Sprintf("Failed to transfer build context to %s: %v", workerLabel, err), "error")
				restoreOldState()
				return fmt.Errorf("scp upload to remote: %w", err)
			}
			defer runner.Exec(context.Background(), "rm", "-f", remoteTar)
			extractTar = remoteTar
		}
		if out, err := runner.Run(ctx, "tar", "--no-same-owner", "--no-same-permissions", "-xzf", extractTar, "-C", cloneDir); err != nil {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Extract failed: %s", trimLogs(string(out), 1000)), "error")
			restoreOldState()
			return fmt.Errorf("untar upload: %w", err)
		}
		buildCtx = cloneDir
	} else if project.RepoURL != "" && !imageSource {
		// Private-repo plan gate. Every deploy path (dashboard, push webhook,
		// PR preview, AI agent, admin redeploy) embeds the owner's GitHub token
		// in RepoURL, and that token is what grants access to private repos —
		// the UI's repo-picker filter alone was bypassable by pasting a URL.
		// Plans without private repos clone anonymously: public repos still
		// work, private ones fail below with an upgrade hint.
		strippedToken := false
		if strings.Contains(project.RepoURL, "@github.com") && !e.ownerAllowsPrivateRepos(ctx, project) {
			project.RepoURL = stripRepoCreds(project.RepoURL)
			strippedToken = true
		}
		e.logMsg(ctx, project.ID, fmt.Sprintf("Cloning %s (branch: %s)...", maskToken(project.RepoURL), project.Branch), "build")

		cloneDir := buildDir + "/app"
		// If a specific commit is pinned we need full history; otherwise shallow clone is plenty.
		cloneArgs := []string{"clone", "--branch", project.Branch, project.RepoURL, cloneDir}
		if project.CommitSHA == "" {
			cloneArgs = []string{"clone", "--depth", "1", "--branch", project.Branch, project.RepoURL, cloneDir}
		}
		output, err := runner.Run(ctx, "git", cloneArgs...)
		if err != nil {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Clone failed: %s", string(output)), "error")
			if strippedToken {
				e.logMsg(ctx, project.ID, "This looks like a private repository. Private GitHub repos aren't included in your plan — make the repo public, or upgrade to Hobby or higher to deploy private repos.", "error")
			}
			restoreOldState()
			return fmt.Errorf("git clone: %w", err)
		}
		buildCtx = cloneDir

		// Check out a specific commit if requested (rollbacks / pinned deploys).
		if project.CommitSHA != "" {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Checking out commit %s...", project.CommitSHA[:min(8, len(project.CommitSHA))]), "build")
			// Validate SHA is hex only before interpolating into a shell command.
			// A SHA like "'; touch /tmp/pwned; '" would otherwise run on the host.
			if !isValidCommitSHA(project.CommitSHA) {
				e.logMsg(ctx, project.ID, "Invalid commit SHA format — aborting", "error")
				restoreOldState()
				return fmt.Errorf("invalid commit SHA")
			}
			out, err := runner.RunShell(ctx, fmt.Sprintf("cd %s && git checkout %s", cloneDir, project.CommitSHA))
			if err != nil {
				// The pinned commit can vanish upstream — a force-push or a
				// rebase makes it unreachable ("reference is not a tree") even
				// though the clone succeeded. Failing here would leave the app
				// permanently down, so fall back to the branch tip. This builds
				// NEWER code than was pinned, so say so loudly in the log.
				e.logMsg(ctx, project.ID, fmt.Sprintf("Commit %s is no longer in the repository (force-push or rebase upstream) — falling back to the tip of %s", project.CommitSHA[:min(8, len(project.CommitSHA))], project.Branch), "error")
				e.log.Warn().Str("project", project.ID).Str("commit", project.CommitSHA).Str("branch", project.Branch).
					Str("out", trimLogs(string(out), 200)).Msg("pinned commit unreachable — building branch tip instead")
				if out2, err2 := runner.RunShell(ctx, fmt.Sprintf("cd %s && git checkout %s", cloneDir, project.Branch)); err2 != nil {
					e.logMsg(ctx, project.ID, fmt.Sprintf("Checkout failed: %s", string(out2)), "error")
					restoreOldState()
					return fmt.Errorf("git checkout: %w", err2)
				}
			}
		}

		// Record the SHA we actually built (HEAD after checkout) so the UI can show it.
		if shaOut, err := runner.RunShell(ctx, fmt.Sprintf("cd %s && git rev-parse HEAD", cloneDir)); err == nil {
			if sha := strings.TrimSpace(string(shaOut)); sha != "" {
				e.db.UpdateProjectCommitSHA(ctx, project.ID, sha)
			}
		}
	}

	// Bandwidth check — warn if the user is approaching or over their monthly limit.
	if project.UserID != "" {
		if accountBytes, err := e.db.GetUserMonthlyBandwidthBytes(ctx, project.UserID); err == nil {
			user, _ := e.db.GetUserByID(ctx, project.UserID)
			if user != nil {
				if limits, _ := e.db.GetPlanLimits(ctx, user.Plan); limits != nil && limits.MaxBandwidthGB > 0 && !db.Unlimited(limits.MaxBandwidthGB) {
					accountGB := float64(accountBytes) / (1024 * 1024 * 1024)
					limitGB := float64(limits.MaxBandwidthGB)
					pct := (accountGB / limitGB) * 100
					switch {
					case pct >= 100:
						e.logMsg(ctx, project.ID, fmt.Sprintf("⚠ Bandwidth limit reached: %.1f GB / %d GB used this month. Traffic may be blocked — upgrade your plan.", accountGB, limits.MaxBandwidthGB), "build")
					case pct >= 80:
						e.logMsg(ctx, project.ID, fmt.Sprintf("⚠ Bandwidth: %.1f GB / %d GB used this month (%.0f%%).", accountGB, limits.MaxBandwidthGB, pct), "build")
					}
				}
			}
		}
	}

	// repoRoot is the clone root before root_dir is applied. Multi-service builds
	// build from here so every service directory is in the Docker build context.
	repoRoot := buildCtx
	multiService := len(project.Services) > 0
	// imageSource (declared above) models a prebuilt registry image as a one-line
	// `FROM <ref>` Dockerfile so the rest of the build→run→route pipeline is reused.

	// Apply root_dir (for monorepos: build from a subdirectory of the repo).
	// For multi-service the primary app's root_dir is handled inside the
	// generated Dockerfile/entrypoint, so we keep buildCtx at the primary dir
	// only for framework detection below.
	if project.RootDir != "" {
		trimmed := strings.Trim(project.RootDir, "/")
		if trimmed != "" {
			buildCtx = buildCtx + "/" + trimmed
			e.logMsg(ctx, project.ID, fmt.Sprintf("Root directory: %s", trimmed), "build")
		}
	}

	// Refuse VPN/proxy-node kits before spending a build on them.
	if !imageSource {
		if err := e.proxyKitGuard(ctx, runner, project, buildCtx); err != nil {
			restoreOldState()
			return err
		}
	}

	// Determine framework — for remote, check via runner; for local, use filesystem
	var framework string
	// ignore_dockerfile: pretend the repo's Dockerfile doesn't exist. Useful when
	// a project's checked-in Dockerfile is stale or wrong and the user wants
	// Deployzy's auto-generated one (with the configured node version, install
	// command, prisma auto-push, etc.) to take over.
	ignoreRepoDockerfile := project.BuildMode == "ignore_dockerfile"

	// effectiveDockerfile is the Dockerfile name to use. Defaults to "Dockerfile"
	// but can be overridden (e.g. "Dockerfile.bot", "Dockerfile.frontend").
	effectiveDockerfile := "Dockerfile"
	if project.DockerfilePath != "" {
		effectiveDockerfile = project.DockerfilePath
	}
	// generatedDockerfile is true when WE wrote the Dockerfile. Generated files
	// use BuildKit cache mounts, which the legacy builder rejects — so if the
	// build falls back to legacy we strip them (see the build step).
	generatedDockerfile := false

	if imageSource {
		framework = "image"
	} else if runner.IsRemote() {
		// Remote: check files via SSH
		out, _ := runner.RunShell(ctx, fmt.Sprintf("ls %s/%s %s/next.config.* %s/package.json %s/requirements.txt %s/go.mod %s/index.html 2>/dev/null", buildCtx, effectiveDockerfile, buildCtx, buildCtx, buildCtx, buildCtx, buildCtx))
		files := string(out)
		if !ignoreRepoDockerfile && strings.Contains(files, effectiveDockerfile) {
			framework = "docker"
		} else if strings.Contains(files, "next.config") {
			framework = "nextjs"
		} else if strings.Contains(files, "package.json") {
			// next.config.* is optional in Next.js 14+ — also check package.json deps
			pkgOut, _ := runner.RunShell(ctx, fmt.Sprintf(`grep -l '"next"' %s/package.json 2>/dev/null || true`, buildCtx))
			if strings.Contains(string(pkgOut), "package.json") {
				framework = "nextjs"
			} else {
				framework = "node"
			}
		} else if strings.Contains(files, "requirements.txt") {
			framework = "python"
		} else if strings.Contains(files, "index.html") {
			framework = "static"
		} else {
			framework = "node"
		}
	} else {
		if ignoreRepoDockerfile {
			framework = e.detectFrameworkIgnoreDocker(buildCtx)
		} else if effectiveDockerfile != "Dockerfile" && fileExists(buildCtx+"/"+effectiveDockerfile) {
			// Custom dockerfile_path set and file exists — treat as docker regardless of other files
			framework = "docker"
		} else {
			framework = e.detectFramework(buildCtx)
		}
	}
	if !imageSource && framework == "node" && project.Framework != "" && project.Framework != "node" {
		framework = project.Framework
	}
	e.logMsg(ctx, project.ID, fmt.Sprintf("Framework: %s", framework), "build")
	if ignoreRepoDockerfile {
		e.logMsg(ctx, project.ID, "Ignoring repo Dockerfile (build_mode=ignore_dockerfile)", "build")
	}

	// Determine container port: user override > Dockerfile EXPOSE > default 3000.
	// Set early because the multi-service path needs the primary port to build
	// the generated Dockerfile + entrypoint.
	containerPort := 3000

	if imageSource {
		// Prebuilt image: pull it, then model it as a one-line `FROM <ref>`
		// Dockerfile so build→run→route below is unchanged. We bake the image's
		// own EXPOSE into the Dockerfile so port detection picks it up.
		e.logMsg(ctx, project.ID, fmt.Sprintf("Deploying prebuilt image: %s", project.ImageRef), "build")
		if out, err := runner.Run(ctx, "docker", "pull", project.ImageRef); err != nil {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Image pull failed: %s", trimLogs(string(out), 1000)), "error")
			restoreOldState()
			return fmt.Errorf("docker pull: %w", err)
		}
		df := "FROM " + project.ImageRef + "\n"
		if port := e.imageExposedPort(ctx, runner, project.ImageRef); port > 0 {
			df += fmt.Sprintf("EXPOSE %d\n", port)
			containerPort = port
		}
		e.writeBuildFile(ctx, runner, buildCtx, "Dockerfile", df)
		effectiveDockerfile = "Dockerfile"
	} else if multiService {
		// Multi-service: always use our generated Dockerfile, built from the repo
		// root so every service directory is reachable. The primary app keeps the
		// project's port + root subdomain; each service runs alongside it.
		if project.PortOverride > 0 {
			containerPort = project.PortOverride
		}
		buildCtx = repoRoot
		dockerfile, entrypoint := e.generateMultiServiceDockerfile(project, framework, containerPort)
		e.writeBuildFile(ctx, runner, repoRoot, "serverme-entrypoint.sh", entrypoint)
		e.writeBuildFile(ctx, runner, repoRoot, "Dockerfile", dockerfile)
		effectiveDockerfile = "Dockerfile"
		e.logMsg(ctx, project.ID, fmt.Sprintf("Multi-service build: primary on port %d + %d service(s)", containerPort, len(project.Services)), "build")
	} else {
		// Generate Dockerfile if repo doesn't have one, OR if user asked us to ignore theirs.
		if runner.IsRemote() {
			out, _ := runner.RunShell(ctx, fmt.Sprintf("test -f %s/%s && echo yes || echo no", buildCtx, effectiveDockerfile))
			exists := strings.TrimSpace(string(out)) == "yes"
			if !exists || ignoreRepoDockerfile {
				dockerfile := e.generateDockerfile(project, framework)
				if dockerfile != "" {
					runner.RunShell(ctx, fmt.Sprintf("cat > %s/Dockerfile << 'SMEOF'\n%s\nSMEOF", buildCtx, dockerfile))
					effectiveDockerfile = "Dockerfile"
					generatedDockerfile = true
					if framework == "python" {
						runner.RunShell(ctx, fmt.Sprintf(`touch %[1]s/.sm-deps; if [ -f %[1]s/.dockerignore ]; then printf '\n!.sm-deps\n' >> %[1]s/.dockerignore; fi`, shellQuote(buildCtx)))
					}
				}
			}
		} else {
			if !fileExists(buildCtx+"/"+effectiveDockerfile) || ignoreRepoDockerfile {
				dockerfile := e.generateDockerfile(project, framework)
				if dockerfile != "" {
					os.WriteFile(buildCtx+"/Dockerfile", []byte(dockerfile), 0644)
					effectiveDockerfile = "Dockerfile"
					generatedDockerfile = true
					if framework == "python" {
						runner.RunShell(ctx, fmt.Sprintf(`touch %[1]s/.sm-deps; if [ -f %[1]s/.dockerignore ]; then printf '\n!.sm-deps\n' >> %[1]s/.dockerignore; fi`, shellQuote(buildCtx)))
					}
				}
			}
		}

		// Verify Dockerfile exists
		if runner.IsRemote() {
			out, _ := runner.RunShell(ctx, fmt.Sprintf("test -f %s/%s && echo yes || echo no", buildCtx, effectiveDockerfile))
			if strings.TrimSpace(string(out)) != "yes" {
				e.logMsg(ctx, project.ID, fmt.Sprintf("No %s found in repository.", effectiveDockerfile), "error")
				restoreOldState()
				return fmt.Errorf("no Dockerfile")
			}
		} else if !fileExists(buildCtx + "/" + effectiveDockerfile) {
			e.logMsg(ctx, project.ID, fmt.Sprintf("No %s found in repository.", effectiveDockerfile), "error")
			restoreOldState()
			return fmt.Errorf("no Dockerfile")
		}

		if runner.IsRemote() {
			out, _ := runner.RunShell(ctx, fmt.Sprintf("grep -i '^EXPOSE' %s/%s | head -1 | grep -oE '[0-9]+'", buildCtx, effectiveDockerfile))
			if p := strings.TrimSpace(string(out)); p != "" {
				if pp, err := strconv.Atoi(p); err == nil {
					containerPort = pp
				}
			}
		} else {
			containerPort = detectExposedPort(buildCtx + "/" + effectiveDockerfile)
		}
	}
	if project.PortOverride > 0 {
		containerPort = project.PortOverride
		e.logMsg(ctx, project.ID, fmt.Sprintf("Using custom port: %d", containerPort), "build")
	} else if !multiService {
		e.logMsg(ctx, project.ID, fmt.Sprintf("%s container port: %d", map[bool]string{true: "Image", false: "Detected"}[imageSource], containerPort), "build")
	}

	// Build Docker image with a 20-minute cap so a hung build can't wedge the project in "building" forever.
	imageName := fmt.Sprintf("sm-project-%s", project.ID[:8])
	e.logMsg(ctx, project.ID, "Building Docker image (this may take a few minutes)...", "build")

	// Capacity gate + adaptive cap: right-size the build to the build HOST's free
	// RAM so it can't OOM the host. `docker --memory` bounds the container, not
	// the host — an unbounded build on a full box OOM-kills co-located services
	// (this took the platform down). Cap the build to available-512MB and only
	// refuse when the host genuinely can't spare that, so a small BYOC box still
	// builds (just with a smaller cap). The log names the host so it's clear
	// whether the build ran on the primary or the BYOC server.
	buildHost := "the primary server"
	if runner.IsRemote() {
		// Name the server by its friendly label/region — never the raw IP.
		buildHost = "your server"
		if assignedServer != nil && assignedServer.Label != "" {
			buildHost = assignedServer.Label
		}
	}

	// Build-minute quota. Checked here rather than at request time so it also
	// covers auto-deploys from GitHub pushes, not just manual clicks.
	if usage, err := e.db.GetBuildUsage(ctx, project.UserID); err == nil && usage.Exceeded {
		e.logMsg(ctx, project.ID, fmt.Sprintf(
			"Build blocked — you've used %d of %d build minutes this month. The allowance resets on the 1st; upgrade for more.",
			usage.MinutesUsed, usage.MinutesLimit), "error")
		restoreOldState()
		return fmt.Errorf("build minutes exhausted: %d/%d used this month",
			usage.MinutesUsed, usage.MinutesLimit)
	}
	// Start from the plan's build-memory ceiling (0 = unlimited/admin), then
	// clamp to what the host can actually spare. The plan is a ceiling, never
	// a reservation: promising a Team user 4 GB on a host with 1 GB free would
	// just OOM their build and everything co-located with it.
	// Default build-memory ceiling (admin/unlimited plans). Next.js/webpack
	// builds routinely want >2 GB, so 4 GB is a saner default than the old 2 GB;
	// it's live-tunable via app_settings.build_memory_mb (no redeploy), and the
	// host-reserve clamp below still prevents over-committing a small box.
	buildMemMB := 4096
	if v, _ := e.db.GetSetting(ctx, "build_memory_mb"); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 512 {
			buildMemMB = n
		}
	}
	// A plan's own ceiling (when set) wins — it may be higher or lower.
	if planCap := e.planBuildMemoryMB(ctx, project.UserID); planCap > 0 {
		buildMemMB = planCap
	}
	if availMB := availableMemoryMB(ctx, runner); availMB > 0 {
		if availMB-512 < buildMemMB { // leave a 512 MB host reserve
			buildMemMB = availMB - 512
		}
		if buildMemMB < 512 {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Build paused — %s has only %d MB free (need ~1024 MB). Free up memory or use a bigger server, then redeploy.", buildHost, availMB), "error")
			restoreOldState()
			return fmt.Errorf("insufficient memory to build on %s: %d MB free", buildHost, availMB)
		}
		e.logMsg(ctx, project.ID, fmt.Sprintf("Building on %s — %d MB free, build capped at %d MB", buildHost, availMB, buildMemMB), "build")
	}

	buildCtx2, cancelBuild := context.WithTimeout(ctx, 20*time.Minute)
	// DOCKER_BUILDKIT=0 forces the legacy builder, which is required for
	// --memory to actually be honoured. BuildKit (default since Docker 23)
	// silently ignores --memory, letting an unbounded build exhaust the host
	// and trigger the OOM killer against co-located containers (e.g. the
	// previously-running version of this very project).
	// Global build-concurrency gate: only N builds run platform-wide at once
	// (default 1) so simultaneous from-scratch builds can't wear out the host.
	// Queues here — the old container keeps serving while this deploy waits.
	if e.buildLimiter != nil {
		e.logMsg(ctx, project.ID, "Queued for a build slot...", "build")
		if !e.buildLimiter.Acquire(buildCtx2) {
			cancelBuild()
			restoreOldState()
			return fmt.Errorf("build cancelled while queued")
		}
		defer e.buildLimiter.Release()
	}

	// Only throttle build CPU when a previous version is actually serving — the
	// throttle protects the LIVE container, so a first deploy (nothing to
	// protect) should build at full speed instead of being needlessly slowed.
	cpuFlags := ""
	if oldContainerID != "" {
		// Only throttle the build when the host is genuinely busy. The throttle
		// exists to keep the live container responsive during a rebuild, but on
		// an idle host it just slows the build for no benefit (the live app has
		// plenty of spare cores). load1/cores is the per-core run-queue depth;
		// >= 0.6 means real contention worth protecting against.
		cores := hostCPUs(ctx, runner)
		load := hostLoad1(ctx, runner)
		if cores > 0 && load/float64(cores) >= 0.6 {
			cpuFlags = buildCPUFlags(cores)
			if cpuFlags != "" {
				e.logMsg(ctx, project.ID, "Host is busy — throttling build CPU so the live version stays responsive during the rebuild.", "build")
			}
		}
	}
	// Prefer BuildKit (a persistent, memory-capped container builder) when the
	// worker has buildx: it adds cache mounts + parallel stages on top of layer
	// caching, so even clean builds reuse the npm/pip download cache. Falls back
	// to the legacy cached `docker build` where buildx isn't available.
	//
	// Either way, layer cache is ON (no --no-cache): unchanged steps — base image,
	// apt/npm/pip installs — are reused, so a rebuild that only changes source
	// code skips dependency installation entirely. Cache-friendly Dockerfiles
	// (COPY manifest → install → COPY source) get near-instant rebuilds.
	var buildShellCmd string
	if builder := e.ensureBuildx(buildCtx2, runner, buildMemMB); builder != "" {
		// Optional shared, persistent cache in a registry — survives local cache
		// eviction and is shared across hosts, so an evicted or first-on-this-host
		// build no longer goes cold (~9 min). Empty unless configured + enabled.
		cacheFlags := e.registryCacheFlags(buildCtx2, runner, imageName)
		if cacheFlags != "" {
			e.logMsg(ctx, project.ID, "Building with BuildKit + shared registry cache for a faster, consistent build…", "build")
		} else {
			e.logMsg(ctx, project.ID, "Building with BuildKit (cached) for a faster build…", "build")
		}
		buildShellCmd = fmt.Sprintf(
			"docker buildx build --builder %s --load%s --progress=plain -f %s -t %s %s",
			builder,
			cacheFlags,
			shellQuote(buildCtx+"/"+effectiveDockerfile),
			shellQuote(imageName),
			shellQuote(buildCtx),
		)
	} else {
		if generatedDockerfile {
			// Legacy builder can't parse `RUN --mount=...`; drop the cache
			// mounts (the build still works, just without the shared cache).
			runner.RunShell(buildCtx2, fmt.Sprintf(`sed -i -e 's/--mount=type=cache,[^ ]* //g' -e 's/pip install /pip install --no-cache-dir /g' %s`, shellQuote(buildCtx+"/"+effectiveDockerfile)))
		}
		buildShellCmd = fmt.Sprintf(
			"DOCKER_BUILDKIT=0 docker build %s--memory=%dm -f %s -t %s %s",
			cpuFlags,
			buildMemMB,
			shellQuote(buildCtx+"/"+effectiveDockerfile),
			shellQuote(imageName),
			shellQuote(buildCtx),
		)
	}
	buildStart := time.Now()
	// Stream the build output live into deploy_logs (the dashboard polls it), so
	// users watch progress and see the real failure as it happens — not just a
	// grep-guess after the fact. RunShellStreaming also returns a capped tail of
	// the raw output for the post-build error summary below.
	buildLog := e.newBuildLogStreamer(project.ID)
	output, err := runner.RunShellStreaming(buildCtx2, buildShellCmd, buildLog.line)
	buildLog.stop() // final flush of any buffered lines

	// Auto-recover from a build killed during layer export — the OOM killer (the
	// --memory cap is tight for a heavy image) or a racy containerd ingest leaves
	// the content store unable to commit the layer: "failed to commit: rename
	// ingest→blobs: no such file", "mount callback failed", "failed to export
	// layer". Retrying at the same cap would just OOM again, so prune the build
	// cache and retry ONCE with a higher memory cap (bounded by host free memory).
	if err != nil && isContainerdCorruption(string(output)) {
		hi := buildMemMB * 2
		// Never exceed the plan's build-memory ceiling (0 = admin/unlimited). This
		// keeps the retry within plan limits: capped plans retry at the SAME cap
		// (a prune still fixes the racy-ingest case; a genuine OOM will report that
		// the image needs more build memory than the plan allows), while
		// unlimited/admin builds get the extra headroom the host can spare.
		if planCap := e.planBuildMemoryMB(ctx, project.UserID); planCap > 0 && hi > planCap {
			hi = planCap
		}
		if avail := availableMemoryMB(buildCtx2, runner); avail > 0 && hi > avail-512 {
			hi = avail - 512
		}
		if hi < buildMemMB {
			hi = buildMemMB
		}
		e.logMsg(ctx, project.ID, fmt.Sprintf("⚠️ Build host storage/OOM hiccup — clearing stale cache and retrying with %d MB…", hi), "build")
		// Surgical prune: clear the corrupt/oldest cache to recover, but KEEP the
		// most recent ~4 GB of warm cache. A full `docker builder prune -f` wiped
		// the whole cache, so the NEXT build went fully cold (~9 min). --keep-storage
		// frees enough to recover while preserving the warm layers. Covers both the
		// buildx container builder (deployzy-bk, the one actually in use) and the
		// legacy daemon builder; dangling images are still cleared.
		runner.RunShell(buildCtx2, "docker buildx prune --builder deployzy-bk --keep-storage=4GB -f >/dev/null 2>&1; docker builder prune --keep-storage=4GB -f >/dev/null 2>&1; docker image prune -f >/dev/null 2>&1; true")
		retryCmd := strings.Replace(buildShellCmd, fmt.Sprintf("--memory=%dm", buildMemMB), fmt.Sprintf("--memory=%dm", hi), 1)
		retryLog := e.newBuildLogStreamer(project.ID)
		output, err = runner.RunShellStreaming(buildCtx2, retryCmd, retryLog.line)
		retryLog.stop()
	}
	// Recorded on success AND failure: a broken Dockerfile burns the same CPU
	// as a working one, so not counting failures would leave a free way to
	// hammer the build host. context.Background() because ctx may already be
	// cancelled if the build timed out.
	if project.UserID != "" {
		if rerr := e.db.RecordBuildTime(context.Background(), project.UserID, time.Since(buildStart)); rerr != nil {
			e.log.Warn().Err(rerr).Str("project", project.Name).Msg("failed to record build time")
		}
	}
	cancelBuild()
	if err != nil {
		errMsg := extractBuildError(string(output))
		if buildCtx2.Err() == context.DeadlineExceeded {
			errMsg = "build timed out after 20 minutes"
		}
		// The full build output already streamed live above (buildLog), so we
		// only add a concise headline here. extractBuildError is best-effort; if
		// it whiffs, the streamed output above still shows the real cause.
		e.logMsg(ctx, project.ID, fmt.Sprintf("Build failed: %s", errMsg), "error")
		restoreOldState()
		return fmt.Errorf("docker build: %w", err)
	}
	e.logMsg(ctx, project.ID, "Build successful", "build")

	// Find an available host port on the build target (local or remote BYOC).
	// A port is only free if BOTH the OS isn't using it AND no other active
	// project row on this host already routes to it. The DB check is essential:
	// a slept/dead container frees its OS port while its project row still points
	// at it, so reusing that port would make that subdomain serve THIS new
	// container (cross-tenant mismatch, e.g. nanoo → premiumsignal, 2026-11-26).
	portFree := func(p int) bool {
		if isPortInUseOn(ctx, runner, p) {
			return false
		}
		claimed, err := e.db.PortClaimedByOtherActiveProject(ctx, p, project.ID, project.WorkerServerID)
		if err != nil {
			// Don't block deploys on a transient DB error — fall back to the OS
			// check (the reconciler still heals any collision that slips through).
			e.log.Warn().Err(err).Int("port", p).Msg("port-claim check failed; using OS check only")
			return true
		}
		return !claimed
	}
	hostPort := 10100 + rand.Intn(900)
	for i := 0; i < 50; i++ {
		if portFree(hostPort) {
			break
		}
		hostPort = 10100 + rand.Intn(900)
	}

	// Auto-inject DATABASE_URL if project has a managed database.
	// The internal URL (172.17.0.1 = Docker bridge = "this host") only works
	// when the app runs on the same box as its Postgres. A project on a BYOC
	// worker must dial back to the platform DB via the public service host —
	// otherwise Prisma just times out (took frenchpathai's login down after
	// a move to a worker, 2026-07-21).
	projDB, _ := e.db.GetProjectDatabase(ctx, project.ID)
	if projDB != nil {
		if project.EnvVars == nil {
			project.EnvVars = make(map[string]string)
		}
		if e.projectRunsRemotely(ctx, project) {
			project.EnvVars["DATABASE_URL"] = projDB.ExternalConnectionURL(e.ServiceHost)
		} else {
			project.EnvVars["DATABASE_URL"] = projDB.ConnectionURL()
		}
	}

	// Build env var flags (skip comments, strip quotes)
	var envFlags []string
	for k, v := range project.EnvVars {
		if strings.HasPrefix(k, "#") || strings.TrimSpace(k) == "" {
			continue
		}
		// Strip surrounding quotes that users often copy from .env files
		v = strings.TrimPrefix(v, "\"")
		v = strings.TrimSuffix(v, "\"")
		v = strings.TrimPrefix(v, "'")
		v = strings.TrimSuffix(v, "'")
		envFlags = append(envFlags, "-e", fmt.Sprintf("%s=%s", k, v))
	}
	// Always set PORT env var
	envFlags = append(envFlags, "-e", fmt.Sprintf("PORT=%d", containerPort))

	// Detect all exposed ports and map them
	allPorts := detectAllExposedPorts(buildCtx + "/" + effectiveDockerfile)

	// Run new container under a temp name — old container keeps serving until health check passes
	e.logMsg(ctx, project.ID, "Starting container...", "deploy")
	// --init runs a tiny init (tini) as PID 1 that reaps orphaned child
	// processes. Without it an app that spawns children (shell execs, workers)
	// becomes PID 1 and never reaps them — one container had leaked 4,700+
	// zombie processes on a worker.
	args := []string{"run", "-d", "--init", "--name", newContainerName}
	args = append(args, DockerLogArgs...)

	// Map primary port
	args = append(args, "-p", fmt.Sprintf("%d:%d", hostPort, containerPort))

	// usedHostPorts tracks ports we've already chosen in THIS deploy so two
	// services can't collide on the same host port (isPortInUse can't see a port
	// we picked microseconds ago but haven't bound yet).
	usedHostPorts := map[int]bool{hostPort: true}
	pickHostPort := func() int {
		p := 10100 + rand.Intn(900)
		for !portFree(p) || usedHostPorts[p] {
			p = 10100 + rand.Intn(900)
		}
		usedHostPorts[p] = true
		return p
	}

	// serviceRoutes maps each non-primary service to the host port it was
	// published on, so it can be persisted for sibling-subdomain routing.
	var serviceRoutes []db.ServiceRoute
	if multiService {
		for _, svc := range project.Services {
			sh := pickHostPort()
			args = append(args, "-p", fmt.Sprintf("%d:%d", sh, svc.Port))
			serviceRoutes = append(serviceRoutes, db.ServiceRoute{
				Subdomain:   project.Subdomain + "-" + svc.Name,
				ServiceName: svc.Name,
				HostPort:    sh,
			})
		}
	} else {
		// Map additional ports
		for _, p := range allPorts {
			if p != containerPort {
				extraHost := pickHostPort()
				args = append(args, "-p", fmt.Sprintf("%d:%d", extraHost, p))
			}
		}
	}

	// Resource limits: clamp against the user's plan ceiling ONLY when
	// deploying to a platform-owned server. If this project lives on the
	// user's own BYOC VPS, they're paying for that compute themselves — plan
	// caps don't apply, use the whole box if they want it.
	planMemMax, planCPUMax := e.planResourceCeiling(ctx, project.UserID)
	if assignedServer != nil && assignedServer.UserID != nil && *assignedServer.UserID == project.UserID {
		planMemMax, planCPUMax = 0, 0
	}
	// Default to the plan ceiling when the user didn't specify — matches what
	// the billing page advertises, and avoids the old behaviour of starting
	// at 512/0.5 and silently clamping free users down to 256/0.25.
	memMB := 512
	if planMemMax > 0 && planMemMax < memMB {
		memMB = planMemMax
	}
	if project.MemoryMB > 0 {
		memMB = project.MemoryMB
	}
	if planMemMax > 0 && memMB > planMemMax {
		e.logMsg(ctx, project.ID, fmt.Sprintf("Memory clamped to plan ceiling: %d MB (requested %d)", planMemMax, memMB), "build")
		memMB = planMemMax
	}
	cpus := 0.5
	if planCPUMax > 0 && planCPUMax < cpus {
		cpus = planCPUMax
	}
	if project.CPUs > 0 {
		cpus = project.CPUs
	}
	if planCPUMax > 0 && cpus > planCPUMax {
		e.logMsg(ctx, project.ID, fmt.Sprintf("CPU clamped to plan ceiling: %.2f vCPU (requested %.2f)", planCPUMax, cpus), "build")
		cpus = planCPUMax
	}
	// on-failure:5 instead of unless-stopped: an app that fails 5 consecutive
	// starts will never succeed on the 5,000th. Infinite restart loops from
	// broken deploys once drove a 1-core host to load 24 and starved every
	// build on the box (2026-07-20). The crash sweeper marks these projects
	// 'crashed' so the dashboard shows what happened.
	// CPU: weighted shares (priority when busy) + a generous burst ceiling
	// (use idle cores when quiet), clamped to the host's core count so Docker
	// won't reject `--cpus` on a small (e.g. 1-core) BYOC box. RAM stays a hard
	// cap — never overcommitted.
	cpuShares, cpuBurst := runtimeCPUPolicy(cpus, project.CPUs > 0, hostCPUs(ctx, runner))
	args = append(args, "--restart", "on-failure:5",
		"--memory", fmt.Sprintf("%dm", memMB),
		"--cpus", strconv.FormatFloat(cpuBurst, 'f', -1, 64),
		"--cpu-shares", strconv.Itoa(cpuShares),
		// Container hardening — prevents privilege escalation and raw-socket
		// based attacks (ARP spoof, port scanning tricks) while staying
		// compatible with the overwhelming majority of user apps.
		"--security-opt", "no-new-privileges=true",
		"--cap-drop", "NET_RAW",
	)

	// Add data volume for persistence
	args = append(args, "-v", fmt.Sprintf("%s/project-data/%s:/app/data", DataRoot, project.ID[:8]))
	args = append(args, envFlags...)

	// Release command: runs once before the app container starts (e.g. migrations).
	// Uses the same image + env vars, in a one-shot --rm container. If it fails, we
	// abort the deploy so broken migrations don't take the running site down.
	if project.ReleaseCmd != "" {
		e.logMsg(ctx, project.ID, fmt.Sprintf("Running release command: %s", project.ReleaseCmd), "deploy")
		// Release containers get the same hardening as the main container.
		releaseArgs := []string{"run", "--rm",
			"--security-opt", "no-new-privileges=true",
			"--cap-drop", "NET_RAW",
		}
		releaseArgs = append(releaseArgs, envFlags...)
		releaseArgs = append(releaseArgs, imageName, "sh", "-c", project.ReleaseCmd)
		relCtx, relCancel := context.WithTimeout(ctx, 10*time.Minute)
		relOut, relErr := runner.Run(relCtx, "docker", releaseArgs...)
		relCancel()
		if relErr != nil {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Release command failed:\n%s", trimLogs(string(relOut), 2000)), "error")
			restoreOldState()
			return fmt.Errorf("release cmd: %w", relErr)
		}
		if out := strings.TrimSpace(string(relOut)); out != "" {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Release output:\n%s", trimLogs(out, 1000)), "build")
		}
		e.logMsg(ctx, project.ID, "Release command succeeded", "deploy")
	}

	args = append(args, imageName)

	// Always start the new container before touching the old one (true blue-green).
	// The old container keeps serving traffic until the new one is confirmed healthy.
	// This guarantees zero downtime even for stateful services: if the new container
	// fails to launch or crashes immediately, the old one is never stopped.
	containerOutput, err := runner.Run(ctx, "docker", args...)
	if err != nil {
		e.logMsg(ctx, project.ID, fmt.Sprintf("Run failed: %s", string(containerOutput)), "error")
		runner.Exec(ctx, "docker", "stop", "-t", "2", newContainerName)
		runner.Exec(ctx, "docker", "rm", "-f", newContainerName)
		restoreOldState()
		return fmt.Errorf("docker run: %w", err)
	}

	containerID := strings.TrimSpace(string(containerOutput))
	if len(containerID) > 12 {
		containerID = containerID[:12]
	}

	// Plan-gated outbound SMTP submission (465/587): punch a per-project allow
	// for paid/BYOC/admin; free stays blocked by the host base DROP. Applied now
	// (before health check) so a paid app can send mail as soon as it's up.
	smtpOK := e.smtpAllowed(ctx, project, assignedServer)
	e.applySMTPEgress(ctx, runner, project.ID[:8], newContainerName, smtpOK)
	if !smtpOK {
		e.logMsg(ctx, project.ID, "Outbound SMTP (ports 25/465/587) is blocked on the free/hobby plan. Send email via a transactional API over HTTPS (Resend, SendGrid, Mailgun, Postmark), or upgrade to Pro to use your own SMTP credentials.", "build")
	}

	// Health check: probe new container while old one keeps serving.
	healthy := e.waitForHealthy(ctx, project, runner, newContainerName, hostPort)

	if healthy {
		// Atomic route swap: proxy reads container_port on every request; this
		// single UPDATE makes it immediately start routing to the new container.
		e.db.UpdateProjectStatus(ctx, project.ID, "running", containerID, hostPort)
		// A fresh deploy recreates the container, so it's awake now — clear any
		// lingering sleep state and start the idle clock from this moment.
		if e.idle != nil {
			e.idle.setSleeping(project.ID, false)
			e.db.SetProjectSleeping(ctx, project.ID, false)
			e.NoteRequest(project.ID)
		}
		e.logMsg(ctx, project.ID, fmt.Sprintf("Deployed at https://%s.%s (port: %d)", project.Subdomain, e.AppDomain, hostPort), "deploy")

		// Publish sibling-subdomain routes for any extra services. Replace the
		// whole set (ports are freshly allocated each deploy). On a single-service
		// project this clears stale routes from a previous multi-service config.
		if err := e.db.ReplaceServiceRoutes(ctx, project.ID, serviceRoutes); err != nil {
			e.log.Error().Err(err).Str("project", project.ID).Msg("failed to publish service routes")
		}
		for _, rt := range serviceRoutes {
			e.logMsg(ctx, project.ID, fmt.Sprintf("Service '%s' at https://%s.%s", rt.ServiceName, rt.Subdomain, e.AppDomain), "deploy")
		}

		// Old container is still running — stop it now that the new one is confirmed healthy.
		// -t 2 reduces the SIGTERM window from 10s → 2s, preventing duplicate Telegram/WebSocket
		// polling during the blue-green cutover (two containers alive at once → 409 Conflict).
		runner.Exec(ctx, "docker", "stop", "-t", "2", containerName)
		runner.Exec(ctx, "docker", "rm", "-f", containerName)

		// Rename temp → canonical name so `docker ps` shows the right name.
		runner.Exec(ctx, "docker", "rename", newContainerName, containerName)

		// Dangling images (old build layers) are freed here. Each successful
		// deploy leaves the previous image untagged; prune reclaims that space.
		runner.Exec(ctx, "docker", "image", "prune", "-f")

		go e.fireWebhooks(project, "deploy.succeeded", "running")
	} else {
		crashOut, _ := runner.Run(ctx, "docker", "logs", "--tail", "20", newContainerName)
		crashLogs := string(crashOut)
		e.logMsg(ctx, project.ID, fmt.Sprintf("New container unhealthy — old version still serving:\n%s", trimLogs(crashLogs, 2000)), "error")

		// Clean up the failed new container. Old container was never stopped, so it
		// keeps serving traffic automatically — no restart needed.
		runner.Exec(ctx, "docker", "stop", "-t", "2", newContainerName)
		runner.Exec(ctx, "docker", "rm", "-f", newContainerName)
		restoreOldState()

		go e.fireWebhooks(project, "deploy.failed", "failed")
		go e.sendDeployFailedEmail(project, crashLogs, fmt.Sprintf("Deploy failed — %s", project.Name), false)
	}
	// Recompute the server's resource allocation from the actual set of
	// running projects. Works for both platform + BYOC servers.
	if assignedServer != nil {
		e.db.ReconcileServerAllocation(ctx, assignedServer.ID)
	}

	e.registerRoute(project.Subdomain, hostPort)

	return nil
}

// Stop stops a project's container.
func (e *Engine) Stop(ctx context.Context, project *db.Project) error {
	runner := e.getRunner(ctx, project)
	containerName := fmt.Sprintf("sm-%s", project.ID[:8])
	runner.Exec(ctx, "docker", "stop", "-t", "2", containerName)
	runner.Exec(ctx, "docker", "rm", "-f", containerName)
	// Belt-and-braces: also clear the container from the primary/local host. A
	// project's container can physically live somewhere other than its currently
	// assigned server (e.g. it was deployed to the primary before being reassigned
	// to a BYOC box, or during a move). Stopping a non-existent container is a
	// harmless no-op, so this guarantees no orphan keeps running after a delete/move.
	if runner.IsRemote() {
		local := NewLocalRunner()
		local.Exec(ctx, "docker", "stop", "-t", "2", containerName)
		local.Exec(ctx, "docker", "rm", "-f", containerName)
	}
	e.db.UpdateProjectStatus(ctx, project.ID, "stopped", "", 0)
	// Clear any idle-sleep state — a stopped project isn't "sleeping", and the
	// container is gone so there's nothing to wake.
	if e.idle != nil {
		e.idle.setSleeping(project.ID, false)
		e.db.SetProjectSleeping(ctx, project.ID, false)
	}
	// Drop sibling-subdomain routes — the container (and all its services) is gone.
	e.db.DeleteServiceRoutes(ctx, project.ID)
	e.logMsg(ctx, project.ID, "Project stopped", "deploy")

	// For remote (BYOC) hosts the teardown above is fire-and-forget: if the box
	// was unreachable, the container may still be running as an orphan while the
	// caller thinks it's gone. Verify it's actually removed and surface an error
	// if we can't confirm, so callers (delete) can warn the user instead of
	// silently reporting success.
	if runner.IsRemote() {
		if err := verifyContainerGone(ctx, runner, containerName); err != nil {
			return err
		}
	}
	return nil
}

// verifyContainerGone confirms a container no longer exists on the runner's
// host. Returns an error if the host is unreachable OR the container is still
// present. Uses `docker ps -aq` (exit 0 + empty output when the name is
// absent), so a benign "no such container" never produces a false alarm.
func verifyContainerGone(ctx context.Context, runner *Runner, containerName string) error {
	out, err := runner.Run(ctx, "docker", "ps", "-aq", "--filter", "name=^/"+containerName+"$")
	if err != nil {
		return fmt.Errorf("could not reach %s to confirm container teardown: %w", runner.Host(), err)
	}
	if len(strings.TrimSpace(string(out))) > 0 {
		return fmt.Errorf("container %s still present on %s after removal", containerName, runner.Host())
	}
	return nil
}

// Delete stops and removes a project completely.
func (e *Engine) Delete(ctx context.Context, project *db.Project) error {
	// Capture the stop result: on a remote (BYOC) host this tells us whether the
	// container was actually torn down or may be orphaned (host unreachable).
	stopErr := e.Stop(ctx, project)
	runner := e.getRunner(ctx, project)
	// Force-remove the named image; ignore error (image may not exist)
	runner.Exec(ctx, "docker", "rmi", "-f", fmt.Sprintf("sm-project-%s", project.ID[:8]))
	// Prune dangling images left by failed builds
	runner.RunShell(ctx, "docker image prune -f")
	// Remove leftover exited containers from failed builds. NOT `docker
	// container prune`: that also deletes every idle-slept sm-* container on the
	// host, turning their next wake into a full rebuild.
	runner.RunShell(ctx, `docker ps -a --filter status=exited --filter status=created --format '{{.ID}} {{.Names}}' | awk '$2 !~ /^sm-/ {print $1}' | xargs -r docker rm >/dev/null 2>&1; true`)
	return stopErr
}

// getRunner returns a local or remote runner based on the project's worker
// server. Projects on the local platform row (is_local=true) use LocalRunner
// — SSH-to-self would hang on credential lookup since the local row has no
// SSH password.
// projectRunsRemotely reports whether the project is assigned to a non-local
// worker — i.e. its container cannot reach services on the platform host via
// the Docker bridge IP and must use public addresses instead.
func (e *Engine) projectRunsRemotely(ctx context.Context, project *db.Project) bool {
	if project.WorkerServerID == "" {
		return false
	}
	server, _ := e.db.GetWorkerServer(ctx, project.WorkerServerID)
	if server == nil {
		return false
	}
	return !(server.IsLocal || server.Host == "localhost" || server.Host == "127.0.0.1" || server.Host == "")
}

// isLocalServer reports whether a worker row is the primary host itself.
func isLocalServer(s *db.WorkerServer) bool {
	return s.IsLocal || s.Host == "localhost" || s.Host == "127.0.0.1" || s.Host == ""
}

// serverReachable is a cheap liveness check before committing a deploy to a
// remote server: can we open its SSH port? The heartbeat's "offline" flag
// alone isn't trusted either way — it lags a recovery by up to a monitor
// cycle — but it sets how hard we try: a server the monitor still calls
// active gets three attempts, so one dropped SYN never moves a project off
// its owner's box; one already flagged offline gets a single probe.
func serverReachable(ctx context.Context, s *db.WorkerServer) bool {
	port := s.Port
	if port == 0 {
		port = 22
	}
	attempts := 3
	if s.Status == "offline" {
		attempts = 1
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(port))
	d := net.Dialer{Timeout: 5 * time.Second}
	for attempt := 0; attempt < attempts; attempt++ {
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			conn.Close()
			return true
		}
		if attempt+1 < attempts {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(probeBackoff):
			}
		}
	}
	return false
}

// probeBackoff is the pause between reachability attempts (a var for tests).
var probeBackoff = time.Second

// failoverProject moves a project off a dead server: it prefers another of the
// owner's own servers when the dead one was theirs (BYOC), otherwise the shared
// platform. The project is treated as a fresh deploy on the new server (the old
// container lives on the dead box, so there is nothing to keep serving).
// Returns nil when no healthy server has room.
func (e *Engine) failoverProject(ctx context.Context, project *db.Project, dead *db.WorkerServer) *db.WorkerServer {
	e.logMsg(ctx, project.ID, fmt.Sprintf("Server %s isn't responding — moving this project to another server.", dead.Label), "deploy")

	var candidates []*db.WorkerServer
	if dead.UserID != nil {
		if s, _ := e.db.SelectServerForProject(ctx, &project.UserID); s != nil && s.ID != dead.ID {
			candidates = append(candidates, s)
		}
	}
	if s, _ := e.db.SelectServerForProject(ctx, nil); s != nil && s.ID != dead.ID {
		candidates = append(candidates, s)
	}

	for _, c := range candidates {
		if !isLocalServer(c) && !serverReachable(ctx, c) {
			continue
		}
		if err := e.db.AssignProjectServer(ctx, project.ID, c.ID); err != nil {
			e.log.Error().Err(err).Str("project", project.ID).Msg("failover: could not reassign project")
			return nil
		}
		// Nothing on the new server yet: clear the dead container so the
		// blue-green step below starts clean instead of "preserving" it.
		e.db.UpdateProjectStatus(ctx, project.ID, "building", "", 0)
		project.WorkerServerID = c.ID
		project.ContainerID, project.ContainerPort = "", 0
		e.db.ReconcileServerAllocation(ctx, dead.ID)

		e.logMsg(ctx, project.ID, fmt.Sprintf("Moved to %s. Files the app saved on %s's disk aren't carried over.", c.Label, dead.Label), "deploy")
		for _, k := range envKeysPointingAt(project.EnvVars, dead) {
			e.logMsg(ctx, project.ID, fmt.Sprintf("%s still points at %s, which is down — update it if that database or service moved.", k, dead.Label), "warn")
		}
		e.log.Warn().Str("project", project.ID).Str("from", dead.Label).Str("to", c.Label).Msg("deploy failover: moved project off a down server")
		return c
	}
	return nil
}

// envKeysPointingAt lists env vars whose value mentions the dead server's
// address (e.g. a DATABASE_URL on database-<label>.deployzy.com), sorted.
func envKeysPointingAt(env map[string]string, s *db.WorkerServer) []string {
	needles := []string{}
	for _, h := range []string{s.Host, s.ServiceHost} {
		if h != "" && h != "localhost" && h != "127.0.0.1" {
			needles = append(needles, h)
		}
	}
	var keys []string
	for k, v := range env {
		for _, n := range needles {
			if strings.Contains(v, n) {
				keys = append(keys, k)
				break
			}
		}
	}
	sort.Strings(keys)
	return keys
}

func (e *Engine) getRunner(ctx context.Context, project *db.Project) *Runner {
	if project.WorkerServerID != "" {
		server, _ := e.db.GetWorkerServer(ctx, project.WorkerServerID)
		if server != nil {
			isLocalHost := server.IsLocal ||
				server.Host == "localhost" ||
				server.Host == "127.0.0.1" ||
				server.Host == ""
			if !isLocalHost {
				return NewRemoteRunner(server)
			}
		}
	}
	return NewLocalRunner()
}

// ContainerDiagnostics is a live snapshot of a project's container, read from
// whichever host actually runs it. Everything is best-effort: a field stays
// zero when the host or container can't be reached.
type ContainerDiagnostics struct {
	ContainerName string `json:"container_name"`
	Host          string `json:"host"`   // "platform" or the worker label
	State         string `json:"state"`  // running | exited | restarting | dead | missing
	Health        string `json:"health"` // healthy | unhealthy | starting | ""
	ExitCode      int    `json:"exit_code"`
	OOMKilled     bool   `json:"oom_killed"`
	RestartCount  int    `json:"restart_count"`
	StartedAt     string `json:"started_at"`
	FinishedAt    string `json:"finished_at"`
	MemoryUsageMB int    `json:"memory_usage_mb"`
	MemoryLimitMB int    `json:"memory_limit_mb"`
	CPUPercent    string `json:"cpu_percent"`
	Logs          string `json:"logs"` // tail of container output
	Error         string `json:"error"`
}

// Diagnose gathers container state + recent output for a project. Used by the
// admin console to answer "why did this user's project die?" without SSHing
// into the box by hand.
func (e *Engine) Diagnose(ctx context.Context, project *db.Project, logLines int) *ContainerDiagnostics {
	if logLines <= 0 || logLines > 500 {
		logLines = 200
	}
	name := fmt.Sprintf("sm-%s", project.ID[:8])
	d := &ContainerDiagnostics{ContainerName: name, Host: "platform", State: "missing"}

	if project.WorkerServerID != "" {
		if srv, _ := e.db.GetWorkerServer(ctx, project.WorkerServerID); srv != nil {
			d.Host = srv.Label
		}
	}

	runner := e.getRunner(ctx, project)

	// One inspect call, tab-separated, so a flaky link costs a single round trip.
	format := `{{.State.Status}}	{{if .State.Health}}{{.State.Health.Status}}{{else}}-{{end}}	{{.State.ExitCode}}	{{.State.OOMKilled}}	{{.RestartCount}}	{{.State.StartedAt}}	{{.State.FinishedAt}}	{{.HostConfig.Memory}}`
	// docker inspect exits non-zero for a missing container, so inspect the
	// output before treating the error as a connectivity failure — otherwise
	// "container was never created" is misreported as "host unreachable".
	out, err := runner.RunShell(ctx, fmt.Sprintf("docker inspect --format '%s' %s 2>&1", format, name))
	line := strings.TrimSpace(string(out))
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "no such object"), strings.Contains(lower, "no such container"):
		d.State = "missing"
		d.Error = "container does not exist on " + d.Host + " — it was never started, or has been removed"
		return d
	case err != nil && line == "":
		d.Error = "host unreachable: " + err.Error()
		return d
	}
	if parts := strings.Split(line, "\t"); len(parts) >= 8 {
		d.State = strings.TrimSpace(parts[0])
		if h := strings.TrimSpace(parts[1]); h != "-" {
			d.Health = h
		}
		d.ExitCode, _ = strconv.Atoi(strings.TrimSpace(parts[2]))
		d.OOMKilled = strings.TrimSpace(parts[3]) == "true"
		d.RestartCount, _ = strconv.Atoi(strings.TrimSpace(parts[4]))
		d.StartedAt = strings.TrimSpace(parts[5])
		d.FinishedAt = strings.TrimSpace(parts[6])
		if limit, err := strconv.ParseInt(strings.TrimSpace(parts[7]), 10, 64); err == nil && limit > 0 {
			d.MemoryLimitMB = int(limit / 1024 / 1024)
		}
	} else {
		d.Error = "unexpected inspect output: " + truncateStr(line, 200)
	}

	// Live resource usage only exists while the container is up.
	if d.State == "running" {
		if statOut, err := runner.RunShell(ctx,
			fmt.Sprintf(`docker stats --no-stream --format '{{.CPUPerc}}\t{{.MemUsage}}' %s 2>/dev/null`, name)); err == nil {
			if sp := strings.Split(strings.TrimSpace(string(statOut)), "\t"); len(sp) >= 2 {
				d.CPUPercent = strings.TrimSpace(sp[0])
				// "123.4MiB / 512MiB" → used MB
				if used := strings.TrimSpace(strings.Split(sp[1], "/")[0]); used != "" {
					d.MemoryUsageMB = parseDockerSizeMB(used)
				}
			}
		}
	}

	if logOut, err := runner.RunShell(ctx,
		fmt.Sprintf("docker logs --tail %d --timestamps %s 2>&1", logLines, name)); err == nil {
		d.Logs = strings.TrimSpace(string(logOut))
	}
	return d
}

// parseDockerSizeMB converts docker's human sizes ("123.4MiB", "1.2GiB") to MB.
func parseDockerSizeMB(s string) int {
	s = strings.TrimSpace(s)
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "GiB"), strings.HasSuffix(s, "GB"):
		mult = 1024
	case strings.HasSuffix(s, "KiB"), strings.HasSuffix(s, "kB"):
		mult = 1.0 / 1024
	}
	num := strings.TrimRight(s, "aAbBGgiIkKmMtT")
	v, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0
	}
	return int(v * mult)
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// SweepCrashedContainers finds projects marked 'running' whose containers
// have given up (exited after exhausting their on-failure restart budget, or
// dead) and flips their status to 'crashed' so the dashboard tells the truth
// and the owner can see logs + redeploy. Called periodically from main.
func (e *Engine) SweepCrashedContainers(ctx context.Context) {
	projects, err := e.db.ListRunningProjects(ctx)
	if err != nil {
		e.log.Warn().Err(err).Msg("crash sweep: list running projects failed")
		return
	}
	// One `docker ps -a` per host (not one docker inspect per project): the
	// per-project SSH logins were a large share of a worker's load average.
	byHost := map[string][]*db.Project{}
	for i := range projects {
		p := &projects[i]
		// A container we deliberately stopped for idleness is 'exited' but NOT
		// crashed — skip it so sleep/wake doesn't trip the crash detector.
		if e.idle != nil && e.idle.isSleeping(p.ID) {
			continue
		}
		byHost[p.WorkerServerID] = append(byHost[p.WorkerServerID], p)
	}
	for _, group := range byHost {
		runner := e.getRunner(ctx, group[0])
		out, err := runner.RunShell(ctx, "docker ps -a --filter name=^sm- --format '{{.Names}}|{{.State}}' 2>/dev/null")
		if err != nil && len(out) == 0 {
			continue // host unreachable — worker health monitor handles that
		}
		states := map[string]string{}
		for _, line := range strings.Split(string(out), "\n") {
			if name, st, ok := strings.Cut(strings.TrimSpace(line), "|"); ok {
				states[name] = st
			}
		}
		for _, p := range group {
			containerName := fmt.Sprintf("sm-%s", p.ID[:8])
			state := states[containerName] // "" when missing — not a crash
			if state != "exited" && state != "dead" {
				continue
			}
			e.handleStoppedContainer(ctx, runner, p, containerName)
		}
	}
}

// containerExit is how a stopped container ended, read from docker inspect.
type containerExit struct {
	ID           string
	ExitCode     int
	OOMKilled    bool
	RestartCount int
	StartedAt    time.Time
	FinishedAt   time.Time
	Error        string
	MemoryBytes  int64
	// OOMKills are memory-limit kills of this container in the run-up to the
	// stop. Docker's OOMKilled flag only describes the LAST run, so an app
	// that ran out of memory and then failed to boot on restart looked like a
	// plain crash ("OOM-killed: false") — clawbet, 2026-12-02.
	OOMKills []time.Time
	// PlanMaxMemoryMB is the owner's plan ceiling, for the "raise it" hint.
	PlanMaxMemoryMB int
}

// oomLookback is how far before the stop we look for memory kills: long
// enough to cover a whole restart loop, short enough not to blame an old one.
const oomLookback = 30 * time.Minute

// recentOOMKills finds memory-limit kills of the container from Docker's own
// event log and the kernel log (Docker keeps only recent events, the kernel
// log survives longer). Times are deduplicated.
func recentOOMKills(ctx context.Context, runner *Runner, x *containerExit) []time.Time {
	end := x.FinishedAt
	if end.IsZero() {
		end = time.Now()
	}
	since := end.Add(-oomLookback).Unix()
	until := end.Add(time.Minute).Unix()
	id := x.ID
	if len(id) < 12 || strings.ContainsAny(id, " '\";|&$`") {
		return nil
	}
	cmd := fmt.Sprintf(`docker events --since %d --until %d --filter container=%s --filter event=oom --format 'D {{.Time}}' 2>/dev/null; `+
		`journalctl -k --since @%d --until @%d --no-pager -o short-unix 2>/dev/null | grep 'oom-kill:' | grep %s | awk '{print "K", $1}'`,
		since, until, id, since, until, id[:12])
	out, err := runner.RunShell(ctx, cmd)
	if err != nil && len(out) == 0 {
		return nil
	}
	var kills []time.Time
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		sec, err := strconv.ParseFloat(f[1], 64)
		if err != nil || sec <= 0 {
			continue
		}
		t := time.Unix(int64(sec), 0).UTC()
		dup := false
		for _, k := range kills {
			if d := k.Sub(t); d > -5*time.Second && d < 5*time.Second {
				dup = true
				break
			}
		}
		if !dup {
			kills = append(kills, t)
		}
	}
	sort.Slice(kills, func(i, j int) bool { return kills[i].Before(kills[j]) })
	return kills
}

// ranOutOfMemory: the last run, or one shortly before it, hit the memory limit.
func (x *containerExit) ranOutOfMemory() bool {
	return x.OOMKilled || len(x.OOMKills) > 0
}

func inspectExit(ctx context.Context, runner *Runner, name string) (*containerExit, error) {
	out, err := runner.RunShell(ctx, "docker inspect -f '{{.Id}}|{{.State.ExitCode}}|{{.State.OOMKilled}}|{{.RestartCount}}|{{.State.StartedAt}}|{{.State.FinishedAt}}|{{.HostConfig.Memory}}|{{.State.Error}}' "+shellQuote(name)+" 2>/dev/null")
	if err != nil {
		return nil, err
	}
	f := strings.SplitN(strings.TrimSpace(string(out)), "|", 8)
	if len(f) < 8 {
		return nil, fmt.Errorf("unexpected inspect output %q", strings.TrimSpace(string(out)))
	}
	x := &containerExit{ID: f[0], OOMKilled: f[2] == "true", Error: f[7]}
	x.ExitCode, _ = strconv.Atoi(f[1])
	x.RestartCount, _ = strconv.Atoi(f[3])
	x.StartedAt, _ = time.Parse(time.RFC3339Nano, f[4])
	x.FinishedAt, _ = time.Parse(time.RFC3339Nano, f[5])
	x.MemoryBytes, _ = strconv.ParseInt(f[6], 10, 64)
	return x, nil
}

// restartBudget mirrors the `--restart on-failure:5` every app runs with.
const restartBudget = 5

// externalStop reports whether the process was ended by a signal from outside
// the app (SIGTERM 143 / SIGKILL 137 without an OOM kill) before Docker's
// restart policy ever kicked in — e.g. a host reboot or a Docker restart,
// after which on-failure containers are not brought back.
func (x *containerExit) externalStop() bool {
	return !x.ranOutOfMemory() && x.RestartCount == 0 && (x.ExitCode == 143 || x.ExitCode == 137)
}

// describe is the owner-facing explanation of why the container stopped.
func (x *containerExit) describe() string {
	var b strings.Builder
	limitMB := int(x.MemoryBytes / (1 << 20))
	switch {
	case x.ranOutOfMemory():
		b.WriteString("Out of memory: your project reached its memory limit")
		if limitMB > 0 {
			fmt.Fprintf(&b, " of %d MB", limitMB)
		}
		b.WriteString(" and was killed")
		switch n := len(x.OOMKills); {
		case n == 1:
			fmt.Fprintf(&b, " at %s UTC", x.OOMKills[0].Format("15:04:05"))
		case n > 1:
			fmt.Fprintf(&b, " %d times (first at %s UTC)", n, x.OOMKills[0].Format("15:04:05"))
		}
		b.WriteString(".")
		if !x.OOMKilled && x.RestartCount > 0 {
			// The memory kill started it; the restarts then failed for their own
			// reason (shown in the output below).
			fmt.Fprintf(&b, " It was restarted automatically but crashed %d times in a row afterwards (see the output below), so it was stopped.", x.RestartCount+1)
		}
		b.WriteString("\nTo fix: ")
		if x.PlanMaxMemoryMB > limitMB && limitMB > 0 {
			fmt.Fprintf(&b, "raise Memory in the project's Settings (your plan allows up to %d MB), or ", x.PlanMaxMemoryMB)
		} else {
			b.WriteString("upgrade your plan for a higher memory ceiling, or ")
		}
		b.WriteString("reduce how much memory the app uses.")
	case x.RestartCount >= restartBudget:
		fmt.Fprintf(&b, "Crashed %d times in a row (restarted automatically %d times), so it was stopped.", x.RestartCount+1, x.RestartCount)
	case x.ExitCode == 0:
		b.WriteString("The app's process exited on its own (exit code 0). A web app must keep running — check that your start command starts a server rather than a one-off script.")
	case x.ExitCode == 143:
		b.WriteString("Stopped by SIGTERM from outside the app (exit code 143).")
	case x.ExitCode == 137:
		b.WriteString("Killed by SIGKILL from outside the app (exit code 137), not by the app's memory limit.")
	default:
		fmt.Fprintf(&b, "Exited with code %d.", x.ExitCode)
	}
	oom := "no"
	if x.ranOutOfMemory() {
		oom = "yes"
		if len(x.OOMKills) > 1 {
			oom = fmt.Sprintf("yes (%d×)", len(x.OOMKills))
		}
	}
	fmt.Fprintf(&b, "\nExit code: %d · Out of memory: %s", x.ExitCode, oom)
	if limitMB > 0 {
		fmt.Fprintf(&b, " · Memory limit: %d MB", limitMB)
	}
	fmt.Fprintf(&b, " · Automatic restarts: %d/%d", x.RestartCount, restartBudget)
	if !x.StartedAt.IsZero() && !x.FinishedAt.IsZero() && x.FinishedAt.After(x.StartedAt) {
		fmt.Fprintf(&b, " · Last run: %s (stopped %s UTC)", x.FinishedAt.Sub(x.StartedAt).Round(time.Second), x.FinishedAt.UTC().Format("2006-01-02 15:04:05"))
	}
	if x.Error != "" {
		fmt.Fprintf(&b, "\nDocker error: %s", x.Error)
	}
	return b.String()
}

// autoRestarts limits recovery from external stops to one per project per
// hour, so something that keeps killing an app ends up reported as a crash
// instead of being restarted forever.
var autoRestarts sync.Map // projectID → time.Time of last auto-restart

// handleStoppedContainer decides what an exited/dead container means and acts:
// skip it when it's ours (asleep, mid-deploy, a replaced blue-green container),
// restart it after an external stop, otherwise mark the project crashed with
// the real exit reason and the app's last output persisted in its logs.
func (e *Engine) handleStoppedContainer(ctx context.Context, runner *Runner, p *db.Project, containerName string) {
	// Re-check with fresh state: the project list was read before `docker ps`.
	if e.idle != nil && e.idle.isSleeping(p.ID) {
		return
	}
	if v, ok := e.deployLocks.Load(p.ID); ok {
		mu := v.(*sync.Mutex)
		if !mu.TryLock() {
			return // a deploy is swapping containers right now
		}
		mu.Unlock()
	}
	fresh, err := e.db.GetProject(ctx, p.ID)
	if err != nil || fresh == nil || fresh.Status != "running" {
		return
	}
	x, err := inspectExit(ctx, runner, containerName)
	if err != nil {
		e.log.Warn().Err(err).Str("container", containerName).Msg("crash sweep: inspect failed")
		return
	}
	// Blue-green cutover: the old container is stopped before it's removed and
	// the new one renamed in. If the stopped container isn't the one the
	// project currently runs, it's the replaced version, not a crash.
	if fresh.ContainerID != "" && !strings.HasPrefix(x.ID, fresh.ContainerID) {
		return
	}

	if !x.OOMKilled {
		x.OOMKills = recentOOMKills(ctx, runner, x)
	}
	if u, uerr := e.db.GetUserByID(ctx, fresh.UserID); uerr == nil && u != nil {
		if pl, perr := e.db.GetPlanLimits(ctx, u.Plan); perr == nil && pl != nil {
			x.PlanMaxMemoryMB = pl.MaxMemoryMB
		}
	}

	logs := ""
	if lout, lerr := runner.RunShell(ctx, "docker logs --tail 40 --timestamps "+shellQuote(containerName)+" 2>&1"); lerr == nil {
		logs = strings.TrimSpace(string(lout))
	}

	if x.externalStop() {
		last, seen := autoRestarts.Load(p.ID)
		if !seen || time.Since(last.(time.Time)) > time.Hour {
			if _, serr := runner.Run(ctx, "docker", "start", containerName); serr == nil {
				autoRestarts.Store(p.ID, time.Now())
				e.logMsg(ctx, p.ID, "Container was stopped from outside the app (most likely a server or Docker restart) and has been restarted automatically.\n"+x.describe(), "event")
				e.log.Warn().Str("project", fresh.Name).Str("container", containerName).Int("exit", x.ExitCode).Msg("crash sweep: restarted externally stopped container")
				return
			}
		}
	}

	reason := x.describe()
	e.db.UpdateProjectStatus(ctx, p.ID, "crashed", fresh.ContainerID, fresh.ContainerPort)
	msg := "App stopped and is offline. " + reason + "\nRedeploy after fixing the cause."
	if logs != "" {
		// Persisted here so the output survives the container being replaced
		// by the next deploy (Live Logs only shows the current container).
		msg += "\n\nLast output before it stopped:\n" + trimLogs(logs, 4000)
	}
	e.logMsg(ctx, p.ID, msg, "error")
	e.log.Warn().Str("project", fresh.Name).Str("container", containerName).Int("exit", x.ExitCode).Bool("oom", x.ranOutOfMemory()).Int("oom_kills", len(x.OOMKills)).Int("restarts", x.RestartCount).Msg("crash sweep: marked project crashed")
	// Notify the owner (Railway-style). Fires once: the project leaves the
	// 'running' set after this, so the sweep won't re-email it.
	subject := fmt.Sprintf("Your app crashed — %s is offline", fresh.Name)
	if x.ranOutOfMemory() {
		subject = fmt.Sprintf("%s ran out of memory and is offline", fresh.Name)
	}
	// Reason first and the log tail kept short, so the email (which shows the
	// last ~1800 bytes) never cuts the reason off.
	go e.sendDeployFailedEmail(fresh, reason+"\n\n"+trimLogs(logs, 1200), subject, true)
}

// LogStreamCmd returns an *exec.Cmd (not yet started) that streams live
// docker logs for project from wherever its container actually lives —
// locally for platform projects, over SSH for BYOC.
func (e *Engine) LogStreamCmd(ctx context.Context, project *db.Project) *exec.Cmd {
	containerName := fmt.Sprintf("sm-%s", project.ID[:8])
	return e.getRunner(ctx, project).StreamLogsCmd(ctx, containerName)
}

// ShellExecCmd returns an *exec.Cmd (not started) that opens an interactive
// shell inside project's running container, wherever it lives (local for
// platform projects, over SSH for BYOC). The bool reports whether the caller
// must wrap it in a local PTY. See Runner.ExecShellCmd.
func (e *Engine) ShellExecCmd(ctx context.Context, project *db.Project) (*exec.Cmd, bool) {
	containerName := fmt.Sprintf("sm-%s", project.ID[:8])
	return e.getRunner(ctx, project).ExecShellCmd(ctx, containerName)
}

// GetProjectPort returns the container port for a deployed project by subdomain.
func (e *Engine) GetProjectPort(subdomain string) (int, bool) {
	_, port, _, ok := e.GetProjectRouting(subdomain)
	return port, ok
}

// GetProjectRouting returns (serverHost, port, projectID, ok).
// serverHost is "" for platform-local projects; for BYOC projects it's the
// remote VPS IP so the proxy can forward directly instead of trying localhost.
func (e *Engine) GetProjectRouting(subdomain string) (string, int, string, bool) {
	ctx := context.Background()
	rows, err := e.db.Pool.Query(ctx,
		`SELECT p.container_port, p.id,
		        CASE WHEN ws.is_local OR ws.host IN ('localhost', '127.0.0.1', '') THEN ''
		             ELSE COALESCE(ws.host, '') END AS server_host
		 FROM projects p
		 LEFT JOIN worker_servers ws ON ws.id = p.worker_server_id
		 WHERE p.subdomain = $1 AND p.status IN ('running', 'building') AND p.container_port > 0`,
		subdomain,
	)
	if err != nil {
		return "", 0, "", false
	}
	defer rows.Close()
	if rows.Next() {
		var port int
		var id, serverHost string
		rows.Scan(&port, &id, &serverHost)
		return serverHost, port, id, port > 0
	}
	rows.Close()

	// Fall back to multi-service sibling subdomains (<projectsub>-<svc>). These
	// live in service_routes and point at the host port the service was last
	// published on; only resolvable while the parent project is up.
	srRows, err := e.db.Pool.Query(ctx,
		`SELECT sr.host_port, sr.project_id,
		        CASE WHEN ws.is_local OR ws.host IN ('localhost', '127.0.0.1', '') THEN ''
		             ELSE COALESCE(ws.host, '') END AS server_host
		   FROM service_routes sr
		   JOIN projects p ON p.id = sr.project_id
		   LEFT JOIN worker_servers ws ON ws.id = p.worker_server_id
		  WHERE sr.subdomain = $1
		    AND p.status IN ('running', 'building')
		    AND sr.host_port > 0`,
		subdomain,
	)
	if err != nil {
		return "", 0, "", false
	}
	defer srRows.Close()
	if srRows.Next() {
		var port int
		var id, serverHost string
		srRows.Scan(&port, &id, &serverHost)
		return serverHost, port, id, port > 0
	}
	return "", 0, "", false
}

func (e *Engine) registerRoute(subdomain string, port int) {
	e.log.Info().Str("subdomain", subdomain).Int("port", port).Msg("route registered")
}

func (e *Engine) logMsg(ctx context.Context, projectID, message, level string) {
	e.db.AddDeployLog(ctx, projectID, message, level)
	e.log.Info().Str("project", projectID).Str("level", level).Msg(message)
}

// fireWebhooks delivers a deploy event to all of the project owner's enabled
// webhooks. Best-effort; call in a goroutine so delivery never blocks a deploy.
func (e *Engine) fireWebhooks(project *db.Project, event, status string) {
	ctx := context.Background()
	hooks, err := e.db.GetEnabledWebhooks(ctx, project.UserID)
	if err != nil || len(hooks) == 0 {
		return
	}
	payload := map[string]interface{}{
		"event":     event,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"project": map[string]interface{}{
			"id":        project.ID,
			"name":      project.Name,
			"subdomain": project.Subdomain,
			"url":       fmt.Sprintf("https://%s.%s", project.Subdomain, e.AppDomain),
			"status":    status,
		},
	}
	for _, wh := range hooks {
		code := notify.DeliverWebhook(wh.URL, wh.Secret, payload)
		e.db.RecordWebhookDelivery(ctx, wh.ID, code)
	}
}

// sendDeployFailedEmail emails the project owner when a new container fails to
// pass the health check. Best-effort; must be called in a goroutine.
func (e *Engine) sendDeployFailedEmail(project *db.Project, crashLogs, subject string, crashed bool) {
	// In-app notification (bell feed) — independent of whether email is wired up.
	_ = e.db.CreateNotification(context.Background(), project.UserID, "error", subject,
		notificationSummary(crashLogs, crashed), "/projects/"+project.ID)

	if e.emailSvc == nil {
		return
	}
	ctx := context.Background()
	user, err := e.db.GetUserByID(ctx, project.UserID)
	if err != nil || user == nil {
		e.log.Warn().Str("project", project.ID).Msg("deploy-failed email: could not load user")
		return
	}
	if e.db.EmailOptedOut(ctx, project.UserID, db.EmailKindDeployFailed) {
		return // muted in Notifications → Email (the in-app alert above still lands)
	}
	projectURL := fmt.Sprintf("%s/projects/%s", notify.AppURL, project.ID)
	logsURL := fmt.Sprintf("%s/projects/%s/logs", notify.AppURL, project.ID)
	unsub := ""
	if e.UnsubURL != nil {
		unsub = e.UnsubURL(project.UserID, db.EmailKindDeployFailed)
	}
	body := notify.DeployFailedEmailWith(project.Name, projectURL, logsURL, crashLogs, unsub, crashed)
	if err := e.emailSvc.SendOneWith(user.Email, subject, body, notify.SendOptions{ListUnsubscribe: unsub}); err != nil {
		e.log.Warn().Err(err).Str("to", user.Email).Str("project", project.ID).Msg("deploy-failed email send failed")
	}
}

// --- Helpers ---

// detectFramework auto-detects the project framework from files.
func (e *Engine) detectFramework(dir string) string {
	if fileExists(dir + "/Dockerfile") {
		return "docker"
	}
	return e.detectFrameworkIgnoreDocker(dir)
}

// detectFrameworkIgnoreDocker is like detectFramework but never returns "docker"
// for the Dockerfile case — used when build_mode=ignore_dockerfile so we fall
// back to our auto-generated Dockerfile instead of the repo's.
func (e *Engine) detectFrameworkIgnoreDocker(dir string) string {
	if fileExists(dir+"/next.config.js") || fileExists(dir+"/next.config.ts") || fileExists(dir+"/next.config.mjs") {
		return "nextjs"
	}
	if fileExists(dir + "/package.json") {
		// next.config.* is optional in Next.js 14+ — check package.json deps too
		if data, err := os.ReadFile(dir + "/package.json"); err == nil {
			if strings.Contains(string(data), `"next"`) {
				return "nextjs"
			}
		}
		return "node"
	}
	if fileExists(dir+"/requirements.txt") || fileExists(dir+"/Pipfile") {
		return "python"
	}
	if fileExists(dir + "/go.mod") {
		return "docker"
	}
	if fileExists(dir+"/index.html") || hasAnyFile(dir, "*.html") {
		return "static"
	}
	return "node"
}

// detectAllExposedPorts returns all EXPOSE ports from a Dockerfile.
func detectAllExposedPorts(dockerfilePath string) []int {
	f, err := os.Open(dockerfilePath)
	if err != nil {
		return nil
	}
	defer f.Close()

	re := regexp.MustCompile(`\d+`)
	scanner := bufio.NewScanner(f)
	var ports []int

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(strings.ToUpper(line), "EXPOSE") {
			for _, match := range re.FindAllString(line, -1) {
				if p, err := strconv.Atoi(match); err == nil && p > 0 {
					ports = append(ports, p)
				}
			}
		}
	}
	return ports
}

// detectExposedPort reads the Dockerfile and finds the first EXPOSE port.
func detectExposedPort(dockerfilePath string) int {
	f, err := os.Open(dockerfilePath)
	if err != nil {
		return 3000 // default
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	re := regexp.MustCompile(`(?i)^EXPOSE\s+(\d+)`)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if matches := re.FindStringSubmatch(line); len(matches) > 1 {
			if port, err := strconv.Atoi(matches[1]); err == nil {
				return port
			}
		}
	}
	return 3000
}

// checkContainerHealth checks if a container is running (not restarting).
func (e *Engine) checkContainerHealth(name string) bool {
	output, err := exec.Command("docker", "inspect", "--format", "{{.State.Status}}", name).Output()
	if err != nil {
		return false
	}
	status := strings.TrimSpace(string(output))
	return status == "running"
}

// getContainerLogs returns the last N lines of container logs.
func getContainerLogs(name string, lines int) string {
	output, _ := exec.Command("docker", "logs", "--tail", strconv.Itoa(lines), name).CombinedOutput()
	return strings.TrimSpace(string(output))
}

// extractBuildError extracts the meaningful error from Docker build output.
// ensureBuildx returns the name of a persistent, memory-limited BuildKit builder
// on the given runner (creating it once if missing), or "" if buildx isn't
// available — in which case the caller falls back to the legacy `docker build`.
//
// Why a docker-container builder: BuildKit gives us cache mounts (persistent
// npm/pip download caches → fast even on clean builds) and parallel stages, but
// the default docker driver ignores --memory. A container-driver builder can be
// memory-capped at creation, and because only one build runs platform-wide at a
// time (buildLimiter), that cap IS the effective per-build ceiling — so we keep
// host protection while gaining BuildKit's speed. The builder persists so its
// layer + mount caches survive across builds.
func (e *Engine) ensureBuildx(ctx context.Context, runner *Runner, minMB int) string {
	const name = "deployzy-bk"
	out, err := runner.RunShell(ctx, "docker buildx version >/dev/null 2>&1 && echo OK || echo NO")
	if err != nil || !strings.Contains(string(out), "OK") {
		return "" // no buildx → legacy build
	}
	// Already created?
	if chk, _ := runner.RunShell(ctx, "docker buildx inspect "+name+" >/dev/null 2>&1 && echo EXISTS || echo NO"); strings.Contains(string(chk), "EXISTS") {
		return name
	}
	// Size the builder generously but leave a host reserve. A too-tight cap is
	// what OOM-killed heavy image exports before.
	memMB := minMB
	if memMB < 4096 {
		memMB = 4096
	}
	if avail := availableMemoryMB(ctx, runner); avail > 0 && memMB > avail-1024 {
		memMB = avail - 1024
	}
	if memMB < 2048 {
		return "" // not enough headroom for a container builder; use legacy
	}
	create := fmt.Sprintf(
		"docker buildx create --name %s --driver docker-container --driver-opt memory=%dm --driver-opt memory-swap=%dm >/dev/null 2>&1 && docker buildx inspect --bootstrap %s >/dev/null 2>&1 && echo CREATED || echo FAIL",
		name, memMB, memMB, name)
	res, err := runner.RunShell(ctx, create)
	if err != nil || !strings.Contains(string(res), "CREATED") {
		return "" // creation failed → legacy build
	}
	return name
}

// isContainerdCorruption reports whether a build failure is the containerd
// content-store commit error that follows an OOM-killed / racy layer export —
// an infrastructure hiccup that a prune + higher-memory retry recovers from,
// not a code bug the self-repair loop should try to "fix".
func isContainerdCorruption(output string) bool {
	low := strings.ToLower(output)
	return (strings.Contains(low, "failed to commit") && strings.Contains(low, "no such file or directory")) ||
		strings.Contains(low, "failed to export layer") ||
		strings.Contains(low, "mount callback failed") ||
		strings.Contains(low, "creatediff")
}

func extractBuildError(output string) string {
	// Strip ANSI colour codes first — the raw captured tail retains them, and we
	// don't want escape sequences leaking into the "Build failed:" headline.
	output = ansiRE.ReplaceAllString(output, "")
	lines := strings.Split(output, "\n")
	// Find lines with "error", "ERROR", "failed", "FAILED"
	var errorLines []string
	for _, line := range lines {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "not found") {
			errorLines = append(errorLines, strings.TrimSpace(line))
		}
	}
	if len(errorLines) > 0 {
		// Return last 3 error lines
		start := len(errorLines) - 3
		if start < 0 {
			start = 0
		}
		return strings.Join(errorLines[start:], "\n")
	}
	// Fallback: last 5 lines
	start := len(lines) - 5
	if start < 0 {
		start = 0
	}
	return strings.Join(lines[start:], "\n")
}

// availableMemoryMB returns MemAvailable (MB) on the host that will run the
// build — the primary for local deploys, or the assigned BYOC server via SSH.
// Returns 0 when it can't be probed (callers then fail open, not closed).
func availableMemoryMB(ctx context.Context, runner *Runner) int {
	out, err := runner.RunShell(ctx, `awk '/MemAvailable/{print int($2/1024)}' /proc/meminfo`)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// hostCPUs returns the number of CPU cores on the build host (0 if unknown).
func hostCPUs(ctx context.Context, runner *Runner) int {
	out, err := runner.RunShell(ctx, "nproc")
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// hostLoad1 returns the host's 1-minute load average (the first field of
// /proc/loadavg), or 0 if it can't be read. Used to make the build CPU throttle
// load-aware so idle hosts build at full speed.
func hostLoad1(ctx context.Context, runner *Runner) float64 {
	out, err := runner.RunShell(ctx, "cat /proc/loadavg")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

// buildCPUFlags returns docker-build CPU-limit flags that leave headroom so a
// from-scratch build can't pin the host and starve the still-running old
// container + proxy (which would 502 the live site during a redeploy). On a
// multi-core host it leaves one full core free; on a 1-core host it shares the
// core (build ~60%, serving ~40%). --cpu-shares further deprioritises the build
// under contention. Empty when the core count is unknown.
func buildCPUFlags(cores int) string {
	if cores <= 0 {
		return ""
	}
	quota := (cores - 1) * 100000 // leave one whole core for serving
	if cores <= 1 {
		quota = 60000 // single-core host: 60% to the build, 40% stays for serving
	}
	return fmt.Sprintf("--cpu-period=100000 --cpu-quota=%d --cpu-shares=512 ", quota)
}

// runtimeCPUPolicy converts a steady CPU allocation into a burst-friendly
// runtime policy for the app container.
//
// The old behaviour set a hard `--cpus` quota, which forbade an app from ever
// touching idle cores — wasteful, since idle apps use ~0 CPU and the cores just
// sat empty. Instead we return:
//   - shares: a `--cpu-shares` *priority weight* proportional to the allocation.
//     It only matters under contention, and it makes higher-tier (more-CPU)
//     apps win when the box is busy — so paid customers keep their edge.
//   - burst: a generous `--cpus` *ceiling* an app may reach when cores are idle.
//     A 0.25-vCPU free app can grab a whole core at quiet times, then yield when
//     neighbours wake up. Bounded so one app can't monopolise a big host.
//
// When the user pinned an explicit CPU size (advanced settings) we honour it as
// a hard cap — no surprise bursting. RAM is never affected; it stays a hard cap.
//
// hostCores is the number of cores on the target host (from nproc); the burst
// ceiling is clamped to it because Docker rejects a `--cpus` value greater than
// the machine's core count ("range of CPUs is from 0.01 to N"). 0 means unknown,
// in which case we assume a single core to stay safe.
func runtimeCPUPolicy(cpus float64, userPinned bool, hostCores int) (shares int, burst float64) {
	if cpus <= 0 {
		cpus = 0.5
	}
	shares = int(cpus * 1024) // 1 vCPU == the docker default weight of 1024
	if shares < 128 {
		shares = 128
	}
	// The most a container may ever be granted on this host.
	maxOnHost := float64(hostCores)
	if hostCores <= 0 {
		maxOnHost = 1.0 // unknown → be conservative, never exceed one core
	}
	if userPinned {
		if cpus > maxOnHost {
			cpus = maxOnHost // even an explicit size can't exceed the host
		}
		return shares, cpus // explicit size chosen by the user — respect it
	}
	burst = cpus * 4 // let apps burst to ~4x their steady share into idle cores
	if burst < 1.0 {
		burst = 1.0 // even a 0.25 free app can use a whole core when it's quiet
	}
	if burst > 4.0 {
		burst = 4.0 // but never let a single app swallow a large host
	}
	if burst > maxOnHost {
		burst = maxOnHost // ...and never exceed what the host physically has
	}
	if burst < cpus && cpus <= maxOnHost {
		burst = cpus
	}
	return shares, burst
}

// planResourceCeiling returns (max_memory_mb, max_cpus) for a user's plan, or
// (0, 0) for "unlimited" (admin / -1 sentinel) so the caller skips clamping.
func (e *Engine) planResourceCeiling(ctx context.Context, userID string) (int, float64) {
	if userID == "" {
		return 0, 0
	}
	if isAdmin, _ := e.db.IsUserAdmin(ctx, userID); isAdmin {
		return 0, 0
	}
	user, err := e.db.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return 0, 0
	}
	limits, err := e.db.GetPlanLimits(ctx, user.Plan)
	if err != nil || limits == nil {
		return 0, 0
	}
	memMax, cpuMax := limits.MaxMemoryMB, limits.MaxCPUs
	if db.Unlimited(memMax) {
		memMax = 0
	}
	if cpuMax < 0 {
		cpuMax = 0
	}
	return memMax, cpuMax
}

// isValidCommitSHA accepts only hex strings (7-64 chars) — anything else
// would be a shell injection attempt when interpolated into `git checkout`.
var validCommitSHARe = regexp.MustCompile(`^[a-fA-F0-9]{7,64}$`)

func isValidCommitSHA(s string) bool {
	return validCommitSHARe.MatchString(s)
}

// notificationSummary is the one-line bell preview: for a crash, the reason
// (the first line); for a failed deploy, the end of the log, where the error is.
func notificationSummary(s string, crashed bool) string {
	s = strings.TrimSpace(s)
	if crashed {
		if i := strings.IndexByte(s, '\n'); i > 0 {
			s = s[:i]
		}
		if len(s) > 220 {
			s = s[:217] + "…"
		}
		return s
	}
	if len(s) > 200 {
		s = "…" + strings.TrimSpace(s[len(s)-200:])
	}
	return s
}

// trimLogs truncates a log string to at most n characters, keeping the tail
// (where errors usually are).
func trimLogs(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "... (truncated) ...\n" + s[len(s)-n:]
}

// waitForHealthy polls the project until it's healthy, or returns false on timeout.
// If a health_check_path is configured we HTTP-probe the host port; otherwise we
// fall back to the previous behaviour of "container is in 'running' state after 5s".
func (e *Engine) waitForHealthy(ctx context.Context, project *db.Project, runner *Runner, containerName string, hostPort int) bool {
	deadline := time.Now().Add(60 * time.Second)

	// Quick sanity: if the container exited within the first 2s, no point polling HTTP.
	time.Sleep(2 * time.Second)
	statusOut, _ := runner.Run(ctx, "docker", "inspect", "--format", "{{.State.Status}}", containerName)
	status := strings.TrimSpace(string(statusOut))
	if status != "running" {
		return false
	}

	// No path configured → keep the old, lenient "container still up after 5s" behaviour.
	if project.HealthCheckPath == "" {
		time.Sleep(3 * time.Second) // total ~5s, matches previous behaviour
		statusOut, _ := runner.Run(ctx, "docker", "inspect", "--format", "{{.State.Status}}", containerName)
		return strings.TrimSpace(string(statusOut)) == "running"
	}

	// HTTP health check: poll the path until it responds 2xx or we run out of time.
	e.logMsg(ctx, project.ID, fmt.Sprintf("Health-checking %s ...", project.HealthCheckPath), "deploy")
	healthClient := &http.Client{Timeout: 3 * time.Second}
	url := fmt.Sprintf("http://%s:%d%s", runner.Host(), hostPort, project.HealthCheckPath)

	for time.Now().Before(deadline) {
		// Abort fast if the container has already crashed.
		statusOut, _ := runner.Run(ctx, "docker", "inspect", "--format", "{{.State.Status}}", containerName)
		if strings.TrimSpace(string(statusOut)) != "running" {
			return false
		}
		resp, err := healthClient.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				e.logMsg(ctx, project.ID, fmt.Sprintf("Health check passed (%d)", resp.StatusCode), "deploy")
				return true
			}
		}
		time.Sleep(2 * time.Second)
	}

	e.logMsg(ctx, project.ID, "Health check timed out after 60s", "error")
	return false
}

// maskToken hides tokens in URLs for logging.
func maskToken(url string) string {
	if idx := strings.Index(url, "@"); idx > 0 {
		prefix := url[:strings.Index(url, "://")+3]
		suffix := url[idx:]
		return prefix + "***" + suffix
	}
	return url
}

// isPortInUse checks if a port is already in use on the local host.
func isPortInUse(port int) bool {
	output, _ := exec.Command("ss", "-tlnp", fmt.Sprintf("sport = :%d", port)).Output()
	return strings.Contains(string(output), strconv.Itoa(port))
}

// isPortInUseOn checks if a port is in use on whichever host the runner targets
// (local platform or remote BYOC server). This prevents assigning a port that's
// already taken on the BYOC host — isPortInUse alone can't see remote ports.
func isPortInUseOn(ctx context.Context, runner *Runner, port int) bool {
	portStr := strconv.Itoa(port)
	out, err := runner.RunShell(ctx, "ss -tlnp sport = :"+portStr+" 2>/dev/null")
	if err != nil {
		// Fall back to local check when the remote probe fails.
		return isPortInUse(port)
	}
	return strings.Contains(string(out), portStr)
}

// fileExists checks if a file exists.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// hasAnyFile returns true if at least one file matching `pattern` exists
// directly inside `dir`. Used so a repo with only foo.html (no index.html)
// still gets classified as "static" during auto-detect.
func hasAnyFile(dir, pattern string) bool {
	matches, _ := filepath.Glob(filepath.Join(dir, pattern))
	return len(matches) > 0
}

// generateDockerfile creates a Dockerfile based on framework.
func (e *Engine) generateDockerfile(project *db.Project, framework string) string {
	// Node version (default 20)
	nodeVer := "20"
	if project.NodeVersion != "" {
		nodeVer = project.NodeVersion
	}

	// Prisma push snippet — reused by node + nextjs
	prismaPush := `if [ -d "prisma" ] && [ -n "$DATABASE_URL" ]; then echo "[serverme] pushing Prisma schema..."; npx prisma db push --accept-data-loss || echo "[serverme] prisma db push failed — continuing anyway"; fi`

	switch framework {
	case "nextjs":
		installCmd := project.InstallCmd
		if installCmd == "" {
			installCmd = "npm ci --prefer-offline"
		}
		buildCmd := project.BuildCmd
		if buildCmd == "" {
			buildCmd = "npm run build"
		}
		startCmd := project.StartCmd
		if startCmd == "" {
			startCmd = "npm start"
		}
		return fmt.Sprintf(`FROM node:%s-alpine
WORKDIR /app
%s
COPY package*.json ./
RUN %s%s
COPY . .
RUN if [ -d "prisma" ]; then npx prisma generate; fi
ENV NODE_OPTIONS="--max-old-space-size=1536"
ENV NEXT_STATIC_GENERATION_TIMEOUT=120
RUN %s%s
EXPOSE 3000
CMD sh -c '%s && %s'`, nodeVer, npmQuietEnv, npmCacheMount(project.InstallCmd), installCmd, buildCacheMount(project.ID, "/app/.next/cache"), buildCmd, prismaPush, startCmd)

	case "node":
		// Install full deps (incl. dev) so TypeScript, bundlers, prisma, etc.
		// are available for the build step. `--ignore-scripts` skips the
		// user's `postinstall` hook — otherwise a common pattern like
		// `postinstall: npm run build` fires before COPY . . and fails
		// because source files aren't in the layer yet. We run the build
		// explicitly below after all files are copied.
		installCmd := project.InstallCmd
		if installCmd == "" {
			installCmd = "npm ci --ignore-scripts --prefer-offline"
		}
		startCmd := project.StartCmd
		if startCmd == "" {
			startCmd = "npm start"
		}
		// Auto-detect build: explicit BuildCmd wins; otherwise run `npm run
		// build` if package.json has one. Covers the 90% case of TypeScript
		// repos whose start script references a compiled dist/.
		// A per-project build-cache mount keeps webpack/babel/tsc/vite
		// incremental caches warm across rebuilds (node_modules/.cache).
		bcm := buildCacheMount(project.ID, "/app/node_modules/.cache")
		buildLine := "RUN " + bcm + "if grep -q '\"build\"' package.json 2>/dev/null; then npm run build; fi"
		if project.BuildCmd != "" {
			buildLine = "RUN " + bcm + project.BuildCmd
		}
		// Slim final stage: the build stage carries the native toolchain
		// (python3/make/g++ ≈300 MB) and devDependencies; `npm prune` in a later
		// layer only HID devDeps — they still shipped in the image. Copying the
		// pruned /app into a fresh node image drops both (≈70% smaller in
		// benchmarks → faster export/pull/start). Only for default commands: a
		// custom install/build may put tools outside /app (e.g. `npm i -g pm2`)
		// that the runtime needs, so those keep the single-stage image.
		multiStage := project.InstallCmd == "" && project.BuildCmd == ""
		stageName := ""
		if multiStage {
			stageName = " AS build"
		}
		finalStage := fmt.Sprintf(`EXPOSE 3000
CMD sh -c '%s && %s'`, prismaPush, startCmd)
		if multiStage {
			finalStage = fmt.Sprintf(`FROM node:%s-alpine
WORKDIR /app
%s
ENV NODE_OPTIONS="--max-old-space-size=1536"
COPY --from=build /app /app
EXPOSE 3000
CMD sh -c '%s && %s'`, nodeVer, npmQuietEnv, prismaPush, startCmd)
		}
		return fmt.Sprintf(`FROM node:%s-alpine%s
WORKDIR /app
%s
# Native module build toolchain. Alpine is tiny but misses gcc/python used by
# packages like bcrypt, node-gyp, sharp. Build stage only — it doesn't ship.
RUN apk add --no-cache --virtual .build-deps python3 make g++ 2>/dev/null || true
COPY package*.json ./
# --ignore-scripts skips user lifecycle hooks (preinstall/postinstall/install)
# so a common pattern like "postinstall: npm run build" can't fire before
# COPY . . — source files aren't in the layer yet.
RUN %s%s
COPY . .
# Rebuild native modules now that build tools AND source are present.
# Handles bcrypt, better-sqlite3, sharp, canvas, etc.
RUN npm rebuild 2>/dev/null || true
# Prisma schema autodetect — finds it anywhere (prisma/, src/prisma/, db/, …).
RUN SCHEMA=$(find . -name schema.prisma -not -path "./node_modules/*" 2>/dev/null | head -1); \
    if [ -n "$SCHEMA" ]; then npx prisma generate --schema="$SCHEMA" || true; fi
ENV NODE_OPTIONS="--max-old-space-size=1536"
%s
RUN npm prune --production 2>/dev/null || true
%s`, nodeVer, stageName, npmQuietEnv, npmCacheMount(project.InstallCmd), installCmd, buildLine, finalStage)

	case "python":
		// Install strategy:
		//   • requirements.txt present → pip install it (most common)
		//   • pyproject.toml present   → pip install . (PEP-621 projects)
		//   • neither                  → no-op (script-only repos still run)
		// The COPY-all-first approach means missing requirements.txt doesn't
		// fail the build (the old `COPY requirements.txt* ./` glob failed
		// with "no source files were specified" on script-only repos).
		customInstall := project.InstallCmd != ""
		installCmd := project.InstallCmd
		if installCmd == "" {
			// No --no-cache-dir: pip's cache lives in a BuildKit cache mount (not
			// the image). The legacy-builder strip re-adds --no-cache-dir.
			installCmd = `if [ -f requirements.txt ]; then pip install -r requirements.txt; ` +
				`elif [ -f pyproject.toml ]; then pip install .; ` +
				`else echo "[serverme] no requirements.txt or pyproject.toml — skipping pip install"; fi`
		}
		startCmd := project.StartCmd
		if startCmd == "" {
			// Entry-point detection, in priority order:
			//   1. app.py          (Flask/FastAPI convention)
			//   2. main.py         (common name)
			//   3. run.py          (older Flask convention)
			//   4. manage.py       (Django)
			//   5. __main__.py     (Python package convention)
			//   6. A single runnable *.py file at repo root (excluding setup.py,
			//      conftest.py, test_*.py, *_test.py — which aren't entry points)
			//   7. Error with a listing of what was found so users can debug.
			startCmd = `` +
				`if [ -f app.py ]; then python app.py; ` +
				`elif [ -f main.py ]; then python main.py; ` +
				`elif [ -f run.py ]; then python run.py; ` +
				`elif [ -f manage.py ]; then python manage.py runserver 0.0.0.0:3000; ` +
				`elif [ -f __main__.py ]; then python .; ` +
				`else ` +
				`  CANDIDATES=""; ` +
				`  for f in *.py; do ` +
				`    [ -f "$f" ] || continue; ` +
				`    case "$f" in setup.py|conftest.py|test_*.py|*_test.py) continue;; esac; ` +
				`    CANDIDATES="$CANDIDATES $f"; ` +
				`  done; ` +
				`  set -- $CANDIDATES; ` +
				`  if [ "$#" = "1" ]; then ` +
				`    echo "[serverme] auto-detected single script: $1"; exec python "$1"; ` +
				`  else ` +
				`    echo "[serverme] No entry point found."; ` +
				`    echo "[serverme] Contents of /app:"; ls -la /app | sed "s/^/[serverme]   /"; ` +
				`    echo "[serverme] Expected one of: app.py, main.py, run.py, manage.py, __main__.py, or a single runnable *.py at repo root."; ` +
				`    echo "[serverme] Candidates found: [$CANDIDATES ]"; ` +
				`    echo "[serverme] Set a custom Start Command in project settings (e.g., python emailchk.py)."; ` +
				`    exit 1; ` +
				`  fi; ` +
				`fi`
		}
		if customInstall {
			return fmt.Sprintf(`FROM python:3.12-slim
WORKDIR /app
COPY . .
RUN %s
EXPOSE 3000
CMD sh -c %q`, installCmd, startCmd)
		}
		// Dependencies install BEFORE the source is copied, so a code-only change
		// reuses the installed packages instead of reinstalling everything (the
		// old COPY-everything-first order reinstalled on every build).
		// .sm-deps is an empty marker the engine adds to the build context so this
		// COPY stays valid when requirements.txt is absent (the legacy builder
		// rejects a COPY whose only source is an unmatched glob).
		// The pre-install is best-effort: requirements that reference local files
		// (-r other.txt, -e ., ./pkg) can't resolve yet, so it defers, and the
		// post-copy install handles them (a no-op when already satisfied).
		return fmt.Sprintf(`FROM python:3.12-slim
WORKDIR /app
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PIP_ROOT_USER_ACTION=ignore
COPY .sm-deps requirements.tx[t] /tmp/smdeps/
RUN --mount=type=cache,target=/root/.cache/pip if [ -f /tmp/smdeps/requirements.txt ]; then cd /tmp/smdeps && pip install -r requirements.txt || echo "[serverme] deferring dependency install until the source is copied"; fi
COPY . .
RUN --mount=type=cache,target=/root/.cache/pip %s
EXPOSE 3000
CMD sh -c %q`, installCmd, startCmd)

	case "static":
		// Two fallbacks so users don't hit the nginx welcome page:
		//   1. nginx's default /usr/share/nginx/html is wiped before COPY so
		//      the stock "Welcome to nginx!" index.html never wins.
		//   2. If the repo has no index.html but exactly one *.html, we
		//      symlink it as index.html so that single file is served at /.
		//   3. If the repo has many .html files and no index, we generate a
		//      tiny directory listing so the site at least shows something
		//      useful instead of a 403/welcome page.
		// BusyBox-compatible (alpine has no GNU find -printf). Using shell
		// globs + basename keeps it portable across nginx:alpine versions.
		return "FROM nginx:alpine\n" +
			"RUN rm -rf /usr/share/nginx/html/* /etc/nginx/conf.d/default.conf\n" +
			"COPY . /usr/share/nginx/html\n" +
			"RUN set -e; cd /usr/share/nginx/html; \\\n" +
			"    if [ ! -f index.html ]; then \\\n" +
			"      files=''; count=0; \\\n" +
			"      for f in *.html; do \\\n" +
			"        [ -e \"$f\" ] || continue; \\\n" +
			"        files=\"$files $f\"; count=$((count + 1)); \\\n" +
			"      done; \\\n" +
			"      if [ \"$count\" = \"1\" ]; then \\\n" +
			"        only=$(echo $files | tr -d ' '); \\\n" +
			"        ln -s \"$only\" index.html; \\\n" +
			"      elif [ \"$count\" -gt \"1\" ]; then \\\n" +
			"        { \\\n" +
			"          echo '<!doctype html><meta charset=utf-8><title>Index</title>'; \\\n" +
			"          echo '<style>body{font:14px system-ui;padding:40px;max-width:600px;margin:auto}a{display:block;padding:8px 0;color:#0969da}</style><h1>Pages</h1>'; \\\n" +
			"          for f in $files; do printf '<a href=\"%s\">%s</a>\\n' \"$f\" \"$f\"; done; \\\n" +
			"        } > index.html; \\\n" +
			"      fi; \\\n" +
			"    fi\n" +
			"RUN printf 'server { listen 80; root /usr/share/nginx/html; index index.html; location / { try_files $uri $uri.html $uri/ /index.html =404; } }\\n' > /etc/nginx/conf.d/default.conf\n" +
			"EXPOSE 80\n" +
			"CMD [\"nginx\", \"-g\", \"daemon off;\"]"

	default:
		return ""
	}
}

func formatCmd(cmd string) string {
	parts := strings.Fields(cmd)
	quoted := make([]string, len(parts))
	for i, p := range parts {
		quoted[i] = fmt.Sprintf(`"%s"`, p)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// ── Multi-service builds ──
//
// When a project defines extra services, we ignore any repo Dockerfile and
// generate one image that builds the primary app plus every service, then run
// them all as background processes inside a single container via a generated
// entrypoint. The primary keeps the project's port + root subdomain; services
// each bind their own port and get a flat sibling subdomain.

// msProc is one process in a multi-service container.
type msProc struct {
	name      string
	dir       string // relative to repo root; "" means root
	port      int
	install   string
	build     string
	start     string
	framework string
	env       map[string]string
}

var safeDirRe = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// safeDir normalises a service/primary directory for shell interpolation.
// Returns "." (repo root) for empty or anything containing unexpected chars —
// defensive even though the API layer already validates service directories.
func safeDir(dir string) string {
	dir = strings.Trim(strings.TrimSpace(dir), "/")
	dir = strings.TrimPrefix(dir, "./")
	if dir == "" || strings.Contains(dir, "..") || !safeDirRe.MatchString(dir) {
		return "."
	}
	return dir
}

// shellSingleQuote wraps a value in single quotes for safe shell embedding,
// escaping any embedded single quotes.
func shellSingleQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}

func msInstall(p msProc) string {
	if p.install != "" {
		return p.install
	}
	switch p.framework {
	case "nextjs":
		return "npm ci --prefer-offline || npm install --prefer-offline"
	case "node":
		return "npm ci --ignore-scripts --prefer-offline || npm install --ignore-scripts --prefer-offline"
	case "python":
		return "pip install --no-cache-dir -r requirements.txt 2>/dev/null || pip install --no-cache-dir . 2>/dev/null || true"
	default:
		return "npm install"
	}
}

func msBuild(p msProc) string {
	if p.build != "" {
		return p.build
	}
	if p.framework == "nextjs" {
		return "npm run build"
	}
	return "" // node/python/static: build step optional
}

func msStart(p msProc) string {
	if p.start != "" {
		return p.start
	}
	if p.framework == "python" {
		return "python app.py"
	}
	return "npm start"
}

// multiServiceProcs returns the primary app followed by each configured service.
func (e *Engine) multiServiceProcs(project *db.Project, primaryFramework string, primaryPort int) []msProc {
	procs := []msProc{{
		name:      "app",
		dir:       project.RootDir,
		port:      primaryPort,
		install:   project.InstallCmd,
		build:     project.BuildCmd,
		start:     project.StartCmd,
		framework: primaryFramework,
	}}
	for _, svc := range project.Services {
		procs = append(procs, msProc{
			name:      svc.Name,
			dir:       svc.RootDir,
			port:      svc.Port,
			install:   svc.InstallCmd,
			build:     svc.BuildCmd,
			start:     svc.StartCmd,
			framework: svc.Framework,
			env:       svc.EnvOverrides,
		})
	}
	return procs
}

// generateMultiServiceDockerfile returns the Dockerfile + entrypoint script for
// a multi-service build. The Dockerfile installs/builds each service's directory
// from the repo root; the entrypoint launches them all.
func (e *Engine) generateMultiServiceDockerfile(project *db.Project, primaryFramework string, primaryPort int) (string, string) {
	nodeVer := "20"
	if project.NodeVersion != "" {
		nodeVer = project.NodeVersion
	}
	procs := e.multiServiceProcs(project, primaryFramework, primaryPort)

	var b strings.Builder
	fmt.Fprintf(&b, "FROM node:%s-alpine\n", nodeVer)
	b.WriteString("WORKDIR /app\n")
	// Build toolchain + python runtime so node AND python services build/run.
	b.WriteString("RUN apk add --no-cache python3 py3-pip make g++ 2>/dev/null || true\n")
	b.WriteString("COPY . .\n")
	b.WriteString("ENV NODE_OPTIONS=\"--max-old-space-size=1536\"\n")

	for _, p := range procs {
		dir := safeDir(p.dir)
		fmt.Fprintf(&b, "RUN cd /app/%s && %s\n", dir, msInstall(p))
		if build := msBuild(p); build != "" {
			// Keep each service's build cache (webpack/babel/tsc/next) warm across
			// rebuilds — scoped per project+dir so services don't collide.
			bcm := buildCacheMount(project.ID+"-"+dir, fmt.Sprintf("/app/%s/node_modules/.cache", dir))
			fmt.Fprintf(&b, "RUN %scd /app/%s && %s\n", bcm, dir, build)
		}
	}
	for _, p := range procs {
		fmt.Fprintf(&b, "EXPOSE %d\n", p.port)
	}
	// The entrypoint script is part of the build context (written next to the
	// Dockerfile), so COPY . . already placed it at /app/serverme-entrypoint.sh.
	b.WriteString(`CMD ["sh", "/app/serverme-entrypoint.sh"]` + "\n")

	return b.String(), e.generateServiceEntrypoint(procs)
}

// generateServiceEntrypoint builds the launcher script: each process runs in a
// background subshell with its own PORT + env overrides; the container exits
// (and Docker restarts it) the moment any process dies.
func (e *Engine) generateServiceEntrypoint(procs []msProc) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# Generated by Deployzy — runs each service of a multi-service project.\n")
	b.WriteString("# Exits non-zero if any process dies so Docker restarts the container.\n")
	var pidVars []string
	for i, p := range procs {
		dir := safeDir(p.dir)
		pidVar := fmt.Sprintf("PID%d", i)
		pidVars = append(pidVars, pidVar)

		var env strings.Builder
		fmt.Fprintf(&env, "export PORT=%d", p.port)
		// Stable iteration isn't required for correctness, but keeps output tidy.
		for k, v := range p.env {
			if !envKeyRe.MatchString(k) {
				continue
			}
			fmt.Fprintf(&env, " && export %s=%s", k, shellSingleQuote(v))
		}

		fmt.Fprintf(&b, "echo '[serverme] starting %s on port %d'\n", p.name, p.port)
		fmt.Fprintf(&b, "( cd /app/%s && %s && exec %s ) &\n", dir, env.String(), msStart(p))
		fmt.Fprintf(&b, "%s=$!\n", pidVar)
	}
	b.WriteString("while true; do\n")
	for i, pidVar := range pidVars {
		fmt.Fprintf(&b, "  kill -0 $%s 2>/dev/null || { echo '[serverme] process %s exited — stopping container'; exit 1; }\n", pidVar, procs[i].name)
	}
	b.WriteString("  sleep 5\n")
	b.WriteString("done\n")
	return b.String()
}

// imageExposedPort returns the first EXPOSEd port of a pulled image (0 if none),
// via `docker inspect`. Used so an image-source deploy routes to the right port
// without the user having to set one manually.
func (e *Engine) imageExposedPort(ctx context.Context, runner *Runner, ref string) int {
	out, err := runner.Run(ctx, "docker", "inspect", "--format",
		`{{range $p, $_ := .Config.ExposedPorts}}{{$p}} {{end}}`, ref)
	if err != nil {
		return 0
	}
	// Output looks like "80/tcp " or "3000/tcp 9229/tcp ". Take the first number.
	for _, field := range strings.Fields(string(out)) {
		numPart := field
		if i := strings.IndexByte(numPart, '/'); i >= 0 {
			numPart = numPart[:i]
		}
		if p, err := strconv.Atoi(numPart); err == nil && p > 0 {
			return p
		}
	}
	return 0
}

// writeBuildFile writes a file into the build context, working for both local
// (filesystem) and remote (SSH heredoc) runners. The quoted heredoc delimiter
// prevents the remote shell from expanding $VARs in the content.
func (e *Engine) writeBuildFile(ctx context.Context, runner *Runner, dir, name, content string) {
	if runner.IsRemote() {
		runner.RunShell(ctx, fmt.Sprintf("cat > %s/%s << 'SMEOF'\n%s\nSMEOF", dir, name, content))
	} else {
		os.WriteFile(dir+"/"+name, []byte(content), 0644)
	}
}

// planBuildMemoryMB returns the plan's build-memory ceiling in MB, or 0 for
// "no plan limit" (admin, unlimited, or a lookup failure — fail open rather
// than blocking a deploy on a bad read).
func (e *Engine) planBuildMemoryMB(ctx context.Context, userID string) int {
	if userID == "" {
		return 0
	}
	if isAdmin, _ := e.db.IsUserAdmin(ctx, userID); isAdmin {
		return 0
	}
	user, err := e.db.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return 0
	}
	limits, err := e.db.GetPlanLimits(ctx, user.Plan)
	if err != nil || limits == nil || db.Unlimited(limits.MaxBuildMemoryMB) {
		return 0
	}
	return limits.MaxBuildMemoryMB
}

// ownerAllowsPrivateRepos reports whether the project owner's plan includes
// private GitHub repos. Fails OPEN on lookup errors so a transient DB hiccup
// never breaks a legitimate deploy.
func (e *Engine) ownerAllowsPrivateRepos(ctx context.Context, project *db.Project) bool {
	userID := project.UserID
	if userID == "" {
		return true
	}
	// Rollout switch (app_settings.enforce_private_repos = "true"). Off by
	// default: some free projects already deploy private repos, and turning
	// this on would make their next redeploy fail.
	if v, _ := e.db.GetSetting(ctx, "enforce_private_repos"); v != "true" {
		return true
	}
	// Grandfathering: projects that already existed when enforcement was
	// switched on (app_settings.enforce_private_repos_since, RFC3339) keep
	// deploying their repo; only projects created afterwards are gated.
	if since, _ := e.db.GetSetting(ctx, "enforce_private_repos_since"); since != "" {
		if t, err := time.Parse(time.RFC3339, since); err == nil && project.CreatedAt.Before(t) {
			return true
		}
	}
	if ok, _ := e.db.IsUserAdmin(ctx, userID); ok {
		return true
	}
	u, err := e.db.GetUserByID(ctx, userID)
	if err != nil || u == nil {
		return true
	}
	l, err := e.db.GetPlanLimits(ctx, u.Plan)
	if err != nil || l == nil {
		return true
	}
	return l.AllowPrivateRepos
}

// stripRepoCreds removes userinfo (an embedded access token) from a clone URL.
func stripRepoCreds(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	return u.String()
}

// npmQuietEnv turns off npm's network audit/fund/update checks for every npm
// call in the image (install, prune, user commands). The audit alone added
// ~10s+ to each install and prune.
const npmQuietEnv = `ENV npm_config_audit=false npm_config_fund=false npm_config_update_notifier=false`

// npmCacheMount returns a BuildKit cache mount for npm's download cache so a
// lockfile change doesn't re-download every package. Only for the default
// install (a custom command may not be npm). Stripped for the legacy builder.
func npmCacheMount(customInstall string) string {
	if customInstall != "" {
		return ""
	}
	return "--mount=type=cache,target=/root/.npm "
}

// buildCacheMount returns a per-project BuildKit cache mount for a framework
// build cache (e.g. .next/cache, node_modules/.cache) so `npm run build` is
// INCREMENTAL across rebuilds instead of recompiling the whole app every time —
// the single biggest win for Node/Next rebuilds (this is the trick Vercel/
// Netlify use). Scoped per project (build caches aren't safe to share across
// different apps) and sharing=locked (serialises concurrent same-project
// rebuilds). The cache lives outside the image layer, so nothing extra ships.
// Stripped for the legacy builder by the same sed that strips npm cache mounts.
func buildCacheMount(scope, target string) string {
	if scope == "" {
		return ""
	}
	// Hash the full scope string so the cache id is stable AND unique per
	// (project[, service dir]) — a plain prefix would collide across a project's
	// services (same uuid prefix), making them share one cache.
	h := fnv.New32a()
	_, _ = h.Write([]byte(scope))
	return fmt.Sprintf("--mount=type=cache,target=%s,id=build-%08x,sharing=locked ", target, h.Sum32())
}

// registryCacheFlags logs the build host in to the shared cache registry and
// returns the buildx --cache-from/--cache-to flags for this project, or "" when
// registry caching is unconfigured or disabled. The cache is keyed PER PROJECT
// (ref .../cache/<imageName>:buildcache) so each app reuses only its own layers.
// cache-to uses ignore-error=true so a registry outage can never fail a build,
// and cache-from is best-effort (a miss is just a cold build). Unlike the local
// deployzy-bk cache, this survives eviction and moves with the project across
// hosts — the fix for builds that randomly go cold (~9 min).
//
// Enablement is OPT-OUT: registry caching is on whenever a registry is
// configured (REGISTRY_URL/USER/PASS). Two kill switches: set
// app_settings.registry_cache_enabled="false", or remove the REGISTRY_* env and
// restart. (The env presence is the signal because there is no admin UI for a
// per-rollout DB flag and ignore-error already makes it safe.)
func (e *Engine) registryCacheFlags(ctx context.Context, runner *Runner, imageName string) string {
	if !e.registry.enabled() {
		return ""
	}
	if v, _ := e.db.GetSetting(ctx, "registry_cache_enabled"); v == "false" {
		return ""
	}
	// Log in on the build host. Password via --password-stdin so it never appears
	// in the host process list; RunShell does not log the command and we never
	// stream this output, so the secret stays out of deploy_logs.
	login := fmt.Sprintf("printf '%%s' %s | docker login %s -u %s --password-stdin >/dev/null 2>&1 && echo OK || echo NO",
		shellQuote(e.registry.Pass), shellQuote(e.registry.URL), shellQuote(e.registry.User))
	out, err := runner.RunShell(ctx, login)
	if err != nil || !strings.Contains(string(out), "OK") {
		e.log.Warn().Err(err).Msg("registry cache login failed; building without the shared cache")
		return ""
	}
	ref := fmt.Sprintf("%s/cache/%s:buildcache", e.registry.URL, imageName)
	return fmt.Sprintf(" --cache-from type=registry,ref=%s --cache-to type=registry,ref=%s,mode=max,ignore-error=true",
		shellQuote(ref), shellQuote(ref))
}
