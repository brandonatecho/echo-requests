//go:build windows

package update

import (
	"os"
	"os/exec"
)

// Restart starts the updated program with this process's arguments. Windows cannot replace a running
// process, so the caller must exit afterwards (and should have released its listening port first).
func (u *Updater) Restart() error {
	exe, err := u.exePath()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, os.Args[1:]...) //nolint:gosec // our own installed binary
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Start()
}
