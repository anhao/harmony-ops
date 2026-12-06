// Package upgrade installs matching CLI and Skill versions into a portable bundle.
package upgrade

import (
	"archive/zip"
	"bytes"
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
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"harmony-ops/internal/distribution"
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
		return "https://api.github.com/repos/anhao/harmony-ops-skill/releases/latest", nil
	case "atomgit":
		return "https://api.atomgit.com/api/v5/repos/qq_15502821/harmony-ops-skill/releases/latest?type=latest", nil
	default:
		return "", fmt.Errorf("unknown release source %q", source)
	}
}

var client = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || len(via) >= 10 {
		return errors.New("invalid release download redirect")
	}
	return nil
}}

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

func filename(tag string) string {
	return fmt.Sprintf("harmony-ops-%s-%s-%s.zip", tag, runtime.GOOS, runtime.GOARCH)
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
	Source  string `json:"source"`
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Status  string `json:"status"`
}

func Run(ctx context.Context, source string, check bool, archive string) (Result, error) {
	var result Result
	exe, err := os.Executable()
	if err != nil {
		return result, err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return result, err
	}
	versions := filepath.Dir(filepath.Dir(exe))
	root := filepath.Dir(versions)
	if filepath.Base(versions) != "versions" || !distribution.ValidVersion(distribution.Version) || filepath.Base(filepath.Dir(exe)) != distribution.Version {
		return result, errors.New("upgrade requires the portable release package")
	}
	return runAt(ctx, root, source, check, archive)
}

func runAt(ctx context.Context, root, source string, check bool, archive string) (Result, error) {
	var result Result
	current, err := distribution.Active(root)
	if err != nil {
		return result, err
	}
	result.Current = current
	var sumsURL, zipURL, name string
	if archive != "" {
		result.Source = "local"
		name = filepath.Base(archive)
		tag := strings.TrimSuffix(strings.TrimPrefix(name, "harmony-ops-"), "-"+runtime.GOOS+"-"+runtime.GOARCH+".zip")
		if !distribution.ValidVersion(tag) || filename(tag) != name {
			return result, errors.New("expected the release ZIP for this OS and architecture with its original filename")
		}
		result.Latest = tag
	} else {
		result.Source = source
		address, err := endpoint(source)
		if err != nil {
			return result, err
		}
		data, err := fetch(ctx, address, 1<<20)
		if err != nil {
			return result, err
		}
		var release Release
		if err = json.Unmarshal(data, &release); err != nil {
			return result, err
		}
		if release.Prerelease || release.Draft || !distribution.ValidVersion(release.Tag) {
			return result, errors.New("expected a stable release tag")
		}
		result.Latest = release.Tag
		name = filename(release.Tag)
		zipURL, err = release.asset(name)
		if err != nil {
			return result, err
		}
		sumsURL, err = release.asset("SHA256SUMS")
		if err != nil {
			return result, err
		}
	}
	if !newer(result.Latest, current) {
		result.Status = "up_to_date"
		return result, nil
	}
	if check {
		result.Status = "available"
		return result, nil
	}
	var sums, data []byte
	if archive != "" {
		sums, err = readFile(filepath.Join(filepath.Dir(archive), "SHA256SUMS"), 1<<20)
		if err == nil {
			data, err = readFile(archive, maxArchive)
		}
	} else {
		sums, err = fetch(ctx, sumsURL, 1<<20)
		if err == nil {
			data, err = fetch(ctx, zipURL, maxArchive)
		}
	}
	if err != nil {
		return result, err
	}
	if err = verify(data, sums, name); err != nil {
		return result, err
	}
	current, changed, err := install(ctx, root, result.Latest, data)
	if err != nil {
		return result, err
	}
	result.Current = current
	result.Status = "up_to_date"
	if changed {
		result.Status = "updated"
	}
	return result, nil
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

func install(ctx context.Context, root, tag string, data []byte) (string, bool, error) {
	lock := flock.New(filepath.Join(root, ".upgrade.lock"))
	ok, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, errors.New("could not lock installation")
	}
	defer lock.Unlock()
	current, err := distribution.Active(root)
	if err != nil {
		return "", false, err
	}
	if !newer(tag, current) {
		return current, false, nil
	}
	versions := filepath.Join(root, "versions")
	target := filepath.Join(versions, tag)
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	receipt := ".archive-sha256"
	if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		stage, err := os.MkdirTemp(versions, ".upgrade-")
		if err != nil {
			return "", false, err
		}
		defer os.RemoveAll(stage)
		if err = unpack(data, stage, tag); err != nil {
			return "", false, err
		}
		if err = os.WriteFile(filepath.Join(stage, receipt), []byte(sum), 0600); err != nil {
			return "", false, err
		}
		if err = os.Rename(stage, target); err != nil {
			return "", false, err
		}
	} else {
		got, err := os.ReadFile(filepath.Join(target, receipt))
		if err != nil || string(got) != sum {
			return "", false, fmt.Errorf("existing version directory conflicts: %s", target)
		}
	}
	next, err := os.CreateTemp(root, ".current-")
	if err != nil {
		return "", false, err
	}
	defer os.Remove(next.Name())
	_, err = fmt.Fprintln(next, tag)
	if closeErr := next.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(next.Name(), filepath.Join(root, "CURRENT"))
	}
	return tag, err == nil, err
}

func unpack(data []byte, stage, tag string) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	prefix := "harmony-ops/versions/" + tag + "/"
	required := map[string]bool{distribution.Binary(): true, "GUIDE.md": true, "references/credentials.md": true, "references/operations.md": true}
	var total int64
	for _, entry := range z.File {
		name, ok := strings.CutPrefix(entry.Name, prefix)
		if !ok {
			continue
		}
		if !(name == distribution.Binary() || name == "GUIDE.md" || (strings.HasPrefix(name, "references/") && strings.HasSuffix(name, ".md"))) ||
			!fs.ValidPath(name) || !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:") || !entry.Mode().IsRegular() {
			return errors.New("unexpected release entry")
		}
		if entry.UncompressedSize64 > uint64(maxArchive-total) {
			return errors.New("release contents too large")
		}
		body, err := entry.Open()
		if err != nil {
			return err
		}
		content, err := readLimit(body, int64(entry.UncompressedSize64))
		body.Close()
		if err != nil {
			return err
		}
		total += int64(len(content))
		dest := filepath.Join(stage, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		mode := fs.FileMode(0644)
		if name == distribution.Binary() {
			mode = 0755
		}
		f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = f.Write(content)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		delete(required, name)
	}
	if len(required) != 0 {
		return errors.New("release is missing CLI or Skill files")
	}
	return nil
}
