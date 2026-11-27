package api

import (
	"context"
	"fmt"
	"os/exec"
	"time"

	"github.com/serverme/serverme/server/internal/db"
)

// purgeUserResources tears down everything a user actually runs before their
// row is deleted. Deleting the user alone only cascades DB rows — containers,
// images, and volumes keep running on the host forever with no owner and no
// way to manage them from the dashboard (two such orphans were found running
// on the platform host on 2026-07-22, one of them for four days).
//
// Best-effort by design: a single unreachable BYOC host must not block account
// deletion, so failures are logged and the purge continues. Returns a summary
// for the audit log.
func (s *Server) purgeUserResources(ctx context.Context, userID string) (projects, services int) {
	// 1. Projects — stop + remove container and image wherever they run.
	if s.deployer != nil {
		if list, err := s.db.ListProjects(ctx, userID); err == nil {
			for i := range list {
				p := &list[i]
				pctx, cancel := context.WithTimeout(ctx, 45*time.Second)
				if err := s.deployer.Delete(pctx, p); err != nil {
					s.log.Warn().Err(err).Str("project", p.Name).Str("user", userID).
						Msg("purge: failed to remove project container")
				} else {
					projects++
				}
				cancel()
			}
		} else {
			s.log.Error().Err(err).Str("user", userID).Msg("purge: could not list projects")
		}
	}

	// 2. Standalone services (managed Postgres/Redis/Mongo/MySQL) — container
	//    plus its data volume, local or over SSH for BYOC.
	if list, err := s.db.ListServices(ctx, userID); err == nil {
		for i := range list {
			svc := &list[i]
			if svc.ContainerName == nil {
				continue
			}
			dbName := ""
			if svc.DBName != nil {
				dbName = *svc.DBName
			}
			switch {
			case svc.WorkerServerID != nil:
				if server, _ := s.db.GetWorkerServer(ctx, *svc.WorkerServerID); server != nil {
					runRemoteSSH(server, fmt.Sprintf("docker rm -f %s; docker volume rm sm-svc-%s-data",
						*svc.ContainerName, dbName), 30*time.Second)
				}
			case svc.Type != "postgres":
				exec.Command("docker", "rm", "-f", *svc.ContainerName).Run()
				if dbName != "" {
					exec.Command("docker", "volume", "rm", "sm-svc-"+dbName+"-data").Run()
				}
			default:
				// Platform Postgres lives inside the shared cluster; the
				// database itself is dropped by the DB-layer cascade.
			}
			services++
		}
	} else {
		s.log.Error().Err(err).Str("user", userID).Msg("purge: could not list services")
	}

	// Custom domains are CNAMEs in the *user's* own DNS zone, not ours, so
	// there is nothing for us to delete there — the proxy simply stops
	// serving the hostname once the project rows are gone.

	s.log.Info().Str("user", userID).Int("projects", projects).Int("services", services).
		Msg("purged user resources")
	return projects, services
}

// purgeServerResources removes every Deployzy-managed container and service
// volume from a worker host before its row is deleted.
//
// Synchronous and error-reporting on purpose. The previous fire-and-forget
// goroutine meant that when a host was unreachable the cleanup silently failed
// and the operator was told "deleted" while the containers kept running — the
// user then had no record of what was left behind, on a machine we no longer
// track. Deletion still proceeds on failure (never trap someone with a dead
// VPS they can't remove), but the caller gets a warning to surface.
func (s *Server) purgeServerResources(ctx context.Context, srv *db.WorkerServer) error {
	if srv == nil || srv.IsLocal || srv.Host == "" || srv.Host == "localhost" || srv.Host == "127.0.0.1" {
		return nil // never wipe the platform host itself
	}
	// sm-* covers project containers (sm-<8-char-id>) and BYOC service
	// containers (sm-svc-<id>); volumes are removed after the containers
	// release them.
	_, err := runRemoteSSH(srv,
		`docker ps -aq --filter "name=^sm-" | xargs -r docker rm -f; `+
			`docker volume ls -q --filter "name=^sm-svc-" | xargs -r docker volume rm`,
		45*time.Second)
	if err != nil {
		s.log.Warn().Err(err).Str("server", srv.Label).Str("host", srv.Host).
			Msg("server purge: host unreachable, containers may still be running")
		return fmt.Errorf("could not reach %s: %w", srv.Host, err)
	}
	s.log.Info().Str("server", srv.Label).Str("host", srv.Host).Msg("purged server resources")
	return nil
}

// leftoverWarning builds the message shown when a host could not be cleaned,
// including the exact command the owner can run themselves.
func leftoverWarning(srv *db.WorkerServer, projectCount int) string {
	return fmt.Sprintf(
		"Server removed from Deployzy, but %s was unreachable so we could not stop "+
			"%d container(s) still running on it. If the machine is alive, clean up with: "+
			"docker rm -f $(docker ps -aq --filter name=^sm-)",
		srv.Host, projectCount)
}

// suspendUserResources takes a suspended account's workloads offline WITHOUT
// destroying them — the reversible inverse of purgeUserResources (which
// deletes). It stops every running project container; the image, volumes and
// the project row stay, so lifting the suspension and redeploying brings the
// app back. Suspension is account-level, so ALL of the user's apps go down, not
// just one reported project. Returns the names of the apps taken offline, for
// the suspension email.
//
// Run this in the background (context.Background()), never inline in the HTTP
// handler: stopping many containers — each up to 45s, worse for remote BYOC —
// would blow the 30s request timeout and cancel the teardown half-done.
//
// Best-effort: an unreachable BYOC host is logged and skipped, never blocking
// the suspension. Databases/volumes are left running — they hold data and
// aren't publicly served; account deletion is what reclaims those.
func (s *Server) suspendUserResources(ctx context.Context, userID string) []string {
	var offline []string
	if s.deployer == nil {
		return offline
	}
	list, err := s.db.ListProjects(ctx, userID)
	if err != nil {
		s.log.Error().Err(err).Str("user", userID).Msg("suspend: could not list projects")
		return offline
	}
	for i := range list {
		p := &list[i]
		// Only touch ones that are actually up. A slept free-tier project keeps
		// status 'running' (its container is stopped but the row still routes),
		// so stopping it clears the stale route too.
		if p.Status != "running" && p.Status != "building" {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		if err := s.deployer.Stop(pctx, p); err != nil {
			s.log.Warn().Err(err).Str("project", p.Name).Str("user", userID).
				Msg("suspend: failed to stop project container")
		} else {
			offline = append(offline, p.Name)
		}
		cancel()
	}
	if len(offline) > 0 {
		s.log.Info().Str("user", userID).Strs("apps", offline).
			Msg("suspended account: stopped running projects")
	}
	return offline
}
