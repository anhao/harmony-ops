// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package games

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Backend provides the game's actual player data and order payload. It must use
// requestId as the transactional order key, including after a timeout or crash.
type Backend func(context.Context, string, []byte, string) ([]byte, error)

type Callbacks struct {
	orderLocks [64]sync.Mutex
	App        string
	Public     *rsa.PublicKey
	Private    *rsa.PrivateKey
	Backend    Backend
	DB         *bolt.DB
	mu         sync.Mutex
	nonces     map[string]time.Time
	nextSweep  time.Time
}

var routes = map[string]bool{"players": true, "player-roles": true, "overview": true, "match-tags": true, "matches": true, "asset-summary": true, "asset-detail": true, "store-roles": true, "store-order": true}

func (c *Callbacks) fresh(ts string) bool {
	n, err := strconv.ParseInt(ts, 10, 64)
	limit := time.Now().UnixMilli()
	return err == nil && n >= limit-300000 && n <= limit+300000
}
func (c *Callbacks) claimNonce(nonce string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.nonces == nil {
		c.nonces = map[string]time.Time{}
	}
	if !now.Before(c.nextSweep) {
		for k, exp := range c.nonces {
			if !now.Before(exp) {
				delete(c.nonces, k)
			}
		}
		c.nextSweep = now.Add(time.Minute)
	}
	if _, ok := c.nonces[nonce]; ok {
		return false
	}
	c.nonces[nonce] = now.Add(10 * time.Minute)
	return true
}
func (c *Callbacks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	route := strings.TrimPrefix(r.URL.Path, "/")
	if !routes[route] || r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fail := func(code int) { _ = json.NewEncoder(w).Encode(map[string]int{"result": code}) }
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		fail(99)
		return
	}
	if !strings.HasPrefix(route, "store-") {
		id, ts, n := r.Header.Get("appId"), r.Header.Get("timestamp"), r.Header.Get("nonce")
		if id != c.App || len(n) == 0 || len(n) > 64 || !c.fresh(ts) || !verify(c.Public, id+ts+n, r.Header.Get("sign")) {
			fail(1)
			return
		}
		var subject struct{ AppID string }
		if json.Unmarshal(raw, &subject) != nil || subject.AppID != id {
			fail(98)
			return
		}
		if !c.claimNonce(n) {
			fail(1)
			return
		}
		data, err := c.Backend(r.Context(), route, raw, "application/json")
		if err != nil || !validReply(data) {
			fail(99)
			return
		}
		_, _ = w.Write(data)
		return
	}
	form, err := url.ParseQuery(string(raw))
	if err != nil {
		fail(1)
		return
	}
	message, err := canonical(form)
	if err != nil || len(form["sign"]) != 1 || !c.fresh(form.Get("ts")) || !verify(c.Public, message, form.Get("sign")) {
		fail(1)
		return
	}
	form.Del("sign")
	if form.Get("userId") == "" || form.Get("userIdType") == "" {
		fail(2)
		return
	}
	var data []byte
	if route == "store-order" {
		data, err = c.order(r.Context(), form)
	} else {
		data, err = c.store(r.Context(), route, form)
	}
	if err != nil {
		fail(99)
		return
	}
	_, _ = w.Write(data)
}
func validReply(raw []byte) bool {
	var v struct{ Result *int }
	return json.Unmarshal(raw, &v) == nil && v.Result != nil
}
func (c *Callbacks) store(ctx context.Context, route string, form url.Values) ([]byte, error) {
	raw, err := c.Backend(ctx, route, []byte(form.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return nil, err
	}
	var reply struct {
		Result   *int
		Payload  *string
		RoleList *[]map[string]string
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Result == nil {
		return nil, errors.New("invalid game backend receipt")
	}
	if *reply.Result != 0 {
		return json.Marshal(map[string]int{"result": *reply.Result})
	}
	if route == "store-order" {
		if reply.Payload == nil || *reply.Payload == "" {
			return nil, errors.New("missing order payload")
		}
		msg, _ := canonical(url.Values{"payload": {*reply.Payload}})
		sig, err := sign(c.Private, msg)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"result": 0, "payload": *reply.Payload, "sign": sig})
	}
	if reply.RoleList == nil {
		return nil, errors.New("missing role list")
	}
	for _, role := range *reply.RoleList {
		params := url.Values{}
		for _, k := range []string{"zoneId", "zoneName", "roleId", "roleName"} {
			if role[k] == "" {
				return nil, errors.New("incomplete role")
			}
			params.Set(k, role[k])
		}
		msg, _ := canonical(params)
		role["sign"], err = sign(c.Private, msg)
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(map[string]any{"result": 0, "roleList": reply.RoleList})
}
func (c *Callbacks) order(ctx context.Context, form url.Values) ([]byte, error) {
	id := form.Get("requestId")
	if id == "" || len(id) > 64 {
		return nil, errors.New("invalid order requestId")
	}
	for _, k := range []string{"zoneId", "roleId", "productId", "currency"} {
		if form.Get(k) == "" {
			return nil, errors.New("missing order fields")
		}
	}
	for _, k := range []string{"price", "quantity"} {
		n, err := strconv.ParseInt(form.Get(k), 10, 64)
		if err != nil || n < 0 || (k == "quantity" && n == 0) {
			return nil, errors.New("invalid order amount")
		}
	}
	slot := sha256.Sum256([]byte(id))
	lock := &c.orderLocks[int(slot[0])%len(c.orderLocks)]
	lock.Lock()
	defer lock.Unlock()
	business := url.Values{}
	for k, v := range form {
		if k != "ts" {
			business[k] = v
		}
	}
	msg, err := canonical(business)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(msg))
	digest := hex.EncodeToString(hash[:])
	var cached []byte
	var prior struct {
		Digest string
		Reply  json.RawMessage
	}
	bucket := []byte("orders/" + c.App)
	// Persist the intent before asking the backend. Retries must use the same
	// business fields; the backend's unique requestId handles ambiguous outcomes.
	err = c.DB.Update(func(tx *bolt.Tx) error {
		b, e := tx.CreateBucketIfNotExists(bucket)
		if e != nil {
			return e
		}
		if stored := b.Get([]byte(id)); stored != nil {
			if json.Unmarshal(stored, &prior) != nil || prior.Digest != digest {
				return errors.New("order ID conflict")
			}
			cached = bytes.Clone(prior.Reply)
			return nil
		}
		prior.Digest = digest
		data, e := json.Marshal(prior)
		if e != nil {
			return e
		}
		return b.Put([]byte(id), data)
	})
	if err != nil || len(cached) > 0 && string(cached) != "null" {
		return cached, err
	}
	raw, err := c.store(ctx, "store-order", form)
	if err != nil {
		return nil, err
	}
	var code struct{ Result int }
	if json.Unmarshal(raw, &code) != nil {
		return nil, errors.New("invalid backend order result")
	}
	if code.Result != 0 {
		return raw, nil
	}
	err = c.DB.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucket)
		var stored struct {
			Digest string
			Reply  json.RawMessage
		}
		if json.Unmarshal(b.Get([]byte(id)), &stored) != nil || stored.Digest != digest {
			return errors.New("order receipt changed")
		}
		if len(stored.Reply) > 0 && string(stored.Reply) != "null" {
			raw = bytes.Clone(stored.Reply)
			return nil
		}
		stored.Reply = raw
		encoded, e := json.Marshal(stored)
		if e != nil {
			return e
		}
		return b.Put([]byte(id), encoded)
	})
	return raw, err
}
