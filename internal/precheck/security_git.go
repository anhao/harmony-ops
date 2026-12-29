// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func securityGit(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.fsmonitor=false"}, args...)...)
	// Avoid both index refreshes and on-demand network reads in partial clones.
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1")
	return cmd
}

type versionedCredentials struct {
	tracked    bool
	incomplete bool
	sources    []string
}

// Read the actual stage-0 and HEAD blobs independently. A cleaned or deleted
// working copy must not hide a credential in either snapshot, and a tracked
// path is not evidence that its current contents were staged.
func inspectVersionedCredentials(dir, target string) versionedCredentials {
	var result versionedCredentials
	if dir == "" {
		return result
	}
	index, err := securityGit(dir, "ls-files", "--stage", "-z", "--", target).Output()
	if err != nil {
		// A project outside a Git checkout is normal. If Git was unavailable
		// in a checkout, avoid claiming the snapshots were clean.
		if !hasGitMetadata(dir) {
			return result
		}
		result.incomplete = true
	}
	head, err := securityGit(dir, "ls-tree", "-r", "-z", "HEAD", "--", target).Output()
	if err != nil {
		// A newly initialized repository has an index but no HEAD commit.
		var exit *exec.ExitError
		err := securityGit(dir, "rev-parse", "--verify", "--quiet", "HEAD").Run()
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			result.incomplete = true
		}
	}

	inspected := map[string]credentialResult{}
	for _, snapshot := range []struct {
		name    string
		entries []byte
	}{{"index", index}, {"HEAD", head}} {
		for entry := range bytes.SplitSeq(snapshot.entries, []byte{0}) {
			if len(entry) == 0 {
				continue
			}
			header, rawPath, ok := bytes.Cut(entry, []byte{'\t'})
			fields := strings.Fields(string(header))
			if !ok || len(fields) != 3 {
				result.incomplete = true
				continue
			}
			path := string(rawPath)
			if path == ".harmony-ops/.gitignore" {
				continue
			}
			result.tracked = true
			// Do not treat symlink targets or unmerged stages as credentials.
			if !strings.HasPrefix(fields[0], "100") || (snapshot.name == "index" && fields[2] != "0") {
				result.incomplete = true
				continue
			}
			if !credentialFile(path) {
				continue
			}
			oid := fields[1]
			if snapshot.name == "HEAD" {
				oid = fields[2]
			}
			status, cached := inspected[oid]
			if !cached {
				data, err := securityGit(dir, "cat-file", "blob", oid).Output()
				if err != nil {
					result.incomplete = true
					continue
				}
				status = inspectCredentials(data, target == ".harmony-ops")
				inspected[oid] = status
			}
			if status == credentialFound {
				result.sources = append(result.sources, snapshot.name)
				break
			}
			if status == credentialUnknown {
				result.incomplete = true
			}
		}
	}
	return result
}

func hasGitMetadata(path string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(path, ".git")); !errors.Is(err, os.ErrNotExist) {
			return true
		}
		if filepath.Dir(path) == path {
			return false
		}
		path = filepath.Dir(path)
	}
}

func harmonyOpsIgnored(root string) bool {
	// Ask Git about both tracked and unignored files, including exceptions to
	// the wildcard written by config.Store.Init. The ignore file itself is safe.
	cmd := securityGit(root, "ls-files", "--cached", "--others", "--exclude-standard", "--", ".harmony-ops", ":(exclude).harmony-ops/.gitignore")
	if exposed, err := cmd.Output(); err == nil {
		if len(exposed) != 0 {
			return false
		}
		// An empty directory also needs an effective rule for new settings.
		check := securityGit(root, "check-ignore", "-q", "--", ".harmony-ops/project.json")
		return check.Run() == nil
	}

	// Projects may be configured before git init or on machines without Git.
	local, err := os.ReadFile(filepath.Join(root, ".harmony-ops", ".gitignore"))
	return (err == nil && strings.TrimSpace(string(local)) == "*") || gitignoreMentionsHarmonyOps(root)
}

func gitignoreMentionsHarmonyOps(root string) bool {
	data, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			continue
		}
		normalized := strings.Trim(trimmed, "/")
		if normalized == ".harmony-ops" || normalized == "**/.harmony-ops" {
			return true
		}
	}
	return false
}
