// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package upgrade checks for and installs stable harmony-ops CLI releases
// and synchronizes any registered Skill directories after upgrading.
package upgrade

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"harmony-ops/internal/distribution"
	"harmony-ops/internal/fsutil"
	"harmony-ops/internal/skill"
)

const maxArchive = 64 << 20

type Release struct {
	Tag        string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func endpoint(source string) (string, error) {
	switch source {
	case "github":
		return "https://api.github.com/repos/anhao/harmony-ops/releases/latest", nil
	case "atomgit":
		return "https://api.atomgit.com/api/v5/repos/qq_15502821/harmony-ops/releases/latest?type=latest", nil
	default:
		return "", fmt.Errorf("unknown release source %q (use auto, atomgit or github)", source)
	}
}

func sourcesFor(source string) ([]string, error) {
	switch source {
	case "", "auto":
		return []string{"atomgit", "github"}, nil
	case "atomgit", "github":
		return []string{source}, nil
	default:
		return nil, fmt.Errorf("unknown release source %q (use auto, atomgit or github)", source)
	}
}

var (
	metadataTimeout = 10 * time.Second
	client          = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return errors.New("invalid release download redirect")
		}
		return nil
	}}
	syncSkillsFunc = runSkillSync
)

func readLimit(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("release file exceeds size limit")
	}
	return data, err
}

func fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("invalid HTTPS release URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "harmony-ops/"+distribution.Version)
	if u.Hostname() == "api.github.com" {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release server %s: HTTP %d", u.Hostname(), resp.StatusCode)
	}
	return readLimit(resp.Body, limit)
}

func (r Release) asset(name string) (string, error) {
	var result string
	for _, asset := range r.Assets {
		if asset.Name == name {
			if result != "" {
				return "", fmt.Errorf("duplicate asset %s", name)
			}
			result = asset.URL
		}
	}
	if result == "" {
		return "", fmt.Errorf("release asset missing: %s", name)
	}
	return result, nil
}

var currentOS = distribution.OS

func filename(tag string) string {
	return distribution.ArchiveName(tag, currentOS(), runtime.GOARCH)
}

// The components are canonical decimal integers. Comparing lengths first avoids overflow.
func newer(a, b string) bool {
	x, y := strings.Split(a[1:], "."), strings.Split(b[1:], ".")
	for i, v := range x {
		if len(v) != len(y[i]) {
			return len(v) > len(y[i])
		}
		if v != y[i] {
			return v > y[i]
		}
	}
	return false
}

type Result struct {
	Source         string               `json:"source"`
	Current        string               `json:"current"`
	Latest         string               `json:"latest"`
	Status         string               `json:"status"`
	Skills         []skill.TargetResult `json:"skills,omitempty"`
	SkillSyncError string               `json:"skill_sync_error,omitempty"`
}

func Run(ctx context.Context, source string, check bool, archive string) (Result, error) {
	exe, err := os.Executable()
	if err != nil {
		return Result{}, err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return Result{}, err
	}
	lockPath := filepath.Join(os.TempDir(), "harmony-ops-upgrade.lock")
	if home, herr := os.UserHomeDir(); herr == nil {
		stateDir := filepath.Join(home, ".harmony-ops")
		if os.MkdirAll(stateDir, 0700) == nil {
			lockPath = filepath.Join(stateDir, ".upgrade.lock")
		}
	}
	return runFor(ctx, exe, distribution.Version, lockPath, source, check, archive)
}

type resolvedRelease struct {
	source  string
	tag     string
	name    string
	zipURL  string
	sumsURL string
}

