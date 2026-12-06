package distribution

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Version is set by the release build.
var Version = "dev"

var stable = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func ValidVersion(s string) bool { return stable.MatchString(s) }

func Binary() string {
	if runtime.GOOS == "windows" {
		return "harmony-ops.exe"
	}
	return "harmony-ops"
}

func Active(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "CURRENT"))
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(data))
	if !ValidVersion(v) {
		return "", fmt.Errorf("invalid CURRENT version")
	}
	return v, nil
}
