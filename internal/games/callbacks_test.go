// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package games

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSignedGameCallbacks(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	db, err := bolt.Open(filepath.Join(t.TempDir(), "orders.db"), 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var orders atomic.Int32
	c := Callbacks{Public: &priv.PublicKey, Private: priv, App: "test", DB: db, Backend: func(_ context.Context, route string, _ []byte, _ string) ([]byte, error) {
		switch route {
		case "store-roles":
			return []byte(`{"result":0,"roleList":[{"roleId":"r","roleName":"中文字 *","zoneId":"z","zoneName":"~"}]}`), nil
		case "store-order":
			orders.Add(1)
			return []byte(`{"result":0,"payload":"game data"}`), nil
		}
		return []byte(`{"result":0}`), nil
	}}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	for _, route := range []string{"players", "player-roles", "overview", "match-tags", "matches", "asset-summary", "asset-detail"} {
		sig, _ := sign(priv, "test"+ts+route)
		for i := 0; i < 2; i++ {
			r := httptest.NewRequest("POST", "/"+route, bytes.NewBufferString(`{"appId":"test"}`))
			r.Header.Set("appId", "test")
			r.Header.Set("timestamp", ts)
			r.Header.Set("nonce", route)
			r.Header.Set("sign", sig)
			w := httptest.NewRecorder()
			c.ServeHTTP(w, r)
			var reply struct{ Result int }
			if json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Result != i {
				t.Fatalf("nonce %s %d: %s", route, i, w.Body.Bytes())
			}
		}
	}
	send := func(route, encoded string) []byte {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/"+route, bytes.NewBufferString(encoded))
		c.ServeHTTP(w, r)
		return w.Body.Bytes()
	}
	encoded := func(p url.Values) string {
		msg, _ := canonical(p)
		sig, _ := sign(priv, msg)
		p.Set("sign", sig)
		return p.Encode()
	}
	form := url.Values{"ts": {ts}, "userId": {"u"}, "userIdType": {"1"}}
	var roles struct{ RoleList []map[string]string }
	data := send("store-roles", encoded(form))
	if json.Unmarshal(data, &roles) != nil || len(roles.RoleList) != 1 || !verify(&priv.PublicKey, "roleId=r&roleName=%E4%B8%AD%E6%96%87%E5%AD%97+*&zoneId=z&zoneName=%7E", roles.RoleList[0]["sign"]) {
		t.Fatalf("invalid role signature")
	}
	form.Set("requestId", "order")
	for k, v := range map[string]string{"price": "100", "quantity": "1", "zoneId": "z", "roleId": "r", "productId": "p", "currency": "CNY"} {
		form.Set(k, v)
	}
	signed := encoded(form)
	var wg sync.WaitGroup
	out := make(chan string, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); out <- string(send("store-order", signed)) }()
	}
	wg.Wait()
	close(out)
	first := ""
	for v := range out {
		if first == "" {
			first = v
		}
		if first != v {
			t.Fatal("conflicting order receipts")
		}
	}
	var order struct {
		Result        int
		Payload, Sign string
	}
	if json.Unmarshal([]byte(first), &order) != nil || orders.Load() != 1 || order.Result != 0 || !verify(&priv.PublicKey, "payload=game+data", order.Sign) {
		t.Fatalf("invalid order, calls=%d", orders.Load())
	}
	form.Set("price", "200")
	var e struct{ Result int }
	json.Unmarshal(send("store-order", encoded(form)), &e)
	if e.Result == 0 || orders.Load() != 1 {
		t.Fatal("duplicate order changed")
	}
	form.Set("ts", "0")
	json.Unmarshal(send("store-roles", encoded(form)), &e)
	if e.Result != 1 {
		t.Fatal("stale signature accepted")
	}
}

type gameTransport func(*http.Request) (*http.Response, error)

func (f gameTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSyncSignedResources(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = gameTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "jos-open-api.cloud.huawei.com" || r.Method != "POST" {
			t.Fatal("wrong game route")
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.PostForm.Get("resources"), "resource1") {
			t.Fatal("missing resources")
		}
		form := r.PostForm
		sig := form.Get("sign")
		form.Del("resources")
		msg, err := canonical(form)
		if err != nil || !verify(&priv.PublicKey, msg, sig) {
			t.Fatal("wrong game resource signature")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"rtnCode":"0"}`)), Request: r}, nil
	})
	n, err := Sync(t.Context(), "app", priv, []byte(`[{"index":"resource1","name":"item","type":1,"operType":0,"url":"https://example.org/item.png","updateTime":100}]`))
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
