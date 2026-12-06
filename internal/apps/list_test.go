// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

type fixture func(path string, query url.Values) string

func (f fixture) Request(_ context.Context, _ string, path string, q url.Values, _ http.Header, _ io.Reader, _ string) ([]byte, error) {
	return []byte(f(path, q)), nil
}

func TestListTraversesPagesAndRequestsApplications(t *testing.T) {
	calls := 0
	f := fixture(func(path string, q url.Values) string {
		calls++
		switch path {
		case projectsPath:
			switch q.Get("fromPage") {
			case "1":
				return `{"ret":{"code":0},"totalCount":2,"projectList":[{"projectId":"a"}]}`
			case "2":
				return `{"ret":{"code":0},"totalCount":2,"projectList":[{"projectId":"b"}]}`
			}
		case projectsPath + "/a", projectsPath + "/b":
			if q.Get("queryFlag") == "1" {
				if path == projectsPath+"/a" {
					return `{"ret":{"code":0},"project":{"projectId":"a","appList":[{"appId":"9999999999999999999","packageName":"com.example.app"}]}}`
				}
				return `{"ret":{"code":0},"project":{"projectId":"b"}}`
			}
		}
		t.Fatalf("unexpected request %s %v", path, q)
		return ""
	})
	r, err := List(t.Context(), f, "")
	if err != nil || r.ProjectCount != 2 || r.AppCount != 1 || r.Projects[0].Apps[0].ID != "9999999999999999999" || r.Projects[1].Apps == nil || calls != 4 {
		t.Fatalf("list: %+v %v", r, err)
	}
	calls = 0
	r, err = List(t.Context(), f, "b")
	if err != nil || r.ProjectCount != 1 || r.AppCount != 0 || calls != 1 {
		t.Fatalf("project filter: %+v %v", r, err)
	}
}

func TestListFailsOnRepeatedPageOrRejectedDetail(t *testing.T) {
	f := fixture(func(_ string, _ url.Values) string {
		return `{"ret":{"code":0},"totalCount":2,"projectList":[{"projectId":"a"}]}`
	})
	if _, err := List(t.Context(), f, ""); err == nil {
		t.Fatal("accepted a repeated page as a complete list")
	}
	f = fixture(func(_ string, _ url.Values) string { return `{"ret":{"code":123}}` })
	if _, err := List(t.Context(), f, "a"); err == nil {
		t.Fatal("accepted a failed detail query")
	}
}
