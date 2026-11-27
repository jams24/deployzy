package deploy

import (
	"context"
	"os/exec"
	"time"

	"github.com/rs/zerolog"
)

// RegistryGC keeps the self-hosted build-cache registry's disk bounded. Every
// build overwrites a project's single `:buildcache` tag (buildx cache-to
// mode=max), so each rebuild leaves the previous cache blobs UNTAGGED. The
// registry never reclaims those on its own — this sweeper periodically runs the
// registry's own `garbage-collect --delete-untagged`, which drops the orphaned
// blobs while keeping every project's current cache.
//
// It runs on the primary (the host the registry container lives on) and is a
// no-op unless a registry is configured. Loss of a cache blob only ever costs a
// single cold rebuild, so a best-effort online GC (no registry downtime) is an
// acceptable trade for simplicity.
type RegistryGC struct {
	reg           registryConfig
	containerName string
	configPath    string
	every         time.Duration
	log           zerolog.Logger
}

// StartRegistryGC launches the build-cache registry garbage collector in the
// background using the engine's own registry config. No-op unless a registry is
// configured. Called once from main after the engine is built.
func (e *Engine) StartRegistryGC(ctx context.Context, log zerolog.Logger) {
	go NewRegistryGC(e.registry, log).Start(ctx)
}

// NewRegistryGC builds the sweeper. containerName/configPath match how the
// registry container is run on the primary (see ops setup).
func NewRegistryGC(reg registryConfig, log zerolog.Logger) *RegistryGC {
	return &RegistryGC{
		reg:           reg,
		containerName: "deployzy-registry",
		configPath:    "/etc/docker/registry/config.yml",
		every:         12 * time.Hour,
		log:           log.With().Str("component", "registry-gc").Logger(),
	}
}

// Start runs the GC loop until ctx is cancelled. No-op when no registry is set.
func (g *RegistryGC) Start(ctx context.Context) {
	if !g.reg.enabled() {
		return
	}
	// Wait a bit after boot so a deploy storm settles, then sweep on a schedule.
	timer := time.NewTimer(30 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			g.sweep(ctx)
			timer.Reset(g.every)
		}
	}
}

// sweep triggers the registry's garbage collector for untagged blobs. The
// registry binary lives inside the container, so we exec into it. Best-effort:
// any failure is logged and retried on the next tick.
func (g *RegistryGC) sweep(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(cctx, "docker", "exec", g.containerName,
		"registry", "garbage-collect", "--delete-untagged", g.configPath).CombinedOutput()
	if err != nil {
		g.log.Warn().Err(err).Str("out", tail(string(out), 400)).Msg("registry garbage-collect failed")
		return
	}
	g.log.Info().Msg("registry build-cache garbage-collected")
}
