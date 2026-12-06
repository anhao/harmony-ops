// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package connect

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"harmony-ops/internal/provisioning"
)

func signingFixture(t *testing.T) (csr, der []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subject := pkix.Name{CommonName: "test signer"}
	req, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: subject}, key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{Subject: subject, SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	der, err = x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: req}), der
}

func TestEnsureReleaseOverHTTPS(t *testing.T) {
	jwtKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	csr, der := signingFixture(t)
	wrongCSR, _ := signingFixture(t)
	for _, scenario := range []string{"empty", "existing", "wrong-key", "expired", "ambiguous", "pinned", "missing-list", "list-error", "unavailable", "lost-reply", "concurrent", "exact", "exact-empty", "wrong-created-key"} {
		t.Run(scenario, func(t *testing.T) {
			var mu sync.Mutex
			issued := false
			visible := true
			creates := 0
			var server *httptest.Server
			server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				entry := map[string]any{"id": "cert-a", "certName": "release", "certType": 2, "expireTime": time.Now().Add(time.Hour).UnixMilli(), "certDownloadUrl": server.URL + "/signed?sig=test-signature"}
				if r.URL.Path != "/signed" && (r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")) {
					t.Error("unexpected Connect API headers or method")
				}
				switch r.URL.Path {
				case "/api/publish/v3/cert/list":
					result := map[string]any{"ret": map[string]int{"code": 0}}
					rows := []any{}
					switch scenario {
					case "missing-list":
						json.NewEncoder(w).Encode(result)
						return
					case "list-error":
						http.Error(w, "unavailable", 503)
						return
					case "expired":
						entry["expireTime"] = time.Now().Add(-time.Minute).UnixMilli()
						rows = append(rows, entry)
					case "existing", "wrong-key", "ambiguous", "pinned", "unavailable", "exact":
						rows = append(rows, entry)
					default:
						if issued && visible {
							rows = append(rows, entry)
						}
					}
					if scenario == "ambiguous" || scenario == "pinned" {
						rows = append(rows, map[string]any{"id": "cert-b", "certType": 2, "certDownloadUrl": entry["certDownloadUrl"]})
					}
					result["certList"] = rows
					json.NewEncoder(w).Encode(result)
				case "/api/publish/v3/cert":
					creates++
					issued = true
					var body struct {
						CSR      string
						CertName string
						CertType int
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.CSR != string(csr) || body.CertName != "release" || body.CertType != 2 {
						t.Error("invalid creation payload")
					}
					if scenario == "lost-reply" {
						visible = false
						http.Error(w, "ambiguous", 502)
						return
					}
					json.NewEncoder(w).Encode(map[string]any{"ret": map[string]int{"code": 0}, "certInfo": entry})
				case "/signed":
					if r.Header.Get("Authorization") != "" || r.Method != "GET" || r.URL.Query().Get("sig") != "test-signature" {
						t.Error("incorrect storage request")
					}
					if scenario == "unavailable" {
						http.Error(w, "expired URL", 403)
						return
					}
					if scenario == "wrong-created-key" {
						_, other := signingFixture(t)
						w.Write(other)
						return
					}
					w.Write(der)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client := &Client{baseURL: server.URL, http: server.Client(), issuer: "test", keyID: "test", key: jwtKey}
			opts := provisioning.EnsureOptions{CSR: csr, Name: "release", StateBase: filepath.Join(t.TempDir(), "cert-request")}
			if scenario == "wrong-key" {
				opts.CSR = wrongCSR
			}
			if scenario == "pinned" {
				opts.ID = "cert-b"
			}
			if strings.HasPrefix(scenario, "exact") {
				opts.CSR = nil
				opts.LocalCertificate = der
			}
			run := func() (string, error) {
				res, err := provisioning.EnsureReleaseCertificate(context.Background(), client, opts)
				if err == nil && (len(res.Artifact) == 0 || res.Certificate.ID == "" || len(res.SHA256) != 64) {
					return "", fmt.Errorf("incomplete result")
				}
				return res.Action, err
			}
			count := func(want int) {
				t.Helper()
				mu.Lock()
				defer mu.Unlock()
				if creates != want {
					t.Fatalf("creates=%d, expected %d", creates, want)
				}
			}
			check := func(want string) {
				t.Helper()
				action, err := run()
				if want == "error" {
					if err == nil {
						t.Fatal("expected failure")
					}
					return
				}
				if err != nil || action != want {
					t.Fatalf("action=%s err=%v", action, err)
				}
			}
			switch scenario {
			case "empty":
				check("created")
				check("reused")
				count(1)
			case "existing", "exact", "pinned":
				check("reused")
				count(0)
			case "lost-reply":
				check("error")
				check("error")
				count(1)
				mu.Lock()
				visible = true
				mu.Unlock()
				check("reused")
				count(1)
			case "concurrent":
				var wg sync.WaitGroup
				for range 4 {
					wg.Add(1)
					go func() {
						defer wg.Done()
						if _, err := run(); err != nil {
							t.Errorf("ensure: %v", err)
						}
					}()
				}
				wg.Wait()
				count(1)
			case "wrong-created-key":
				check("error")
				count(1)
			default:
				check("error")
				count(0)
			}
		})
	}
}