func resolveOnline(ctx context.Context, source string) (resolvedRelease, error) {
	address, err := endpoint(source)
	if err != nil {
		return resolvedRelease{}, err
	}
	metaCtx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	data, err := fetch(metaCtx, address, 1<<20)
	if err != nil {
		return resolvedRelease{}, err
	}
	var release Release
	if err = json.Unmarshal(data, &release); err != nil {
		return resolvedRelease{}, err
	}
	if release.Prerelease || release.Draft || !distribution.ValidVersion(release.Tag) {
		return resolvedRelease{}, errors.New("expected a stable release tag")
	}
	name := filename(release.Tag)
	archiveURL, err := release.asset(name)
	if err != nil {
		return resolvedRelease{}, err
	}
	sumsURL, err := release.asset("SHA256SUMS")
	if err != nil {
		return resolvedRelease{}, err
	}
	return resolvedRelease{
		source:  source,
		tag:     release.Tag,
		name:    name,
		zipURL:  archiveURL,
		sumsURL: sumsURL,
	}, nil
}

func runFor(ctx context.Context, exe, current, lockPath, source string, check bool, archive string) (Result, error) {
	result := Result{Current: current}

	if !check {
		if distribution.IsHomebrewPath(exe) {
			return result, errors.New("this harmony-ops binary is managed by Homebrew; run 'brew upgrade harmony-ops && harmony-ops skill sync'")
		}
		if !distribution.ValidVersion(current) && archive == "" {
			return result, errors.New("development build cannot be upgraded automatically; install a release binary or pass --file")
		}
	}

	if archive != "" {
		return runLocal(ctx, exe, current, lockPath, check, archive)
	}

	candidates, err := sourcesFor(source)
	if err != nil {
		return result, err
	}

	var errs []string
	for _, src := range candidates {
		rel, err := resolveOnline(ctx, src)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", src, err))
			continue
		}
		result.Source = rel.source
		result.Latest = rel.tag
		if distribution.ValidVersion(current) && !newer(rel.tag, current) {
			result.Status = "up_to_date"
			return result, nil
		}
		if check {
			result.Status = "available"
			return result, nil
		}
		sums, err := fetch(ctx, rel.sumsURL, 1<<20)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", src, err))
			continue
		}
		data, err := fetch(ctx, rel.zipURL, maxArchive)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", src, err))
			continue
		}
		return applyArchive(ctx, exe, lockPath, result, rel.name, data, sums)
	}
	return result, fmt.Errorf("failed to fetch release (%s)", strings.Join(errs, "; "))
}

func runLocal(ctx context.Context, exe, current, lockPath string, check bool, archive string) (Result, error) {
	result := Result{Source: "local", Current: current}
	name := filepath.Base(archive)
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	suffix := "-" + currentOS() + "-" + runtime.GOARCH + ext
	tag := strings.TrimSuffix(strings.TrimPrefix(name, "harmony-ops-"), suffix)
	if !distribution.ValidVersion(tag) || filename(tag) != name {
		return result, fmt.Errorf("expected release archive %s for this OS and architecture", filename("vX.Y.Z"))
	}
	result.Latest = tag
	if distribution.ValidVersion(current) && !newer(tag, current) {
		result.Status = "up_to_date"
		return result, nil
	}
	if check {
		result.Status = "available"
		return result, nil
	}
	sums, err := readFile(filepath.Join(filepath.Dir(archive), "SHA256SUMS"), 1<<20)
	if err != nil {
		return result, err
	}
	data, err := readFile(archive, maxArchive)
	if err != nil {
		return result, err
	}
	return applyArchive(ctx, exe, lockPath, result, name, data, sums)
}

func applyArchive(ctx context.Context, exe, lockPath string, result Result, name string, data, sums []byte) (Result, error) {
	if err := verify(data, sums, name); err != nil {
		return result, err
	}
	binData, err := extractBinary(name, data)
	if err != nil {
		return result, err
	}
	if currentOS() == "ohos" && !distribution.HasCodeSignature(binData) {
		if current, readErr := os.ReadFile(exe); readErr == nil && distribution.HasCodeSignature(current) {
			return result, errors.New("release binary is missing a HarmonyOS code signature; refusing to replace the signed installation")
		}
	}
	if err := replaceBinary(ctx, exe, lockPath, binData); err != nil {
		return result, err
	}
	result.Current = result.Latest
	result.Status = "updated"
	if synced, syncErr := syncSkillsFunc(ctx, exe); syncErr != nil {
		result.SkillSyncError = syncErr.Error()
	} else {
		result.Skills = synced.Targets
	}
	return result, nil
}

