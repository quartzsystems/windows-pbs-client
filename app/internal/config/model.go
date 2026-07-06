package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SMTPMail is one from/to pair for notifications.
type SMTPMail struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// SMTPTemplate holds the Go-template subject/body used by the engine.
type SMTPTemplate struct {
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body,omitempty"`
}

// SMTPConfig mirrors the engine's SMTP settings. Password is stored encrypted
// at rest (see Store) exactly like Job.Secret.
type SMTPConfig struct {
	Host     string        `json:"host"`
	Port     string        `json:"port"`
	Username string        `json:"username"`
	Password string        `json:"password"`
	Insecure bool          `json:"insecure"`
	Mails    []SMTPMail    `json:"mails"`
	Template *SMTPTemplate `json:"template,omitempty"`
}

// Job is one named, schedulable backup configuration. Its fields map onto the
// engine's config (directorybackup/config.go); Secret and SMTP.Password are
// held encrypted while at rest and decrypted only when building an engine
// config to run.
type Job struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Schedule string `json:"schedule"` // cron expression, e.g. "0 2 * * *"

	// PBS target
	BaseURL         string `json:"baseurl"`
	CertFingerprint string `json:"certfingerprint"`
	AuthID          string `json:"authid"`
	Secret          string `json:"secret"` // encrypted at rest
	Datastore       string `json:"datastore"`
	Namespace       string `json:"namespace"`
	BackupID        string `json:"backup-id"`

	// Source
	BackupSourceDir string `json:"backupdir"`
	UseVSS          bool   `json:"usevss"`

	// Optional notifications
	SMTP *SMTPConfig `json:"smtp,omitempty"`
}

// Validate checks the fields required for a runnable backup. It mirrors the
// engine's own validation (directorybackup/config.go Config.valid) so failures
// are caught before we ever spawn the subprocess (the engine pops a GUI dialog
// on invalid config, which would hang under a service).
func (j *Job) Validate() error {
	var missing []string
	if strings.TrimSpace(j.Name) == "" {
		missing = append(missing, "name")
	}
	if j.BaseURL == "" {
		missing = append(missing, "baseurl")
	}
	if j.AuthID == "" {
		missing = append(missing, "authid")
	}
	if j.Secret == "" {
		missing = append(missing, "secret")
	}
	if j.Datastore == "" {
		missing = append(missing, "datastore")
	}
	if j.BackupSourceDir == "" {
		missing = append(missing, "backupdir")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required fields: %s", strings.Join(missing, ", "))
	}
	if j.SMTP != nil {
		if j.SMTP.Host == "" || j.SMTP.Port == "" || j.SMTP.Username == "" || j.SMTP.Password == "" {
			return fmt.Errorf("smtp enabled but host/port/username/password incomplete")
		}
		if len(j.SMTP.Mails) == 0 {
			return fmt.Errorf("smtp enabled but no from/to mail pairs configured")
		}
		for i, m := range j.SMTP.Mails {
			if m.From == "" || m.To == "" {
				return fmt.Errorf("smtp mail #%d missing from/to", i+1)
			}
		}
	}
	return nil
}

// engineConfig is the exact JSON shape the engine expects via -config
// (see directorybackup/config.go). Kept separate from Job so storage and engine
// models can evolve independently.
type engineConfig struct {
	BaseURL         string           `json:"baseurl"`
	CertFingerprint string           `json:"certfingerprint"`
	AuthID          string           `json:"authid"`
	Secret          string           `json:"secret"`
	Datastore       string           `json:"datastore"`
	Namespace       string           `json:"namespace"`
	BackupID        string           `json:"backup-id"`
	BackupSourceDir string           `json:"backupdir"`
	PxarOut         string           `json:"pxarout"`
	UseVSS          bool             `json:"usevss"`
	SMTP            *engineSMTPConfig `json:"smtp,omitempty"`
}

type engineSMTPConfig struct {
	Host     string             `json:"host"`
	Port     string             `json:"port"`
	Username string             `json:"username"`
	Password string             `json:"password"`
	Insecure bool               `json:"insecure"`
	Mails    []SMTPMail         `json:"mails"`
	Template *SMTPTemplate      `json:"template,omitempty"`
}

// EngineConfigJSON renders the engine -config JSON for this job, decrypting
// secrets in the process. The returned bytes contain plaintext credentials and
// must be written only to the ACL-restricted work dir and deleted after use.
func (j *Job) EngineConfigJSON() ([]byte, error) {
	secret, err := decryptSecret(j.Secret)
	if err != nil {
		return nil, fmt.Errorf("decrypt secret: %w", err)
	}
	ec := engineConfig{
		BaseURL:         j.BaseURL,
		CertFingerprint: j.CertFingerprint,
		AuthID:          j.AuthID,
		Secret:          secret,
		Datastore:       j.Datastore,
		Namespace:       j.Namespace,
		BackupID:        j.BackupID,
		BackupSourceDir: j.BackupSourceDir,
		UseVSS:          j.UseVSS,
	}
	if j.SMTP != nil {
		pw, err := decryptSecret(j.SMTP.Password)
		if err != nil {
			return nil, fmt.Errorf("decrypt smtp password: %w", err)
		}
		ec.SMTP = &engineSMTPConfig{
			Host:     j.SMTP.Host,
			Port:     j.SMTP.Port,
			Username: j.SMTP.Username,
			Password: pw,
			Insecure: j.SMTP.Insecure,
			Mails:    j.SMTP.Mails,
			Template: j.SMTP.Template,
		}
	}
	return json.MarshalIndent(ec, "", "  ")
}

// Redacted returns a copy of the job safe to send to the UI, with secret fields
// blanked. The UI submits an empty secret to mean "leave it unchanged" (see
// Store.Upsert); a non-empty value replaces it. Use HasSecret/HasSMTPPassword
// to tell the UI whether a value is already stored.
func (j *Job) Redacted() *Job {
	cp := cloneJob(j)
	cp.Secret = ""
	if cp.SMTP != nil {
		cp.SMTP.Password = ""
	}
	return cp
}

// DecryptedSecret returns the plaintext PBS secret for this job.
func (j *Job) DecryptedSecret() (string, error) { return decryptSecret(j.Secret) }

// HasSecret reports whether a PBS secret is stored for this job.
func (j *Job) HasSecret() bool { return j.Secret != "" }

// HasSMTPPassword reports whether an SMTP password is stored for this job.
func (j *Job) HasSMTPPassword() bool { return j.SMTP != nil && j.SMTP.Password != "" }
