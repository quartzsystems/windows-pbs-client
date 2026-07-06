// Package pbs provides a lightweight, dependency-free connectivity check
// against a Proxmox Backup Server, matching how the engine authenticates
// (Authorization: PBSAPIToken=<authid>:<secret>) and verifies the TLS cert by
// SHA-256 fingerprint (see pbscommon/pbsapi.go).
package pbs

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TestParams are the fields needed to probe a datastore.
type TestParams struct {
	BaseURL         string
	AuthID          string
	Secret          string
	Datastore       string
	Namespace       string
	CertFingerprint string
}

// TestConnection verifies that the server is reachable, the certificate
// matches the configured fingerprint (when given), the credentials are
// accepted, and the datastore is listable. It returns nil on success.
func TestConnection(p TestParams) error {
	if p.BaseURL == "" || p.AuthID == "" || p.Secret == "" || p.Datastore == "" {
		return fmt.Errorf("baseurl, authid, secret and datastore are required")
	}

	tlsCfg := &tls.Config{InsecureSkipVerify: true}
	if fp := strings.ReplaceAll(p.CertFingerprint, ":", ""); fp != "" {
		want := strings.ToLower(fp)
		tlsCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return fmt.Errorf("server presented no certificate")
			}
			got := sha256.Sum256(rawCerts[0])
			if hex.EncodeToString(got[:]) != want {
				return fmt.Errorf("certificate fingerprint mismatch (expected %s, got %s)", want, hex.EncodeToString(got[:]))
			}
			return nil
		}
	}

	client := &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{TLSClientConfig: tlsCfg},
	}

	q := url.Values{}
	if p.Namespace != "" {
		q.Set("ns", p.Namespace)
	}
	endpoint := fmt.Sprintf("%s/api2/json/admin/datastore/%s/snapshots?%s",
		strings.TrimRight(p.BaseURL, "/"), url.PathEscape(p.Datastore), q.Encode())

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("PBSAPIToken=%s:%s", p.AuthID, p.Secret))

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("connection failed: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("authentication rejected (HTTP %d): check auth id and secret", resp.StatusCode)
	case http.StatusNotFound:
		return fmt.Errorf("datastore %q not found (HTTP 404)", p.Datastore)
	default:
		return fmt.Errorf("unexpected response: HTTP %d", resp.StatusCode)
	}
}
