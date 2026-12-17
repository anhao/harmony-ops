// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package connect

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHTTPDiagnostics(t *testing.T) {
	const private = "secret-value-DO-NOT-ECHO"
	for _, tt := range []struct {
		status     int
		body, want string
	}{
		{400, `{"message":"Parameter is not valid for operation [secret-value-DO-NOT-ECHO]. Parameter is [x-file-sha256]. Processor is [header]. Message is [Parameter is required.].","client_secret":"secret-value-DO-NOT-ECHO"}`, "missing required parameter x-file-sha256"},
		{403, `{"ret":{"code":40312,"msg":"client token authorization fail for secret-value-DO-NOT-ECHO"}}`, "Huawei code 40312, client token authorization fail"},
		{400, `{"ret":{"code":204144727,"msg":"file does not exist for secret-value-DO-NOT-ECHO"}}`, "Huawei code 204144727, file does not exist"},
		{400, `{"ret":{"code":204144647,"msg":"文件已过期 secret-value-DO-NOT-ECHO"}}`, "Huawei code 204144647, file expired"},
		{400, `{"code":20770003,"msg":"lang must be one of [zh,en,bo,ug]."}`, "Huawei code 20770003, lang must be one of [zh,en,bo,ug]"},
		{400, `{"rtnCode":50010034,"rtnDesc":"span too large secret-value-DO-NOT-ECHO"}`, "Huawei code 50010034, query time span exceeds 90-day limit"},
		{401, `{"error":"invalid_client","error_description":"Bearer secret-value-DO-NOT-ECHO"}`, "invalid_client"},
		{500, "<html>" + private + "</html>", ""},
		{403, "", ""},
		{400, strings.Repeat(private, 2000), ""},
	} {
		err := responseError(&http.Response{StatusCode: tt.status, Body: io.NopCloser(strings.NewReader(tt.body))}, "POST", "/api/test")
		var h *HTTPError
		if !errors.As(err, &h) || h.Detail != tt.want || h.Status != tt.status || strings.Contains(err.Error(), private) || !strings.Contains(err.Error(), "POST /api/test") {
			t.Fatalf("unexpected diagnostic: %v", err)
		}
	}
}
