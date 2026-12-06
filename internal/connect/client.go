// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package connect implements Service Account access to Huawei Connect API.
package connect

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

type Client struct {
	baseURL                      string
	clientID, accessToken, oauth string
	http                         *http.Client
	key                          *rsa.PrivateKey
	keyID, issuer                string
}

func New(path string) (*Client, error) {
	if path == "" {
		return nil, errors.New("provide --credentials or HARMONY_OPS_CREDENTIALS with a local Service Account JSON path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read credential file: %w", err)
	}
	return FromCredentials(data)
}

func FromCredentials(data []byte) (*Client, error) {
	var cred struct {
		KeyID      string `json:"key_id"`
		Issuer     string `json:"sub_account"`
		PrivateKey string `json:"private_key"`
	}
	if json.Unmarshal(data, &cred) != nil || cred.KeyID == "" || cred.Issuer == "" {
		return nil, errors.New("invalid Service Account credential fields")
	}
	block, _ := pem.Decode([]byte(cred.PrivateKey))
	if block == nil {
		return nil, errors.New("missing PEM private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("expected PKCS#8 private key")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("expected RSA private key")
	}
	return &Client{baseURL: "https://connect-api.cloud.huawei.com", http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, key: key, keyID: cred.KeyID, issuer: cred.Issuer}, nil
}

func (c *Client) token(now time.Time) (string, error) {
	enc := base64.RawURLEncoding
	header, _ := json.Marshal(map[string]string{"alg": "PS256", "typ": "JWT", "kid": c.keyID})
	claims, _ := json.Marshal(map[string]any{"iss": c.issuer, "aud": "https://oauth-login.cloud.huawei.com/oauth2/v3/token", "iat": now.Unix(), "exp": now.Unix() + 3600})
	message := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(message))
	sig, err := rsa.SignPSS(rand.Reader, c.key, crypto.SHA256, digest[:], &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	if err != nil {
		return "", fmt.Errorf("sign Service Account JWT: %w", err)
	}
	return message + "." + enc.EncodeToString(sig), nil
}

func (c *Client) AccountRef() string {
	identity := c.issuer
	if c.clientID != "" {
		identity = "api-client:" + c.clientID
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(identity)))
}

// DownloadCertificate uses the storage URL's own authorization. Errors exclude
// the URL because its query can contain a temporary signature.
func (c *Client) DownloadCertificate(ctx context.Context, address string) ([]byte, error) {
	return c.Download(ctx, address, 1<<20)
}

// Download follows an HTTPS URL returned by Huawei without sending Connect credentials.
func (c *Client) Download(ctx context.Context, address string, limit int64) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("invalid HTTPS file download URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("invalid file download request")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("file download failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("file download HTTP %d", res.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("incomplete or oversized file download")
	}
	return data, nil
}

func (c *Client) Post(ctx context.Context, path string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	data, err = c.Request(ctx, http.MethodPost, path, nil, nil, bytes.NewReader(data), "application/json")
	if err != nil {
		return err
	}
	var envelope struct {
		Ret struct {
			Code *int `json:"code"`
		} `json:"ret"`
	}
	if json.Unmarshal(data, &envelope) != nil || envelope.Ret.Code == nil {
		return errors.New("missing or invalid Connect API result code")
	}
	if *envelope.Ret.Code != 0 {
		return fmt.Errorf("Connect API returned business code %d", *envelope.Ret.Code)
	}
	return json.Unmarshal(data, out)
}
