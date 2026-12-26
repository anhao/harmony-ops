// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type scenario struct {
	state, after, writes int
	fail                 bool
}

func (s *scenario) Request(_ context.Context, _ string, path string, _ url.Values, _ http.Header, _ io.Reader, _ string) ([]byte, error) {
	var r string
	switch {
	case strings.HasSuffix(path, "app-info"):
		r = `{"ret":{"code":0},"appInfo":{"versionId":"v","onShelfVersionId":"old","onShelfVersionNumber":"1.0"}}`
	case strings.HasSuffix(path, "brief-info/list"):
		r = fmt.Sprintf(`{"ret":{"code":0},"versionList":[{"versionId":"v","state":%d,"releaseType":1,"packageList":[{"packageId":"p"}]}]}`, s.state)
	case strings.HasSuffix(path, "compile/status"):
		r = `{"ret":{"code":0},"pkgStateList":[{"pkgId":"p","successStatus":0}]}`
	case strings.HasSuffix(path, "app-submit"):
		s.writes++
		s.state = s.after
		if s.fail {
			return nil, errors.New("connection closed")
		}
		r = `{"ret":{"code":0}}`
	default:
		return nil, fmt.Errorf("unexpected route %s", path)
	}
	return []byte(r), nil
}

func TestCheckCommercialStates(t *testing.T) {
	for _, state := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 99} {
		s := scenario{state: state}
		err := Check(t.Context(), &s, "app", Submission{VersionID: "v", PackageID: "p", Type: 1})
		allowed := state == 1 || state == 7 || state == 8 || state == 11 || state == 13
		if (err == nil) != allowed || s.writes != 0 {
			t.Errorf("state %d: expected allowed=%t, got err=%v, writes=%d", state, allowed, err, s.writes)
		}
	}
}

func TestSubmissionReadback(t *testing.T) {
	for _, row := range []struct {
		before, after int
		pkg           string
		fail          bool
		receipt       string
		writes        int
	}{
		{7, 4, "p", false, "accepted", 1}, {7, 4, "p", true, "observed-after-error", 1}, {7, 7, "p", true, "", 1}, {0, 0, "p", false, "", 0}, {7, 4, "other", false, "", 0},
	} {
		s := scenario{state: row.before, after: row.after, fail: row.fail}
		r, err := Submit(t.Context(), &s, "app", Submission{VersionID: "v", PackageID: row.pkg, Type: 1})
		if s.writes != row.writes || (err == nil) != (row.receipt != "") || err == nil && r["receipt"] != row.receipt {
			t.Fatalf("case %+v: receipt %v, writes %d, error %v", row, r, s.writes, err)
		}
	}
}
