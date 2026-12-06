// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package connect

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harmony-ops/internal/provisioning"
)

func TestCertificateListProtocol(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	credential, _ := json.Marshal(map[string]string{"key_id": "test-key", "sub_account": "test-issuer", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))})
	path := filepath.Join(t.TempDir(), "cred.json")
	if err := os.WriteFile(path, credential, 0600); err != nil {
		t.Fatal(err)
	}
	client, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, body string
		count      int
		bad        bool
	}{
		{"schema", `{"ret":{"code":0},"certInfo":[{"id":"A","certName":"release","certType":2}]}`, 1, false},
		{"example", `{"ret":{"code":0},"certList":[{"id":"B","certType":2}]}`, 1, false},
		{"empty", `{"ret":{"code":0},"certList":[]}`, 0, false},
		{"unknown", `{"ret":{"code":0},"other":[]}`, 0, true},
		{"null", `{"ret":{"code":0},"certList":null}`, 0, true},
		{"business error", `{"ret":{"code":123},"certList":[]}`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/api/publish/v3/cert/list" {
					t.Errorf("unexpected route %s %s", r.Method, r.URL.Path)
				}
				body, _ := io.ReadAll(r.Body)
				if string(body) != `{"certType":2}` {
					t.Errorf("unexpected body %s", body)
				}
				token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
				parts := strings.Split(token, ".")
				if !ok || len(parts) != 3 {
					t.Error("missing JWT")
					return
				}
				dec := base64.RawURLEncoding
				header, _ := dec.DecodeString(parts[0])
				claims, _ := dec.DecodeString(parts[1])
				sig, _ := dec.DecodeString(parts[2])
				var h struct{ Alg, Kid, Typ string }
				var c struct {
					Iss, Aud string
					Iat, Exp int64
				}
				if json.Unmarshal(header, &h) != nil || h.Alg != "PS256" || h.Kid != "test-key" || h.Typ != "JWT" {
					t.Error("invalid header")
				}
				if json.Unmarshal(claims, &c) != nil || c.Iss != "test-issuer" || c.Aud != "https://oauth-login.cloud.huawei.com/oauth2/v3/token" || c.Exp-c.Iat != 3600 || c.Exp <= time.Now().Unix() {
					t.Error("invalid claims")
				}
				hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
				if rsa.VerifyPSS(&key.PublicKey, crypto.SHA256, hash[:], sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}) != nil {
					t.Error("invalid signature")
				}
				fmt.Fprint(w, tc.body)
			}))
			defer ts.Close()
			client.baseURL = ts.URL
			client.http = ts.Client()
			certs, err := provisioning.ListReleaseCertificates(context.Background(), client)
			if (err != nil) != tc.bad || len(certs) != tc.count {
				t.Fatalf("count=%d, err=%v", len(certs), err)
			}
		})
	}
}