func runSkillSync(ctx context.Context, exe string) (skill.Report, error) {
	out, err := exec.CommandContext(ctx, exe, "skill", "sync").Output()
	if err != nil {
		return skill.Report{}, err
	}
	var rep skill.Report
	if err := json.Unmarshal(out, &rep); err != nil {
		return skill.Report{}, err
	}
	return rep, nil
}

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimit(f, limit)
}

func verify(data, sums []byte, name string) error {
	want := fmt.Sprintf("%x", sha256.Sum256(data))
	count := 0
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == name {
			if !strings.EqualFold(fields[0], want) {
				return errors.New("release SHA-256 mismatch")
			}
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("expected one SHA256SUMS entry for %s", name)
	}
	return nil
}

func extractBinary(archiveName string, data []byte) ([]byte, error) {
	if strings.HasSuffix(archiveName, ".zip") {
		return extractFromZip(data)
	}
	if strings.HasSuffix(archiveName, ".tar.gz") {
		return extractFromTarGz(data)
	}
	return nil, fmt.Errorf("unsupported archive format: %s", archiveName)
}

func extractFromTarGz(data []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	want := distribution.Binary()
	var bin []byte
	var found bool
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(hdr.Name, "./")
		if !fs.ValidPath(name) || !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:") {
			return nil, errors.New("unexpected release entry")
		}
		if hdr.Typeflag != tar.TypeReg {
			return nil, errors.New("unexpected non-regular release entry")
		}
		if name != want {
			return nil, errors.New("unexpected release entry")
		}
		if found {
			return nil, errors.New("duplicate release binary")
		}
		bin, err = readLimit(tr, maxArchive)
		if err != nil {
			return nil, err
		}
		found = true
	}
	if !found || len(bin) == 0 {
		return nil, errors.New("release archive is missing CLI binary")
	}
	return bin, nil
}

func extractFromZip(data []byte) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	want := distribution.Binary()
	var bin []byte
	var found bool
	for _, entry := range z.File {
		name := entry.Name
		if !fs.ValidPath(name) || !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:") || !entry.Mode().IsRegular() {
			return nil, errors.New("unexpected release entry")
		}
		if name != want {
			return nil, errors.New("unexpected release entry")
		}
		if found {
			return nil, errors.New("duplicate release binary")
		}
		if entry.UncompressedSize64 > maxArchive {
			return nil, errors.New("release contents too large")
		}
		rc, err := entry.Open()
		if err != nil {
			return nil, err
		}
		bin, err = readLimit(rc, int64(entry.UncompressedSize64))
		rc.Close()
		if err != nil {
			return nil, err
		}
		found = true
	}
	if !found || len(bin) == 0 {
		return nil, errors.New("release archive is missing CLI binary")
	}
	return bin, nil
}

func replaceBinary(ctx context.Context, exe, lockPath string, binData []byte) error {
	lock := flock.New(lockPath)
	ok, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("could not lock installation")
	}
	defer lock.Unlock()

	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".harmony-ops-upgrade-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if err := fsutil.ChmodFile(tmp, 0755); err != nil {
		tmp.Close()
		return err
	}
	_, err = tmp.Write(binData)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}

	if runtime.GOOS == "windows" {
		oldPath := exe + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exe, oldPath); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, exe); err != nil {
			_ = os.Rename(oldPath, exe)
			return err
		}
		_ = os.Remove(oldPath)
		return nil
	}
	return os.Rename(tmpPath, exe)
}
