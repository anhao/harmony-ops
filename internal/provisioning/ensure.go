// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofrs/flock"
	"harmony-ops/internal/signing"
)

type CertificateAPI interface {
	API
	DownloadCertificate(context.Context, string) ([]byte, error)
}

type EnsureOptions struct {
	CertType         int
	CSR              []byte
	LocalCertificate []byte
	Name             string
	ID               string
	// StateBase is unique per Service Account and shared by its local projects.
	StateBase string
}

type EnsuredCertificate struct {
	Action      string      `json:"action"`
	Certificate Certificate `json:"certificate"`
	SHA256      string      `json:"sha256"`
	Artifact    []byte      `json:"-"`
}

func signingIdentity(o EnsureOptions) (key []byte, exact []byte, err error) {
	if len(o.LocalCertificate) > 0 {
		if len(o.CSR) > 0 {
			return nil, nil, errors.New("choose one signing identity: CSR or local certificate")
		}
		cert, err := signing.Leaf(o.LocalCertificate)
		if err != nil {
			return nil, nil, err
		}
		return cert.RawSubjectPublicKeyInfo, cert.Raw, nil
	}
	trimmed := bytes.TrimSpace(o.CSR)
	block, rest := pem.Decode(trimmed)
	if block == nil || (block.Type != "CERTIFICATE REQUEST" && block.Type != "NEW CERTIFICATE REQUEST") || len(block.Headers) != 0 || len(rest) != 0 || !bytes.HasPrefix(trimmed, []byte("-----BEGIN "+block.Type+"-----")) || bytes.Count(trimmed, []byte("-----BEGIN ")) != 1 {
		return nil, nil, errors.New("provide a PEM signing CSR or an existing signing certificate")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		return nil, nil, errors.New("invalid signing CSR or signature")
	}
	return csr.RawSubjectPublicKeyInfo, nil, nil
}

var errNoMatchingCertificate = errors.New("no valid matching certificate")

// match examines remote certificate bytes, since certName is only a label.
func match(ctx context.Context, api CertificateAPI, entries []certEntry, key, exact []byte, id string, certType int) (EnsuredCertificate, error) {
	var result EnsuredCertificate
	now := time.Now()
	for _, entry := range entries {
		if id != "" && entry.ID != id {
			continue
		}
		if entry.ExpiresAt != 0 && entry.ExpiresAt <= now.UnixMilli() {
			continue
		}
		data, err := api.DownloadCertificate(ctx, entry.DownloadURL)
		if err != nil {
			return result, err
		}
		cert, err := signing.Leaf(data)
		if err != nil {
			return result, err
		}
		if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) || (key != nil && !bytes.Equal(cert.RawSubjectPublicKeyInfo, key)) {
			continue
		}
		if exact != nil && !bytes.Equal(exact, cert.Raw) {
			continue
		}
		if result.Certificate.ID != "" {
			return result, errors.New("multiple matching certificates; select the desired --cert-id")
		}
		result = EnsuredCertificate{Action: "reused", Certificate: entry.Certificate, SHA256: fmt.Sprintf("%x", sha256.Sum256(cert.Raw)), Artifact: data}
	}
	if result.Certificate.ID == "" {
		return result, fmt.Errorf("%w: no valid matching %s certificate; check the signing identity, certificate ID and expiry", errNoMatchingCertificate, CertKindLabel(certType))
	}
	return result, nil
}

// SelectReleaseCertificate downloads an existing release certificate by its exact
// account ID. The caller is explicitly selecting the identity for future reuse.
func SelectReleaseCertificate(ctx context.Context, api CertificateAPI, id string) (EnsuredCertificate, error) {
	if id == "" {
		return EnsuredCertificate{}, errors.New("an existing release certificate ID is required")
	}
	entries, err := releaseEntries(ctx, api)
	if err != nil {
		return EnsuredCertificate{}, err
	}
	return match(ctx, api, entries, nil, nil, id, CertTypeRelease)
}

func clearPending(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func isDefinitiveCertReject(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "204144856") || strings.Contains(msg, "no permission") || strings.Contains(msg, "203489281") || strings.Contains(msg, "invalid csr")
}

