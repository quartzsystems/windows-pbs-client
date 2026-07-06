package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"pbsbackup/internal/api"
	"pbsbackup/internal/config"
	"pbsbackup/internal/runner"
	"pbsbackup/internal/scheduler"
)

// application wires the store, runner, scheduler and HTTP dashboard together.
// It is shared by both the service and the console (--debug) entry points.
type application struct {
	store   *config.Store
	runner  *runner.Runner
	sched   *scheduler.Scheduler
	httpSrv *http.Server
	addr    string
	logf    func(string, ...any)
}

func newApplication(logf func(string, ...any)) (*application, error) {
	if err := config.EnsureDirs(); err != nil {
		return nil, fmt.Errorf("create data dirs: %w", err)
	}
	token, err := config.LoadOrCreateToken()
	if err != nil {
		return nil, fmt.Errorf("load token: %w", err)
	}
	store, err := config.Open(config.JobsPath())
	if err != nil {
		return nil, fmt.Errorf("open jobs store: %w", err)
	}

	r := runner.New(config.EnginePath(), config.WorkDir(), config.LogsDir())
	sched := scheduler.New(store, r, logf)
	srv := api.NewServer(store, r, sched, token)

	addr := fmt.Sprintf("127.0.0.1:%d", config.LoadPort())
	app := &application{
		store:   store,
		runner:  r,
		sched:   sched,
		httpSrv: &http.Server{Addr: addr, Handler: srv.Handler()},
		addr:    addr,
		logf:    logf,
	}
	return app, nil
}

// start begins scheduling and serving. It binds the listener synchronously so
// a port conflict is reported immediately, then serves in the background.
func (a *application) start() error {
	a.sched.Start()
	ln, err := net.Listen("tcp", a.addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", a.addr, err)
	}
	go func() {
		if err := a.httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			a.logf("http server stopped: %v", err)
		}
	}()
	a.logf("engine: %s", config.EnginePath())
	a.logf("dashboard: http://%s", a.addr)
	return nil
}

// stop shuts the dashboard and scheduler down, waiting for any in-flight backup
// to finish (up to the grace period) rather than killing it.
func (a *application) stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = a.httpSrv.Shutdown(ctx)
	a.sched.Stop(45 * time.Second)
}
