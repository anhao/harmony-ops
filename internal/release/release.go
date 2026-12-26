// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package release separates a version's review state from the currently listed version.
package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"harmony-ops/internal/operations"
)

type Package struct {
	ID    string `json:"packageId"`
	Name  string `json:"versionName"`
	Code  int64  `json:"versionCode"`
	Build string `json:"buildVersion"`
}
type Version struct {
	ID       string    `json:"versionId"`
	State    *int      `json:"state"`
	Type     int       `json:"releaseType"`
	Phase    int       `json:"releasePhase"`
	Label    string    `json:"stateLabel"`
	Packages []Package `json:"packageList"`
}
type Status struct {
	AppID      string    `json:"appId"`
	OnlineID   string    `json:"onlineVersionId,omitempty"`
	OnlineName string    `json:"onlineVersionName,omitempty"`
	CurrentID  string    `json:"currentVersionId"`
	Versions   []Version `json:"versions"`
}

var commercial = map[int]string{0: "已上架", 1: "上架审核不通过", 2: "已下架", 3: "待上架或预约上架", 4: "审核中", 5: "升级审核中", 6: "申请下架", 7: "草稿", 8: "升级审核不通过", 9: "下架审核不通过", 10: "开发者下架", 11: "撤销上架", 12: "预审中", 13: "预审不通过"}
var testStates = map[int]string{0: "正在测试", 1: "审核不通过", 2: "运营停止测试", 3: "待生效", 4: "正在审核", 7: "准备提交", 10: "开发者停止测试", 11: "撤销审核", 12: "预审中", 13: "预审不通过"}

func Read(ctx context.Context, c operations.Caller, id string) (Status, error) {
	s := Status{AppID: id}
	q := url.Values{"appId": {id}}
	info, _ := operations.Find("app", "show")
	data, err := info.Call(ctx, c, q, nil)
	if err != nil {
		return s, err
	}
	var detail struct {
		AppInfo *struct{ OnShelfVersionID, OnShelfVersionNumber, VersionID string }
	}
	if err = json.Unmarshal(data, &detail); err != nil || detail.AppInfo == nil {
		return s, errors.New("missing appInfo")
	}
	s.OnlineID, s.OnlineName, s.CurrentID = detail.AppInfo.OnShelfVersionID, detail.AppInfo.OnShelfVersionNumber, detail.AppInfo.VersionID
	versions, _ := operations.Find("app", "versions")
	data, err = versions.Call(ctx, c, q, json.RawMessage("{}"))
	if err != nil {
		return s, err
	}
	var reply struct{ VersionList []Version }
	if json.Unmarshal(data, &reply) != nil || reply.VersionList == nil {
		return s, errors.New("missing version list")
	}
	for i, v := range reply.VersionList {
		label := "未知"
		if v.State != nil {
			var states map[int]string
			if v.Type == 1 || v.Type == 7 {
				states = commercial
			}
			if v.Type == 6 {
				states = testStates
			}
			if text, ok := states[*v.State]; ok {
				label = text
			}
		}
		reply.VersionList[i].Label = label
	}
	s.Versions = reply.VersionList
	return s, nil
}

type Submission struct {
	VersionID, PackageID, ReleaseTime, Remark, PhasedDescription string
	Type, Phase                                                  int
	UploadedAt                                                   time.Time
}

// StateAllowsSubmission checks only the commercial release state. Check also
// verifies the target version, package association and compilation status.
func (v Version) StateAllowsSubmission() bool {
	if v.State == nil || (v.Type != 1 && v.Type != 7) {
		return false
	}
	switch *v.State {
	case 1, 7, 8, 11, 13:
		return true
	default:
		return false
	}
}

func Check(ctx context.Context, c operations.Caller, id string, o Submission) error {
	if o.VersionID == "" || o.PackageID == "" {
		return errors.New("provide target version and package IDs")
	}
	if (o.Type != 1 && o.Type != 7) || (o.Phase != 0 && o.Phase != 3) || (o.Phase == 3 && o.PhasedDescription == "") {
		return errors.New("invalid release type, phase or phased description")
	}
	if o.ReleaseTime != "" {
		if _, err := time.Parse("2006-01-02T15:04:05-0700", o.ReleaseTime); err != nil {
			return errors.New("invalid release time; use YYYY-MM-DDTHH:MM:SS+0800")
		}
	}
	if !o.UploadedAt.IsZero() {
		if o.UploadedAt.After(time.Now()) {
			return errors.New("upload time is in the future")
		}
		if delay := time.Until(o.UploadedAt.Add(2 * time.Minute)); delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
	}
	before, err := Read(ctx, c, id)
	if err != nil {
		return err
	}
	if before.CurrentID != o.VersionID {
		return errors.New("target version differs from the current editable version")
	}
	var target *Version
	for i := range before.Versions {
		v := &before.Versions[i]
		if v.ID == o.VersionID && v.Type == o.Type {
			target = v
			break
		}
	}
	if target == nil || target.State == nil {
		return errors.New("target version or state missing")
	}
	if !target.StateAllowsSubmission() {
		return fmt.Errorf("target %s already has state %s; no submission made", o.VersionID, target.Label)
	}
	found := false
	for _, p := range target.Packages {
		if p.ID == o.PackageID {
			found = true
		}
	}
	if !found {
		return errors.New("requested package is not associated with target version")
	}
	probe, _ := operations.Find("app", "compile-status")
	data, err := probe.Call(ctx, c, url.Values{"appId": {id}, "pkgIds": {o.PackageID}}, nil)
	if err != nil {
		return err
	}
	var compiled struct {
		PkgStateList []struct {
			PkgID         string
			SuccessStatus *int
		}
	}
	if json.Unmarshal(data, &compiled) != nil {
		return errors.New("invalid compilation response")
	}
	ready := false
	for _, p := range compiled.PkgStateList {
		if p.PkgID == o.PackageID && p.SuccessStatus != nil && *p.SuccessStatus == 0 {
			ready = true
		}
	}
	if !ready {
		return errors.New("package compilation is not ready")
	}
	return nil
}

func Submit(ctx context.Context, c operations.Caller, id string, o Submission) (map[string]any, error) {
	if err := Check(ctx, c, id, o); err != nil {
		return nil, err
	}
	body := map[string]any{"releaseType": o.Type, "releasePhase": o.Phase}
	if o.ReleaseTime != "" {
		body["releaseTime"] = o.ReleaseTime
	}
	if o.Remark != "" {
		body["remark"] = o.Remark
	}
	if o.Phase == 3 {
		body["phasedReleaseDescription"] = o.PhasedDescription
	}
	payload, _ := json.Marshal(body)
	submit, _ := operations.Find("app", "submit")
	_, submitErr := submit.Call(ctx, c, url.Values{"appId": {id}}, payload)
	after, readErr := Read(ctx, c, id)
	if submitErr != nil {
		if readErr == nil {
			for _, v := range after.Versions {
				if v.ID == o.VersionID && v.Type == o.Type && v.State != nil {
					switch *v.State {
					case 0, 3, 4, 5, 12:
						return map[string]any{"receipt": "observed-after-error", "status": after}, nil
					}
				}
			}
		}
		return nil, fmt.Errorf("submission outcome unresolved for %s; check release status before retrying: %w", o.VersionID, submitErr)
	}
	receipt := map[string]any{"receipt": "accepted", "appId": id, "versionId": o.VersionID}
	if readErr != nil {
		receipt["statusError"] = readErr.Error()
	} else {
		receipt["status"] = after
	}
	return receipt, nil
}
