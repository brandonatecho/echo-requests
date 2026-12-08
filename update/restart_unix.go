//go:build !windows

package update

import (
	"os"
	"syscall"
)

// Restart replaces this process with the program on disk (the updated one), keeping its arguments.
// It only returns if that fails.
func (u *Updater) Restart() error {
	exe, err := u.exePath()
	if err != nil {
		return err
	}
	return syscall.Exec(exe, os.Args, os.Environ()) //nolint:gosec // our own installed binary
}
