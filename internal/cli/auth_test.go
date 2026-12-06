// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"harmony-ops/internal/config"
	"harmony-ops/internal/operations"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestAPIClientCommentsAndOAuthProducts(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARMONY_OPS_API_CLIENT", "")
	t.Setenv("HARMONY_OPS_OAUTH_CLIENT", "")
	for file, data := range map[string]string{"api.json": `{"client_id":"client","client_secret":"secret"}`, "oauth.json": `{"access_token":"user-token"}`} {
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	calls := 0
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		var reply string
		switch r.URL.Path {
		case "/api/oauth2/v1/token":
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			if body["client_secret"] != "secret" || body["grant_type"] != "client_credentials" {
				t.Fatal("bad token exchange")
			}
			reply = `{"access_token":"client-token"}`
		case "/api/marketing-api/v2/reviews/manage/dev/reviews":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer client-token" || r.Header.Get("client_id") != "client" || r.URL.Query().Get("countries") != "CN" {
				t.Fatal("bad reviews request")
			}
			reply = `{"rtnCode":0,"data":[]}`
		case "/api/pms/product-price-service/v2/manage/product":
			if r.Header.Get("oauth2Token") != "user-token" || r.Header.Get("Authorization") != "" {
				t.Fatal("mixed credentials")
			}
			reply = `{"error":{"errorCode":0}}`
		default:
			return nil, fmt.Errorf("unexpected %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
	})
	run := func(args ...string) error {
		t.Helper()
		cmd := New()
		cmd.SetArgs(args)
		var b bytes.Buffer
		cmd.SetOut(&b)
		return cmd.ExecuteContext(t.Context())
	}
	args := []string{"comments", "list", "--app-id", "a", "-p", "beginTime=0", "-p", "endTime=1", "-p", "countries=CN"}
	if err := run(args...); err == nil || calls != 0 {
		t.Fatal("missing API Client should fail before network")
	}
	if err := run("config", "import", "api-client", "api.json"); err != nil {
		t.Fatal(err)
	}
	if err := run(args...); err != nil {
		t.Fatal(err)
	}
	if err := run("products", "show", "--app-id", "a", "-p", "productId=p", "--oauth-client", "oauth.json"); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("read-only flow used %d requests", calls)
	}
}

func TestCredentialSelectionAcrossKindsAndScopes(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	t.Chdir(project)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, cr := range credentialFlags {
		t.Setenv(cr.env, "")
	}
	store, err := config.Current()
	if err != nil {
		t.Fatal(err)
	}
	put := func(scope config.Scope, kind string) {
		t.Helper()
		if _, err := store.Import(scope, kind, "", []byte("{}"), false); err != nil {
			t.Fatal(err)
		}
	}
	put(config.Global, "service-account")
	put(config.Global, "api-client")
	put(config.Project, "oauth-client")
	check := func(methods, wantKind, wantSource string) {
		t.Helper()
		k, l, err := credentialLocation(New(), methods)
		if err != nil || k != wantKind || l.Source != wantSource {
			t.Fatalf("selected %q from %q for %s, err %v", k, l.Source, methods, err)
		}
	}
	check("api-client/oauth", "oauth-client", "project")
	check(connectMethods, "service-account", "global")
	put(config.Project, "api-client")
	check(connectMethods, "api-client", "project")
	t.Setenv("HARMONY_OPS_CREDENTIALS", "env.json")
	check(connectMethods, "service-account", "environment")
	cmd := New()
	cmd.SetArgs([]string{"config", "resolve", "api-client", "--api-client", "other.json"})
	var b bytes.Buffer
	cmd.SetOut(&b)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var got config.Location
	if json.Unmarshal(b.Bytes(), &got) != nil || got.Source != "flag" || got.Path != "other.json" {
		t.Fatalf("resolve ignored flag: %v", got)
	}
	for _, args := range [][]string{{"comments", "list", "--credentials", "wrong.json"}, {"release", "status", "--app-id", "app", "--oauth-client", "wrong.json"}, {"cert", "list", "--credentials", "wrong.json", "--api-client", "other.json"}} {
		cmd := New()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil || strings.Contains(err.Error(), "no such file") {
			t.Fatalf("credential conflict was not rejected: %v", err)
		}
	}
}

