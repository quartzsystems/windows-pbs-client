// Package runner executes the backup engine (proxmoxbackupgo.exe) as a
// subprocess for a given job, parses its stdout for live progress, writes a
// per-run log, and tracks current/last run state for the API and tray.
package runner

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"pbsbackup/internal/config"
)

// Progress is a snapshot of an in-flight run.
type Progress struct {
	JobID        string    `json:"jobId"`
	JobName      string    `json:"jobName"`
	StartedAt    time.Time `json:"startedAt"`
	NewChunks    uint64    `json:"newChunks"`
	ReusedChunks uint64    `json:"reusedChunks"`
	Bytes        uint64    `json:"bytes"`
	LastLine     string    `json:"lastLine"`
}

// Result summarizes a finished run.
type Result struct {
	JobID        string    `json:"jobId"`
	JobName      string    `json:"jobName"`
	StartedAt    time.Time `json:"startedAt"`
	EndedAt      time.Time `json:"endedAt"`
	Success      bool      `json:"success"`
	Error        string    `json:"error,omitempty"`
	NewChunks    uint64    `json:"newChunks"`
	ReusedChunks uint64    `json:"reusedChunks"`
	Bytes        uint64    `json:"bytes"`
	LogPath      string    `json:"logPath"`
}

// ErrBusy is returned by Run when another backup is already in progress.
var ErrBusy = fmt.Errorf("a backup is already running")

const maxHistory = 50

// Runner owns the single-at-a-time execution of backup jobs.
type Runner struct {
	enginePath string
	workDir    string
	logsDir    string

	mu      sync.Mutex
	running bool
	current *Progress
	last    *Result
	history []*Result
}

// New creates a Runner. enginePath is the path to proxmoxbackupgo.exe; workDir
// holds transient engine config files; logsDir holds per-run logs.
func New(enginePath, workDir, logsDir string) *Runner {
	return &Runner{enginePath: enginePath, workDir: workDir, logsDir: logsDir}
}

// Running reports whether a backup is currently in progress.
func (r *Runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// Current returns a copy of the in-flight progress, or nil if idle.
func (r *Runner) Current() *Progress {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current == nil {
		return nil
	}
	cp := *r.current
	return &cp
}

// Last returns the most recent finished result, or nil.
func (r *Runner) Last() *Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// History returns finished results, newest first.
func (r *Runner) History() []*Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*Result, len(r.history))
	copy(out, r.history)
	return out
}

var (
	chunkRe = regexp.MustCompile(`^(New|Reuse) chunk\[[0-9a-f]+\] (\d+) bytes`)
)

// Run executes the job synchronously and returns its Result. Only one run may
// be active at a time; concurrent calls get ErrBusy. The engine's own process
// lock is a second line of defense.
func (r *Runner) Run(ctx context.Context, job *config.Job) (*Result, error) {
	if err := job.Validate(); err != nil {
		return nil, fmt.Errorf("job %q invalid: %w", job.Name, err)
	}

	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return nil, ErrBusy
	}
	r.running = true
	started := time.Now()
	r.current = &Progress{JobID: job.ID, JobName: job.Name, StartedAt: started}
	r.mu.Unlock()

	res := &Result{JobID: job.ID, JobName: job.Name, StartedAt: started}
	defer func() {
		res.EndedAt = time.Now()
		r.finish(res)
	}()

	// Write the transient engine config (contains decrypted secrets) to the
	// ACL-restricted work dir, and remove it as soon as the engine exits.
	cfgBytes, err := job.EngineConfigJSON()
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	if err := os.MkdirAll(r.workDir, 0o700); err != nil {
		res.Error = err.Error()
		return res, err
	}
	cfgPath := filepath.Join(r.workDir, "job-"+job.ID+".json")
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		res.Error = err.Error()
		return res, err
	}
	defer os.Remove(cfgPath)

	// Open the per-run log.
	if err := os.MkdirAll(r.logsDir, 0o700); err != nil {
		res.Error = err.Error()
		return res, err
	}
	logName := fmt.Sprintf("%s-%s.log", SanitizeName(job.Name), started.Format("20060102-150405"))
	logPath := filepath.Join(r.logsDir, logName)
	res.LogPath = logPath
	logFile, err := os.Create(logPath)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	defer logFile.Close()

	fmt.Fprintf(logFile, "=== PBS Backup: job %q (%s) started %s ===\n", job.Name, job.ID, started.Format(time.RFC3339))

	cmd := exec.CommandContext(ctx, r.enginePath, "-config", cfgPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	cmd.Stderr = cmd.Stdout // fold stderr into the same stream/log

	if err := cmd.Start(); err != nil {
		res.Error = fmt.Sprintf("failed to start engine: %v", err)
		return res, err
	}

	r.scan(stdout, logFile)

	err = cmd.Wait()
	// Snapshot final counters into the result.
	r.mu.Lock()
	if r.current != nil {
		res.NewChunks = r.current.NewChunks
		res.ReusedChunks = r.current.ReusedChunks
		res.Bytes = r.current.Bytes
	}
	r.mu.Unlock()

	if err != nil {
		res.Error = fmt.Sprintf("engine exited with error: %v", err)
		fmt.Fprintf(logFile, "=== FAILED: %v ===\n", err)
		return res, err
	}
	res.Success = true
	fmt.Fprintf(logFile, "=== SUCCESS: new %d, reused %d ===\n", res.NewChunks, res.ReusedChunks)
	return res, nil
}

// scan reads engine output line by line, tees it to the log, and updates the
// live progress counters.
func (r *Runner) scan(out io.Reader, logFile io.Writer) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		fmt.Fprintln(logFile, line)
		if m := chunkRe.FindStringSubmatch(line); m != nil {
			n, _ := strconv.ParseUint(m[2], 10, 64)
			r.mu.Lock()
			if r.current != nil {
				if m[1] == "New" {
					r.current.NewChunks++
				} else {
					r.current.ReusedChunks++
				}
				r.current.Bytes += n
				r.current.LastLine = line
			}
			r.mu.Unlock()
		} else {
			r.mu.Lock()
			if r.current != nil {
				r.current.LastLine = line
			}
			r.mu.Unlock()
		}
	}
}

func (r *Runner) finish(res *Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.running = false
	r.current = nil
	r.last = res
	r.history = append([]*Result{res}, r.history...)
	if len(r.history) > maxHistory {
		r.history = r.history[:maxHistory]
	}
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// SanitizeName converts a job name into a filesystem-safe prefix used for log
// file names. The API uses it to match a job's logs.
func SanitizeName(name string) string {
	s := unsafeChars.ReplaceAllString(name, "_")
	if s == "" {
		return "job"
	}
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}
