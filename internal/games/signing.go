// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package games implements Huawei game protocols using dedicated game keys.
package games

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
	"sort"
	"strconv"
	"strings"
	"time"
)

func readKey(file string) ([]byte, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if block, _ := pem.Decode(data); block != nil {
		return block.Bytes, nil
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
}
func ReadPrivate(file string) (*rsa.PrivateKey, error) {
	data, err := readKey(file)
	if err != nil {
		return nil, err
	}
	if k, err := x509.ParsePKCS8PrivateKey(data); err == nil {
		if rsaKey, ok := k.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
	}
	return x509.ParsePKCS1PrivateKey(data)
}
func ReadPublic(file string) (*rsa.PublicKey, error) {
	data, err := readKey(file)
	if err != nil {
		return nil, err
	}
	if k, err := x509.ParsePKIXPublicKey(data); err == nil {
		if rsaKey, ok := k.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
	}
	return x509.ParsePKCS1PublicKey(data)
}
func canonical(v url.Values) (string, error) {
	keys := make([]string, 0, len(v))
	for k := range v {
		if k != "sign" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		if len(v[k]) != 1 {
			return "", errors.New("repeated signed parameter")
		}
		escaped := strings.NewReplacer("~", "%7E", "%2A", "*").Replace(url.QueryEscape(v.Get(k)))
		out = append(out, k+"="+escaped)
	}
	return strings.Join(out, "&"), nil
}
func sign(key *rsa.PrivateKey, message string) (string, error) {
	sum := sha256.Sum256([]byte(message))
	raw, err := rsa.SignPSS(rand.Reader, key, crypto.SHA256, sum[:], &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	return base64.StdEncoding.EncodeToString(raw), err
}
func verify(key *rsa.PublicKey, message, signature string) bool {
	sum := sha256.Sum256([]byte(message))
	raw, err := base64.StdEncoding.DecodeString(signature)
	return err == nil && rsa.VerifyPSS(key, crypto.SHA256, sum[:], raw, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}) == nil
}
func Sync(ctx context.Context, app string, key *rsa.PrivateKey, data []byte) (int, error) {
	var entries []struct {
		Index, Name string
		Type        int
		URL         string
		OperType    *int
	}
	if len(data) > 300000 || json.Unmarshal(data, &entries) != nil || len(entries) == 0 || len(entries) > 50 {
		return 0, errors.New("provide 1 to 50 game resources as a JSON array")
	}
	for _, e := range entries {
		if e.Index == "" || e.Name == "" || (e.Type != 1 && e.Type != 2) || e.OperType == nil || (*e.OperType != 0 && *e.OperType != 1) || (*e.OperType == 0 && e.URL == "") {
			return 0, errors.New("invalid resource index, name, type, operation or URL")
		}
	}
	params := url.Values{"method": {"external.hms.gs.syncGameResources"}, "appId": {app}, "ts": {strconv.FormatInt(time.Now().UnixMilli(), 10)}}
	message, err := canonical(params)
	if err != nil {
		return 0, err
	}
	sig, err := sign(key, message)
	if err != nil {
		return 0, err
	}
	params.Set("resources", string(bytes.TrimSpace(data)))
	params.Set("sign", sig)
	req, err := http.NewRequestWithContext(ctx, "POST", "https://jos-open-api.cloud.huawei.com/gameservice/api/gbClientApi", strings.NewReader(params.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return 0, fmt.Errorf("game service HTTP %d", res.StatusCode)
	}
	var r struct {
		Code json.RawMessage `json:"rtnCode"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&r) != nil || strings.Trim(string(r.Code), "\"") != "0" {
		return 0, errors.New("game service did not accept the resource operation")
	}
	return len(entries), nil
}
