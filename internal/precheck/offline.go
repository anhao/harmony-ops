// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func networkPermissionCheck(root string) Check {
	var evidence []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == root {
			return nil
		}
		atRoot := filepath.Dir(path) == root
		if d.IsDir() {
			if (atRoot && d.Name() != "docs") || strings.HasPrefix(d.Name(), ".") || skipBuildOrDependencyDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !isOfflineDocument(d.Name(), atRoot) {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 1<<20))
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		var fence string
		for i, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if fence != "" {
				if strings.HasPrefix(line, fence) {
					fence = ""
				}
				continue
			}
			if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
				fence = line[:3]
				continue
			}
			if phrase := offlineClaim(line); phrase != "" {
				// Do not copy the surrounding text into a potentially shared report.
				evidence = append(evidence, fmt.Sprintf("%s:%d (%s)", filepath.ToSlash(rel), i+1, phrase))
				if len(evidence) == 8 {
					return filepath.SkipAll
				}
			}
		}
		return nil
	})
	if len(evidence) > 0 {
		return Check{
			ID:             "privacy.offline_claim_conflict",
			Category:       "privacy",
			Status:         StatusWarn,
			Title:          "Review an offline claim alongside the INTERNET permission",
			Detail:         "ohos.permission.INTERNET allows network use. The declaration alone cannot establish whether the app connects.",
			Recommendation: "Check the scope of the cited wording against actual app and SDK traffic, including optional online features.",
			Evidence:       evidence,
		}
	}
	return Check{
		ID:             "privacy.network_permission",
		Category:       "privacy",
		Status:         StatusInfo,
		Title:          "Network permission is declared",
		Recommendation: "Review actual network use and disclose relevant data handling by the app and its SDKs.",
	}
}

func isOfflineDocument(name string, atRoot bool) bool {
	lower := strings.ToLower(name)
	if atRoot && lower == "readme.md" {
		return true
	}
	switch filepath.Ext(lower) {
	case ".md", ".markdown", ".txt":
		return strings.Contains(lower, "privacy") || strings.Contains(lower, "policy") || strings.Contains(name, "隐私")
	}
	return false
}

var (
	inlineExample = regexp.MustCompile("`[^`]*`|<!--.*?-->")
	exampleLine   = regexp.MustCompile(`^(?:示例|例如|反例|examples?|e\.g\.)\s*[:：]`)
	// Group 1 explicitly denies requesting the permission. An optional online
	// feature can qualify a claim of offline use, but cannot explain that denial.
	offlinePhrase   = regexp.MustCompile(`(不会?申请(?:任何)?(?:网络|联网)权限|\bno (?:network|internet) permissions?\b)|零联网|完全离线|从不联网|\b(?:100% offline|fully offline|completely offline|offline-only|zero network)\b`)
	negatedClaim    = regexp.MustCompile(`(?:非|不是|不再是|不|无法保证|不代表|不意味着|不能保证|\bnot|\bnever|n['’]t)$`)
	limitedScope    = regexp.MustCompile(`(?:编辑器|编辑|模式|模块|功能|处理|支持|可|可以|能够|\beditor(?: is)?|\bmode(?: is)?|\bsupports?|\bcan (?:be|work|run))$`)
	wholeApp        = regexp.MustCompile(`(?:所有|全部|全|每个|所有的)(?:功能|模块|模式)$`)
	optionalNetwork = regexp.MustCompile(`(?:部分|可选|增值|云同步|云备份|登录)[^。，；不无]{0,20}(?:联网|需要网络|访问网络)|\b(?:optional|cloud sync|cloud backup|some features)\b[^.]{0,40}\b(?:network|online|internet)\b`)
)

func offlineClaim(line string) string {
	line = strings.ToLower(inlineExample.ReplaceAllString(line, " "))
	if exampleLine.MatchString(line) {
		return ""
	}
	for _, m := range offlinePhrase.FindAllStringSubmatchIndex(line, -1) {
		// Keep context local so that an unrelated disclaimer elsewhere in the
		// document cannot hide the claim. Only return a known, fixed phrase.
		before := strings.TrimRight(line[max(0, m[0]-96):m[0]], " \t“「‘\"'*_")
		if negatedClaim.MatchString(before) {
			continue
		}
		if m[2] < 0 && !wholeApp.MatchString(before) {
			const stops = "。；！？.;!?"
			before = before[max(0, strings.LastIndexAny(before, stops)):]
			after := line[m[1]:min(len(line), m[1]+160)]
			if i := strings.IndexAny(after, stops); i >= 0 {
				after = after[:i]
			}
			if limitedScope.MatchString(before) || optionalNetwork.MatchString(before) || optionalNetwork.MatchString(after) {
				continue
			}
		}
		return line[m[0]:m[1]]
	}
	return ""
}
