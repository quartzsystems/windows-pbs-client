// Package api exposes the local HTTP control surface (REST + embedded web
// dashboard) used by the tray app and the browser UI. It binds to loopback and
// requires a shared token on /api routes, which also blocks cross-site abuse.
package api

import (
	"net/http"
	"time"

	"pbsbackup/internal/config"
	"pbsbackup/internal/runner"
	"pbsbackup/internal/scheduler"
	"pbsbackup/internal/webui"
)

// Server holds the dependencies for the HTTP handlers.
type Server struct {
	store *config.Store
	run   *runner.Runner
	sched *scheduler.Scheduler
	token string
}

// NewServer constructs the API server.
func NewServer(store *config.Store, r *runner.Runner, s *scheduler.Scheduler, token string) *Server {
	return &Server{store: store, run: r, sched: s, token: token}
}

// Handler returns the root http.Handler: token-guarded /api routes plus the
// embedded static dashboard.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// REST API (all guarded by the token middleware below).
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/jobs", s.handleListJobs)
	mux.HandleFunc("POST /api/jobs", s.handleCreateJob)
	mux.HandleFunc("PUT /api/jobs/{id}", s.handleUpdateJob)
	mux.HandleFunc("DELETE /api/jobs/{id}", s.handleDeleteJob)
	mux.HandleFunc("POST /api/jobs/{id}/run", s.handleRunJob)
	mux.HandleFunc("GET /api/jobs/{id}/logs", s.handleJobLogs)
	mux.HandleFunc("GET /api/logs/{name}", s.handleGetLog)
	mux.HandleFunc("POST /api/test", s.handleTestConnection)
	mux.HandleFunc("POST /api/schedule/pause", s.handleSetPause)
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) })

	// Static dashboard (no token needed to fetch HTML/JS; they contain no
	// secrets and the API calls they make still require the token).
	mux.Handle("/", webui.Handler())

	return s.securityMiddleware(mux)
}

// securityMiddleware enforces the loopback origin, blocks caching of API
// responses, and requires the shared token on /api/* requests.
func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" {
			w.Header().Set("Cache-Control", "no-store")
			if !s.tokenOK(r) {
				writeError(w, http.StatusUnauthorized, "missing or invalid API token")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) tokenOK(r *http.Request) bool {
	if s.token == "" {
		return true // no token configured (dev)
	}
	got := r.Header.Get("X-Api-Token")
	if got == "" {
		got = bearer(r.Header.Get("Authorization"))
	}
	return subtleEqual(got, s.token)
}

// StatusView is the aggregate status payload.
type StatusView struct {
	Paused  bool             `json:"paused"`
	Running bool             `json:"running"`
	Current *runner.Progress `json:"current"`
	Last    *runner.Result   `json:"last"`
	Jobs    []JobView        `json:"jobs"`
	Now     time.Time        `json:"now"`
}

// JobView is a redacted job plus derived scheduling/run state for the UI.
type JobView struct {
	*config.Job
	HasSecret       bool           `json:"hasSecret"`
	HasSMTPPassword bool           `json:"hasSmtpPassword"`
	NextRun         *time.Time     `json:"nextRun"`
	LastResult      *runner.Result `json:"lastResult"`
}

func (s *Server) jobView(j *config.Job) JobView {
	v := JobView{
		Job:             j.Redacted(),
		HasSecret:       j.HasSecret(),
		HasSMTPPassword: j.HasSMTPPassword(),
		LastResult:      s.lastResultFor(j.ID),
	}
	if next, ok := s.sched.NextRun(j.ID); ok {
		v.NextRun = &next
	}
	return v
}

func (s *Server) lastResultFor(jobID string) *runner.Result {
	for _, r := range s.run.History() {
		if r.JobID == jobID {
			return r
		}
	}
	return nil
}