func TestAppIDForBodyBasedCommands(t *testing.T) {
	op, ok := operations.Find("provision", "profile-create")
	if !ok {
		t.Fatal("missing profile operation")
	}
	params := url.Values{}
	body, err := applyAppID(op, params, json.RawMessage(`{"serial":90071992547409933}`), "target")
	if err != nil || !strings.Contains(string(body), `"appId":"target"`) || !strings.Contains(string(body), "90071992547409933") || len(params) != 0 {
		t.Fatalf("body %s, params %v, error %v", body, params, err)
	}
	if _, err := applyAppID(op, params, json.RawMessage(`{"appId":"other"}`), "target"); err == nil {
		t.Fatal("conflicting application identity accepted")
	}
	for _, name := range []string{"link-create", "link-update", "feedback-delete"} {
		op, _ := operations.Find("testing", name)
		p := url.Values{}
		if _, err := applyAppID(op, p, json.RawMessage("{}"), "target"); err != nil || p.Get("appId") != "target" {
			t.Fatalf("missing application header for %s", name)
		}
	}
}

func TestExistingReceiptPreventsRemoteMutation(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("oauth.json", []byte(`{"access_token":"test","expires_in":3600}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("receipt.json", []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("remote write attempted before checking receipt destination")
		return nil, nil
	})
	cmd := New()
	cmd.SetArgs([]string{"products", "activate", "--app-id", "a", "--oauth-client", "oauth.json", "--body", `{"requestId":"r","products":[]}`, "--out", "receipt.json"})
	if err := cmd.Execute(); !os.IsExist(err) {
		t.Fatalf("expected conflict, got %v", err)
	}
	raw, err := os.ReadFile("receipt.json")
	if err != nil || string(raw) != "existing" {
		t.Fatal("existing receipt changed")
	}
}

func TestVerifiedReleaseEntryPoints(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"test","client_secret":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	requests, writes := 0, 0
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		var reply string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			reply = `{"access_token":"mock"}`
		case strings.HasSuffix(r.URL.Path, "/app-info"):
			reply = `{"ret":{"code":0},"appInfo":{"versionId":"v"}}`
		case strings.HasSuffix(r.URL.Path, "/brief-info/list"):
			reply = `{"ret":{"code":0},"versionList":[{"versionId":"v","releaseType":1,"state":7,"packageList":[{"packageId":"p"}]}]}`
		case strings.HasSuffix(r.URL.Path, "/compile/status"):
			reply = `{"ret":{"code":0},"pkgStateList":[{"pkgId":"p","successStatus":0}]}`
		case strings.HasSuffix(r.URL.Path, "/app-submit"):
			writes++
			reply = `{"ret":{"code":0}}`
		default:
			t.Fatalf("unexpected endpoint %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	run := func(group, cmd string, args ...string) error {
		root := New()
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetArgs(append([]string{group, cmd, "--api-client", "api.json", "--app-id", "a"}, args...))
		return root.ExecuteContext(t.Context())
	}
	if err := run("app", "submit", "--body", "{}"); err == nil || requests != 0 {
		t.Fatal("unchecked submission was accepted")
	}
	for _, group := range []string{"app", "release"} {
		if err := run(group, "submit", "--version-id", "v", "--package-id", "other"); err == nil || writes != 0 {
			t.Fatalf("%s allowed unrelated package", group)
		}
	}
	if err := run("release", "check", "--version-id", "v", "--package-id", "p"); err != nil || writes != 0 {
		t.Fatalf("read-only readiness: %v, writes %d", err, writes)
	}
	for i, group := range []string{"app", "release"} {
		if err := run(group, "submit", "--version-id", "v", "--package-id", "p"); err != nil || writes != i+1 {
			t.Fatalf("%s submit: %v, writes %d", group, err, writes)
		}
	}
}
