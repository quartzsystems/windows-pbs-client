// Package client is a tiny HTTP client the tray app uses to talk to the local
// service API. It is intentionally decoupled from the api package (small DTOs
// instead of shared types) so the tray binary stays lean.
package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"pbsbackup/internal/config"
)

// Status is the subset of /api/status the tray needs.
type Status struct {
	Paused  bool       `json:"paused"`
	Running bool       `json:"running"`
	Current *Progress  `json:"current"`
	Last    *Result    `json:"last"`
	Jobs    []JobBrief `json:"jobs"`
}

type Progress struct {
	JobName      string `json:"jobName"`
	NewChunks    uint64 `json:"newChunks"`
	ReusedChunks uint64 `json:"reusedChunks"`
}

type Result struct {
	JobName string `json:"jobName"`
	Success bool   `json:"success"`
}

type JobBrief struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// Client talks to the loopback API.
type Client struct {
	base  string
	token string
	hc    *http.Client
}

// New builds a client from the persisted token and port.
func New() (*Client, error) {
	token, err := config.LoadToken()
	if err != nil {
		return nil, fmt.Errorf("read API token (is the service installed and running?): %w", err)
	}
	return &Client{
		base:  fmt.Sprintf("http://127.0.0.1:%d", config.LoadPort()),
		token: token,
		hc:    &http.Client{Timeout: 5 * time.Second},
	}, nil
}

// DashboardURL returns the browser URL, carrying the token in the fragment so
// the page can authenticate its API calls.
func (c *Client) DashboardURL() string {
	return fmt.Sprintf("%s/#token=%s", c.base, c.token)
}

func (c *Client) do(method, path string, body any) ([]byte, int, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("X-Api-Token", c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return b, resp.StatusCode, nil
}

// Status fetches the current status.
func (c *Client) Status() (*Status, error) {
	b, code, err := c.do(http.MethodGet, "/api/status", nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("status %d", code)
	}
	var s Status
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// RunJob triggers a job. A 409 means a backup is already running.
func (c *Client) RunJob(id string) error {
	_, code, err := c.do(http.MethodPost, "/api/jobs/"+id+"/run", nil)
	if err != nil {
		return err
	}
	if code == http.StatusConflict {
		return fmt.Errorf("a backup is already running")
	}
	if code != http.StatusAccepted {
		return fmt.Errorf("unexpected status %d", code)
	}
	return nil
}

// SetPaused pauses or resumes the schedule.
func (c *Client) SetPaused(paused bool) error {
	_, code, err := c.do(http.MethodPost, "/api/schedule/pause", map[string]bool{"paused": paused})
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("unexpected status %d", code)
	}
	return nil
}
