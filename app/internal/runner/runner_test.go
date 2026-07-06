package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"pbsbackup/internal/config"
)

// fakeEngineSrc mimics proxmoxbackupgo.exe closely enough to exercise the
// runner: it emits the chunk lines the runner parses and exits non-zero when
// asked, matching the (patched) engine's failure behavior.
const fakeEngineSrc = `package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println("Starting backup")
	fmt.Println("New chunk[aaaa] 100 bytes")
	fmt.Println("Reuse chunk[bbbb] 50 bytes")
	fmt.Println("New chunk[cccc] 200 bytes")
	fmt.Println("New 2, Reused 1, backup took 1s.")
	if os.Getenv("FAKE_ENGINE_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "BACKUP FAILED: boom")
		os.Exit(1)
	}
	os.Exit(0)
}
`

// buildFakeEngine compiles the fake engine to an exe and returns its path.
func buildFakeEngine(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH; skipping subprocess test")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(fakeEngineSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "fakeengine.exe")
	cmd := exec.Command("go", "build", "-o", out, src)
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake engine: %v\n%s", err, b)
	}
	return out
}

func testJob() *config.Job {
	return &config.Job{
		ID:              "abc123",
		Name:            "Test Job",
		BaseURL:         "https://pbs:8007",
		AuthID:          "u@pbs!t",
		Secret:          "secret",
		Datastore:       "ds",
		BackupSourceDir: dirForOS(),
	}
}

func dirForOS() string {
	if runtime.GOOS == "windows" {
		return `C:\Temp`
	}
	return "/tmp"
}

func TestRunSuccessParsesProgress(t *testing.T) {
	engine := buildFakeEngine(t)
	base := t.TempDir()
	r := New(engine, filepath.Join(base, "work"), filepath.Join(base, "logs"))

	res, err := r.Run(context.Background(), testJob())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success, got error %q", res.Error)
	}
	if res.NewChunks != 2 || res.ReusedChunks != 1 {
		t.Fatalf("counters wrong: new=%d reused=%d", res.NewChunks, res.ReusedChunks)
	}
	if res.Bytes != 350 {
		t.Fatalf("bytes wrong: %d", res.Bytes)
	}
	if b, err := os.ReadFile(res.LogPath); err != nil || len(b) == 0 {
		t.Fatalf("expected non-empty log at %s (err %v)", res.LogPath, err)
	}
	if len(r.History()) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(r.History()))
	}
	if r.Running() {
		t.Fatal("runner should be idle after run")
	}
	// Transient engine config must be cleaned up.
	if _, err := os.Stat(filepath.Join(base, "work", "job-abc123.json")); !os.IsNotExist(err) {
		t.Fatal("engine config not cleaned up")
	}
}

func TestRunFailureReportedFromExitCode(t *testing.T) {
	engine := buildFakeEngine(t)
	base := t.TempDir()
	r := New(engine, filepath.Join(base, "work"), filepath.Join(base, "logs"))

	os.Setenv("FAKE_ENGINE_FAIL", "1")
	defer os.Unsetenv("FAKE_ENGINE_FAIL")

	res, err := r.Run(context.Background(), testJob())
	if err == nil {
		t.Fatal("expected error from failed engine")
	}
	if res.Success {
		t.Fatal("result should not be success")
	}
	if res.Error == "" {
		t.Fatal("expected error string")
	}
}

func TestRunRejectsInvalidJob(t *testing.T) {
	engine := buildFakeEngine(t)
	base := t.TempDir()
	r := New(engine, filepath.Join(base, "work"), filepath.Join(base, "logs"))
	bad := testJob()
	bad.Datastore = ""
	if _, err := r.Run(context.Background(), bad); err == nil {
		t.Fatal("expected validation error before spawning engine")
	}
}
