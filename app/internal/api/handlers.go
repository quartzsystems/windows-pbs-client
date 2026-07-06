package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pbsbackup/internal/config"
	"pbsbackup/internal/pbs"
	"pbsbackup/internal/runner"
	"pbsbackup/internal/scheduler"
)

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	jobs := s.store.Jobs()
	views := make([]JobView, 0, len(jobs))
	for _, j := range jobs {
		views = append(views, s.jobView(j))
	}
	writeJSON(w, http.StatusOK, StatusView{
		Paused:  s.store.Paused(),
		Running: s.run.Running(),
		Current: s.run.Current(),
		Last:    s.run.Last(),
		Jobs:    views,
		Now:     time.Now(),
	})
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	jobs := s.store.Jobs()
	views := make([]JobView, 0, len(jobs))
	for _, j := range jobs {
		views = append(views, s.jobView(j))
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	in, err := decodeJob(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.ID = "" // force create
	if err := validateSchedule(in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.Upsert(in)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := saved.Validate(); err != nil {
		// Roll back a job that can never run so it doesn't pollute the list.
		_ = s.store.Delete(saved.ID)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.sched.Reload()
	writeJSON(w, http.StatusCreated, s.jobView(saved))
}

func (s *Server) handleUpdateJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	in, err := decodeJob(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.ID = id
	if err := validateSchedule(in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.Upsert(in)
	if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := saved.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.sched.Reload()
	writeJSON(w, http.StatusOK, s.jobView(saved))
}

func (s *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.Delete(id); errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sched.Reload()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRunJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.Get(id); errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	if err := s.sched.RunNow(id); errors.Is(err, runner.ErrBusy) {
		writeError(w, http.StatusConflict, "a backup is already running")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "started"})
}

func (s *Server) handleJobLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := s.store.Get(id)
	if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	prefix := sanitizeName(job.Name) + "-"
	entries, _ := os.ReadDir(config.LogsDir())
	type logInfo struct {
		Name     string    `json:"name"`
		Size     int64     `json:"size"`
		Modified time.Time `json:"modified"`
	}
	var logs []logInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		logs = append(logs, logInfo{Name: e.Name(), Size: info.Size(), Modified: info.ModTime()})
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].Modified.After(logs[j].Modified) })
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) handleGetLog(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	// Prevent path traversal: only a bare base name inside LogsDir is allowed.
	if name != filepath.Base(name) || strings.Contains(name, "..") {
		writeError(w, http.StatusBadRequest, "invalid log name")
		return
	}
	full := filepath.Join(config.LogsDir(), name)
	b, err := os.ReadFile(full)
	if err != nil {
		writeError(w, http.StatusNotFound, "log not found")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

func (s *Server) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	in, err := decodeJob(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// If the UI left the secret blank on an existing job, use the stored one.
	secret := in.Secret
	if secret == "" && in.ID != "" {
		if existing, err := s.store.Get(in.ID); err == nil {
			if plain, derr := existing.DecryptedSecret(); derr == nil {
				secret = plain
			}
		}
	}
	err = pbs.TestConnection(pbs.TestParams{
		BaseURL:         in.BaseURL,
		AuthID:          in.AuthID,
		Secret:          secret,
		Datastore:       in.Datastore,
		Namespace:       in.Namespace,
		CertFingerprint: in.CertFingerprint,
	})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSetPause(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused bool `json:"paused"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if err := s.store.SetPaused(body.Paused); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"paused": body.Paused})
}

// --- helpers ---

func decodeJob(r *http.Request) (*config.Job, error) {
	var j config.Job
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&j); err != nil {
		return nil, err
	}
	return &j, nil
}

func validateSchedule(j *config.Job) error {
	if j.Schedule == "" {
		return nil // unscheduled job (manual only) is allowed
	}
	return scheduler.ValidateCron(j.Schedule)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func subtleEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func bearer(h string) string {
	const p = "Bearer "
	if strings.HasPrefix(h, p) {
		return h[len(p):]
	}
	return ""
}

func sanitizeName(name string) string {
	return runner.SanitizeName(name)
}
