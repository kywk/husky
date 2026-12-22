package application

import (
	"husky/internal/artifacts"
	"husky/internal/board"
	"husky/internal/controlcenter"
	"husky/internal/gitlab"
	"husky/internal/gitlabsync"
	"husky/internal/lines"
	"husky/internal/orchestration"
	"husky/internal/plugins"
	"husky/internal/provider"
	"husky/internal/release"
	"husky/internal/server"
	"husky/internal/store"
	"husky/internal/templates"
	"husky/internal/webhooks"
)

func RegisterRoutes(srv *server.Server, db *store.Store) error {
	runs := orchestration.NewStore(db.Pool())
	client := gitlabsync.NewClient(db, nil)
	gitlabsync.RegisterRoutes(srv, db, client)
	board.Register(srv, db)
	plugins.RegisterRoutes(srv, db)
	controlcenter.RegisterRoutes(srv, db)
	if err := board.RegisterCardCollaboration(srv, db, map[string]provider.IncomingMergeRequests{"gitlab": client}); err != nil {
		return err
	}
	templates.RegisterRoutes(srv, db)
	lines.RegisterRoutes(srv, db)
	rollback, err := release.RollbackEnabledFromEnvironment()
	if err != nil {
		return err
	}
	release.RegisterRoutes(srv, release.NewStore(db, runs).EnableRollback(rollback))
	source, err := orchestration.RunnerTokens()
	if err != nil {
		return err
	}
	orchestration.RegisterRoutes(srv, runs, source)
	attachments, err := artifacts.FromEnvironment(db.Pool(), gitlab.NewArtifactRunner(client))
	if err != nil {
		return err
	}
	attachments.RegisterRoutes(srv)
	return webhooks.RegisterRoutes(srv, db)
}

func RegisterJobs(process *server.Worker, db *store.Store) error {
	runs := orchestration.NewStore(db.Pool())
	client := gitlabsync.NewClient(db, nil)
	git := newGitExecutor(db, client)
	if err := useGitCache(process, git); err != nil {
		return err
	}
	ci := gitlab.NewCI(client, runs)
	engine := orchestration.NewWorker(runs, client, git, ci, orchestration.WorkerOptions{})
	if err := gitlabsync.RegisterWorker(process, db, client, runs.WakePipeline); err != nil {
		return err
	}
	if err := orchestration.RegisterJobs(process, engine, 0); err != nil {
		return err
	}
	attachments, err := artifacts.FromEnvironment(db.Pool(), nil)
	if err != nil {
		return err
	}
	if err := attachments.RegisterCleanup(process); err != nil {
		return err
	}
	if err := server.RegisterSessionCleanup(process, db); err != nil {
		return err
	}
	if err := controlcenter.RegisterJobs(process, db); err != nil {
		return err
	}
	if err := webhooks.RegisterWorker(process, db); err != nil {
		return err
	}
	options, err := release.WorkerOptionsFromEnvironment()
	if err != nil {
		return err
	}
	rollback, err := release.RollbackEnabledFromEnvironment()
	if err != nil {
		return err
	}
	publisher := release.NewWorker(release.NewStore(db, runs).EnableRollback(rollback), client, git, ci, options)
	return process.RegisterJob("release", publisher.Run)
}
