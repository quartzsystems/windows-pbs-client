// Package scheduler runs enabled jobs on their cron schedules, skips overlaps,
// and supports manual "run now" triggers. The runner enforces single-at-a-time
// execution; the scheduler adds schedule management and pause/next-run state.
package scheduler

import (
	"context"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"pbsbackup/internal/config"
	"pbsbackup/internal/runner"
)

// standardParser accepts standard 5-field cron expressions (min hour dom mon dow),
// matching what the web UI generates.
var standardParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// ValidateCron reports whether expr is a valid 5-field cron expression.
func ValidateCron(expr string) error {
	_, err := standardParser.Parse(expr)
	return err
}

// NextAfter returns the next fire time of expr strictly after t.
func NextAfter(expr string, t time.Time) (time.Time, error) {
	sched, err := standardParser.Parse(expr)
	if err != nil {
		return time.Time{}, err
	}
	return sched.Next(t), nil
}

// Logf is a minimal logging sink so the scheduler is decoupled from the service.
type Logf func(format string, args ...any)

// Scheduler wires the store, runner and a cron engine together.
type Scheduler struct {
	store  *config.Store
	runner *runner.Runner
	logf   Logf

	mu       sync.Mutex
	cron     *cron.Cron
	entries  map[string]cron.EntryID // jobID -> cron entry
	wg       sync.WaitGroup          // tracks in-flight runs (scheduled + manual)
}

// New creates a Scheduler.
func New(store *config.Store, r *runner.Runner, logf Logf) *Scheduler {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Scheduler{store: store, runner: r, logf: logf, entries: map[string]cron.EntryID{}}
}

// Start builds cron entries from the store and starts the engine.
func (s *Scheduler) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buildLocked()
	s.cron.Start()
	s.logf("scheduler started with %d scheduled job(s)", len(s.entries))
}

// Reload rebuilds the schedule from the current store contents. Safe to call
// after jobs are added/edited/removed via the API.
func (s *Scheduler) Reload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cron != nil {
		s.cron.Stop()
	}
	s.buildLocked()
	s.cron.Start()
	s.logf("scheduler reloaded with %d scheduled job(s)", len(s.entries))
}

// buildLocked constructs a fresh cron with entries for all enabled, validly
// scheduled jobs. Callers hold s.mu.
func (s *Scheduler) buildLocked() {
	s.cron = cron.New(cron.WithParser(standardParser))
	s.entries = map[string]cron.EntryID{}
	for _, j := range s.store.Jobs() {
		if !j.Enabled || j.Schedule == "" {
			continue
		}
		jobID := j.ID
		id, err := s.cron.AddFunc(j.Schedule, func() { s.trigger(jobID) })
		if err != nil {
			s.logf("job %q has invalid schedule %q: %v", j.Name, j.Schedule, err)
			continue
		}
		s.entries[jobID] = id
	}
}

// trigger is the cron callback for a scheduled job.
func (s *Scheduler) trigger(jobID string) {
	if s.store.Paused() {
		s.logf("skip scheduled job %s: scheduler paused", jobID)
		return
	}
	if s.runner.Running() {
		s.logf("skip scheduled job %s: another backup is running (overlap)", jobID)
		return
	}
	s.run(jobID, "scheduled")
}

// RunNow triggers an immediate run regardless of pause state. It returns
// ErrBusy immediately if a backup is already running.
func (s *Scheduler) RunNow(jobID string) error {
	if s.runner.Running() {
		return runner.ErrBusy
	}
	s.run(jobID, "manual")
	return nil
}

// run launches a job in the background, tracked by the wait group.
func (s *Scheduler) run(jobID, kind string) {
	job, err := s.store.Get(jobID)
	if err != nil {
		s.logf("cannot run job %s: %v", jobID, err)
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.logf("starting %s backup for %q", kind, job.Name)
		res, err := s.runner.Run(context.Background(), job)
		if err != nil {
			s.logf("backup %q failed: %v", job.Name, err)
			return
		}
		s.logf("backup %q done: new=%d reused=%d", job.Name, res.NewChunks, res.ReusedChunks)
	}()
}

// NextRun returns the next scheduled fire time for a job, if it is scheduled.
func (s *Scheduler) NextRun(jobID string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cron == nil {
		return time.Time{}, false
	}
	id, ok := s.entries[jobID]
	if !ok {
		return time.Time{}, false
	}
	e := s.cron.Entry(id)
	if e.ID == 0 || e.Next.IsZero() {
		return time.Time{}, false
	}
	return e.Next, true
}

// Stop halts scheduling of new runs and waits up to timeout for any in-flight
// run to finish. In-flight backups are not killed; they are allowed to complete.
func (s *Scheduler) Stop(timeout time.Duration) {
	s.mu.Lock()
	if s.cron != nil {
		s.cron.Stop()
	}
	s.mu.Unlock()

	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		s.logf("scheduler stopped cleanly")
	case <-time.After(timeout):
		s.logf("scheduler stop timed out after %s with a backup still running", timeout)
	}
}
