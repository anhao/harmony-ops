// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package apps lists applications visible to a Huawei team through Project Management API.
package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"harmony-ops/internal/operations"
)

const projectsPath = "/api/project-service/v1/projects"

var projects = operations.Operation{Method: "GET", Path: projectsPath, Query: []string{"fromPage", "pageSize"}, Result: "ret"}
var detail = operations.Operation{Method: "GET", Path: projectsPath + "/{projectId}", Query: []string{"queryFlag"}, Result: "ret"}

type App struct {
	ID            string `json:"appId"`
	Name          string `json:"appName"`
	Package       string `json:"packageName"`
	HasPermission *int   `json:"hasPermission,omitempty"`
}
type Project struct {
	ID   string `json:"projectId"`
	Name string `json:"name"`
	Apps []App  `json:"appList"`
}
type ListResult struct {
	ProjectCount int       `json:"projectCount"`
	AppCount     int       `json:"appCount"`
	Projects     []Project `json:"projects"`
}

func projectIDs(ctx context.Context, c operations.Caller) ([]string, error) {
	var ids []string
	seen := map[string]bool{}
	for page := 1; ; page++ {
		raw, err := projects.Call(ctx, c, url.Values{"fromPage": {strconv.Itoa(page)}, "pageSize": {"100"}}, nil)
		if err != nil {
			return nil, err
		}
		var response struct {
			TotalCount  *int
			ProjectList []struct{ ProjectID string }
		}
		if err = json.Unmarshal(raw, &response); err != nil {
			return nil, err
		}
		if response.TotalCount == nil || *response.TotalCount < 0 {
			return nil, errors.New("project list is missing a valid totalCount")
		}
		before := len(ids)
		for _, p := range response.ProjectList {
			if p.ProjectID == "" {
				return nil, errors.New("missing project ID in project list")
			}
			if !seen[p.ProjectID] {
				ids = append(ids, p.ProjectID)
				seen[p.ProjectID] = true
			}
		}
		if len(ids) >= *response.TotalCount {
			return ids, nil
		}
		if len(ids) == before {
			return nil, fmt.Errorf("project list ended early at page %d: received %d of %d projects", page, len(ids), *response.TotalCount)
		}
	}
}

func List(ctx context.Context, c operations.Caller, projectID string) (ListResult, error) {
	ids := []string{projectID}
	if projectID == "" {
		var err error
		ids, err = projectIDs(ctx, c)
		if err != nil {
			return ListResult{}, err
		}
	}
	result := ListResult{Projects: make([]Project, 0, len(ids))}
	unique := map[string]bool{}
	for _, id := range ids {
		raw, err := detail.Call(ctx, c, url.Values{"projectId": {id}, "queryFlag": {"1"}}, nil)
		if err != nil {
			return ListResult{}, fmt.Errorf("project %s: %w", id, err)
		}
		var response struct{ Project Project }
		if err = json.Unmarshal(raw, &response); err != nil {
			return ListResult{}, err
		}
		p := response.Project
		if p.ID != id {
			return ListResult{}, fmt.Errorf("project %s missing or mismatched in response", id)
		}
		if p.Apps == nil {
			p.Apps = []App{}
		}
		for _, app := range p.Apps {
			if app.ID == "" {
				return ListResult{}, fmt.Errorf("missing application ID in project %s", id)
			}
			unique[app.ID] = true
		}
		result.Projects = append(result.Projects, p)
	}
	result.ProjectCount = len(result.Projects)
	result.AppCount = len(unique)
	return result, nil
}
