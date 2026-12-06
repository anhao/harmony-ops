// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

type aclFixture string

func (f aclFixture) Request(_ context.Context, _ string, _ string, _ url.Values, h http.Header, _ io.Reader, _ string) ([]byte, error) {
	if h.Get("appId") != "a" {
		panic("unexpected app")
	}
	return []byte(f), nil
}
func TestProfileRequiresApprovedACL(t *testing.T) {
	body := []byte(`{"appId":"a","certId":"c","provisionName":"release","provisionType":2,"aclPermissionList":["permission"]}`)
	for _, c := range []struct {
		response string
		success  bool
	}{{`{"aclPermissionList":[{"name":"permission","status":1}]}`, true}, {`{"aclPermissionList":[{"name":"permission","status":0}]}`, false}, {`{"aclPermissionList":[]}`, false}, {`{"ret":{"code":10}}`, false}} {
		err := CheckProfileRequest(t.Context(), aclFixture(c.response), body)
		if (err == nil) != c.success {
			t.Fatal(c, err)
		}
	}
}
