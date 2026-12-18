// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"harmony-ops/internal/channels/hmapp"
	"net/url"
	"strings"
)

// stdout is consumed by an AI. Keep passwords and temporary storage credentials
// out of its context. The complete upstream response can be saved with --out.
func publicJSON(raw []byte) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(scrub(v))
}
func scrub(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			key := strings.ToLower(k)
			if strings.Contains(key, "password") || strings.Contains(key, "secret") || key == "authorization" || key == "private_key" || key == "oauth2token" || key == "access_token" {
				x[k] = "[redacted]"
				continue
			}
			x[k] = scrub(val)
		}
	case []any:
		for i := range x {
			x[i] = scrub(x[i])
		}
	case string:
		redacted := hmapp.RedactSecrets(x)
		if redacted != x {
			return redacted
		}
		if u, err := url.Parse(x); err == nil && u.Host != "" && u.RawQuery != "" {
			for k := range u.Query() {
				lower := strings.ToLower(k)
				if strings.Contains(lower, "signature") || lower == "token" || lower == "x-amz-credential" || lower == "hw-cc-sign" {
					u.RawQuery = ""
					u.Fragment = ""
					return u.String() + "?[redacted]"
				}
			}
		}
	}
	return v
}
