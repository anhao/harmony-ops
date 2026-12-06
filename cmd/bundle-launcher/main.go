// The portable launcher stays outside version directories so Windows can switch
// versions while an older process is still running.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"

	"harmony-ops/internal/distribution"
)

func main() {
	path, err := os.Executable()
	if err == nil {
		path, err = filepath.EvalSymlinks(path)
	}
	if err == nil {
		root := filepath.Dir(path)
		var version string
		version, err = distribution.Active(root)
		if err == nil {
			cmd := exec.Command(filepath.Join(root, "versions", version, distribution.Binary()), os.Args[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			// The foreground child receives terminal interrupts directly.
			signals := make(chan os.Signal, 1)
			signal.Notify(signals, os.Interrupt)
			err = cmd.Run()
			signal.Stop(signals)
		}
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() >= 0 {
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
