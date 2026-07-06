package config

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretRoundTrip(t *testing.T) {
	enc, err := encryptSecret("hunter2")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !isEncrypted(enc) {
		t.Fatalf("encrypted value missing marker: %q", enc)
	}
	if strings.Contains(enc, "hunter2") {
		t.Fatalf("plaintext leaked into stored value: %q", enc)
	}
	dec, err := decryptSecret(enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if dec != "hunter2" {
		t.Fatalf("round trip mismatch: got %q", dec)
	}
	// Empty stays empty.
	if e, _ := encryptSecret(""); e != "" {
		t.Fatalf("empty should encrypt to empty, got %q", e)
	}
	// Plaintext without marker passes through decrypt unchanged.
	if d, _ := decryptSecret("plainlegacy"); d != "plainlegacy" {
		t.Fatalf("legacy plaintext should pass through, got %q", d)
	}
}

func sampleJob() *Job {
	return &Job{
		Name:            "Docs nightly",
		Enabled:         true,
		Schedule:        "0 2 * * *",
		BaseURL:         "https://pbs.example:8007",
		AuthID:          "user@pbs!token",
		Secret:          "s3cr3t",
		Datastore:       "store1",
		BackupSourceDir: `C:\Docs`,
		UseVSS:          true,
	}
}

func TestStoreUpsertEncryptsAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.Upsert(sampleJob())
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if saved.ID == "" {
		t.Fatal("expected generated ID")
	}
	if !isEncrypted(saved.Secret) {
		t.Fatalf("secret should be stored encrypted, got %q", saved.Secret)
	}

	// Reopen from disk and confirm the secret survives and decrypts.
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Get(saved.ID)
	if err != nil {
		t.Fatalf("get after reopen: %v", err)
	}
	ecJSON, err := got.EngineConfigJSON()
	if err != nil {
		t.Fatalf("engine config: %v", err)
	}
	var ec map[string]any
	if err := json.Unmarshal(ecJSON, &ec); err != nil {
		t.Fatal(err)
	}
	if ec["secret"] != "s3cr3t" {
		t.Fatalf("engine config secret wrong: %v", ec["secret"])
	}
	if ec["backupdir"] != `C:\Docs` {
		t.Fatalf("engine config backupdir wrong: %v", ec["backupdir"])
	}
}

func TestUpsertKeepsSecretWhenBlank(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.json")
	s, _ := Open(path)
	saved, _ := s.Upsert(sampleJob())

	// Simulate the UI round-trip: it received a redacted job (blank secret) and
	// submits it back unchanged. The stored secret must be preserved.
	redacted := saved.Redacted()
	if redacted.Secret != "" {
		t.Fatalf("redacted secret should be blank, got %q", redacted.Secret)
	}
	if !saved.HasSecret() {
		t.Fatal("saved job should report HasSecret")
	}
	redacted.Name = "renamed"
	updated, err := s.Upsert(redacted)
	if err != nil {
		t.Fatalf("upsert update: %v", err)
	}
	if updated.Secret != saved.Secret {
		t.Fatalf("secret not preserved: was %q now %q", saved.Secret, updated.Secret)
	}
	if updated.Name != "renamed" {
		t.Fatalf("name not updated: %q", updated.Name)
	}

	// Supplying a new secret replaces it.
	withNew := updated.Redacted()
	withNew.Secret = "newsecret"
	updated2, _ := s.Upsert(withNew)
	dec, _ := decryptSecret(updated2.Secret)
	if dec != "newsecret" {
		t.Fatalf("new secret not applied, got %q", dec)
	}
}

func TestValidate(t *testing.T) {
	if err := sampleJob().Validate(); err != nil {
		t.Fatalf("valid job rejected: %v", err)
	}
	bad := sampleJob()
	bad.Datastore = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for missing datastore")
	}
}

func TestDeleteAndPause(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.json")
	s, _ := Open(path)
	saved, _ := s.Upsert(sampleJob())
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(path)
	if !s2.Paused() {
		t.Fatal("paused flag not persisted")
	}
	if err := s2.Delete(saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Get(saved.ID); err == nil {
		t.Fatal("expected job to be deleted")
	}
}
