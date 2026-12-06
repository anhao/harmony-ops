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

// match examines remote certificate bytes, since certName is only a label.
func match(ctx context.Context, api CertificateAPI, entries []certEntry, key, exact []byte, id string) (EnsuredCertificate, error) {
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
		return result, errors.New("no valid matching release certificate; check the signing identity, certificate ID and expiry")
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
	return match(ctx, api, entries, nil, nil, id)
}

func clearPending(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Keep a persistent receipt until the issued identity is visible in the remote
// list. An interrupted process leaves this receipt behind but releases the lock.
func EnsureReleaseCertificate(ctx context.Context, api CertificateAPI, o EnsureOptions) (EnsuredCertificate, error) {
	var empty EnsuredCertificate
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
	entries, err := releaseEntries(ctx, api)
	if err != nil {
		return empty, err
	}
	pending := o.StateBase + ".pending"
	identity := fmt.Sprintf("%x", sha256.Sum256(key))
	if len(entries) > 0 {
		result, err := match(ctx, api, entries, key, exact, o.ID)
		if err != nil {
			return empty, err
		}
		receipt, err := os.ReadFile(pending)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return empty, err
		}
		if string(receipt) == identity {
			if err := clearPending(pending); err != nil {
				return empty, err
			}
		}
		return result, nil
	}
	if o.ID != "" || len(o.CSR) == 0 {
		return empty, errors.New("release certificate list is empty; a signing CSR is required to request a new certificate without --cert-id")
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
	err = api.Post(ctx, "/api/publish/v3/cert", map[string]any{"certType": release, "certName": o.Name, "csr": string(o.CSR)}, &reply)
	if err != nil {
		return empty, fmt.Errorf("creation outcome unknown; rerun ensure to reconcile without resubmitting: %w", err)
	}
	if reply.Info.ID == "" || reply.Info.Type != release {
		return empty, errors.New("incomplete creation response; rerun ensure to reconcile")
	}
	result, err := match(ctx, api, []certEntry{reply.Info}, key, nil, reply.Info.ID)
	if err != nil {
		return empty, fmt.Errorf("created certificate requires reconciliation: %w", err)
	}
	result.Action = "created"
	return result, nil
}