// Keep a persistent receipt until the issued identity is visible in the remote
// list. An interrupted process leaves this receipt behind but releases the lock.
func EnsureReleaseCertificate(ctx context.Context, api CertificateAPI, o EnsureOptions) (EnsuredCertificate, error) {
	o.CertType = CertTypeRelease
	return EnsureCertificate(ctx, api, o)
}

func EnsureCertificate(ctx context.Context, api CertificateAPI, o EnsureOptions) (EnsuredCertificate, error) {
	var empty EnsuredCertificate
	certType := o.CertType
	if certType == 0 {
		certType = CertTypeRelease
	}
	if certType != CertTypeRelease && certType != CertTypeDeveloperID {
		return empty, fmt.Errorf("ensure only supports release (2) or developer-id (6) certificates, got %d", certType)
	}
	key, exact, err := signingIdentity(o)
	if err != nil {
		return empty, err
	}
	if o.StateBase == "" {
		return empty, errors.New("missing certificate request state path")
	}
	lock := flock.New(o.StateBase + ".lock")
	held, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return empty, err
	}
	if !held {
		return empty, errors.New("could not acquire certificate lock")
	}
	defer lock.Unlock()
	entries, err := certEntries(ctx, api, certType)
	if err != nil {
		return empty, err
	}
	pending := o.StateBase + ".pending"
	identity := fmt.Sprintf("%x", sha256.Sum256(key))
	if len(entries) > 0 {
		result, err := match(ctx, api, entries, key, exact, o.ID, certType)
		if err == nil {
			receipt, rerr := os.ReadFile(pending)
			if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				return empty, rerr
			}
			if string(receipt) == identity {
				if cerr := clearPending(pending); cerr != nil {
					return empty, cerr
				}
			}
			return result, nil
		}
		if certType == CertTypeRelease || !errors.Is(err, errNoMatchingCertificate) || o.ID != "" || len(o.CSR) == 0 {
			return empty, err
		}
		if len(entries) >= MaxDeveloperIDCertificates {
			return empty, fmt.Errorf("account already has %d Developer ID certificates (Huawei limit); reuse one with --cert-id or delete an unused certificate first", len(entries))
		}
	}
	if o.ID != "" || len(o.CSR) == 0 {
		return empty, fmt.Errorf("%s certificate list is empty; a signing CSR is required to request a new certificate without --cert-id", CertKindLabel(certType))
	}
	if strings.TrimSpace(o.Name) == "" || utf8.RuneCountInString(o.Name) > 100 || len(o.CSR) > 2048 {
		return empty, errors.New("creation requires a certificate name of 1–100 characters and a CSR of at most 2048 bytes")
	}
	f, err := os.OpenFile(pending, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return empty, fmt.Errorf("previous creation is pending; reconcile the remote certificate list before retrying (%s)", filepath.Clean(pending))
	}
	if err != nil {
		return empty, err
	}
	_, err = f.WriteString(identity)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		_ = clearPending(pending)
		return empty, errors.Join(err, closeErr)
	}
	var reply struct {
		Info certEntry `json:"certInfo"`
	}
	err = api.Post(ctx, "/api/publish/v3/cert", map[string]any{"certType": certType, "certName": o.Name, "csr": string(o.CSR)}, &reply)
	if err != nil {
		if isDefinitiveCertReject(err) {
			_ = clearPending(pending)
			if certType == CertTypeDeveloperID {
				return empty, FormatDeveloperIDError(err, "certificate")
			}
			return empty, err
		}
		return empty, fmt.Errorf("creation outcome unknown; rerun ensure to reconcile without resubmitting: %w", err)
	}
	if reply.Info.ID == "" || reply.Info.Type != certType {
		return empty, errors.New("incomplete creation response; rerun ensure to reconcile")
	}
	result, err := match(ctx, api, []certEntry{reply.Info}, key, nil, reply.Info.ID, certType)
	if err != nil {
		return empty, fmt.Errorf("created certificate requires reconciliation: %w", err)
	}
	_ = clearPending(pending)
	result.Action = "created"
	return result, nil
}
