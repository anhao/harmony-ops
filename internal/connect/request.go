// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package connect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// NewAPIClient reads credentials only from a local file. A process exchanges the
// client secret at Huawei's fixed token endpoint, then reuses the returned token.
func NewAPIClient(ctx context.Context, path string, oauth bool) (*Client, error) {
	if path == "" {
		return nil, errors.New("this operation needs an API client credentials file (--api-client or HARMONY_OPS_API_CLIENT), or a supported OAuth client")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cred struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
		Token  string `json:"access_token"`
	}
	if json.Unmarshal(data, &cred) != nil {
		return nil, errors.New("invalid API client credential JSON")
	}
	c := &Client{baseURL: "https://connect-api.cloud.huawei.com", http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect}}
	if oauth {
		if cred.Token == "" {
			return nil, errors.New("missing OAuth access_token")
		}
		c.oauth = cred.Token
		return c, nil
	}
	if cred.ID == "" || cred.Secret == "" {
		return nil, errors.New("missing API client ID or secret")
	}
	body, _ := json.Marshal(map[string]string{"client_id": cred.ID, "client_secret": cred.Secret, "grant_type": "client_credentials"})
	raw, err := c.request(ctx, "POST", "/api/oauth2/v1/token", nil, nil, strings.NewReader(string(body)), "application/json", false)
	if err != nil {
		return nil, err
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(raw, &token) != nil || token.AccessToken == "" {
		return nil, errors.New("token exchange did not return an access token")
	}
	c.clientID, c.accessToken = cred.ID, token.AccessToken
	return c, nil
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (c *Client) Request(ctx context.Context, method, path string, q url.Values, h http.Header, body io.Reader, contentType string) ([]byte, error) {
	return c.request(ctx, method, path, q, h, body, contentType, true)
}

func (c *Client) request(ctx context.Context, method, path string, q url.Values, h http.Header, body io.Reader, contentType string, auth bool) ([]byte, error) {
	if !strings.HasPrefix(path, "/api/") || strings.ContainsAny(path, "?#") {
		return nil, errors.New("invalid Connect API path")
	}
	address := c.baseURL + path
	if len(q) > 0 {
		address += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, errors.New("invalid Connect API request")
	}
	for k, vs := range h {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if auth {
		switch {
		case c.oauth != "":
			req.Header.Set("oauth2Token", c.oauth)
		case c.accessToken != "":
			req.Header.Set("client_id", c.clientID)
			req.Header.Set("Authorization", "Bearer "+c.accessToken)
		default:
			jwt, err := c.token(time.Now())
			if err != nil {
				return nil, err
			}
			req.Header.Set("Authorization", "Bearer "+jwt)
		}
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Connect API transport failed: %w", errors.Unwrap(err))
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, responseError(res, method, path)
	}
	const limit = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, errors.New("Connect API response exceeds size limit")
	}
	return raw, nil
}
