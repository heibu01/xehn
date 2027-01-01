//go:build !windows

package core

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

func hideConsole(*exec.Cmd) {}

// gracefulStop arranges for the core to be asked to exit with SIGTERM before
// it is killed, so mihomo can close the TUN and remove its strict-route
// firewall rules (iptables/nftables on Linux, pf on macOS) instead of leaving
// them behind after a SIGKILL and locking the host out of the network.
func gracefulStop(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return cmd.Process.Signal(syscall.SIGTERM)
	}
	// If the core ignores SIGTERM, Go sends os.Kill after this delay — the
	// same backstop Core.Stop already applies, so teardown can never hang.
	cmd.WaitDelay = 3 * time.Second
}

func spawnWatchdog(corePID int) {}

// StartHiddenNoFeedback is the non-Windows counterpart of the Windows-only
// launcher: there is no console flash to suppress here, so start the helper
// detached and hand back its pid.
func StartHiddenNoFeedback(exe string, args ...string) (int, error) {
	if exe == "" {
		return 0, errors.New("core: empty executable path")
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}

// WaitClientOrCore is only implemented on Windows: nowhere else is a
// watchdog ever spawned (spawnWatchdog is a no-op), so the answer never
// matters.
func WaitClientOrCore(clientPID, corePID int) (bool, error) {
	return false, errors.New("core: watchdog is not supported on this platform")
}

// KillByPID is only implemented on Windows (the only platform the client
// manages a system proxy and a long-lived core on).
func KillByPID(pid int, expectExe string) error {
	return errors.New("core: kill by pid is not supported on this platform")
}

// KillStaleCores is Windows-only; elsewhere the core is tied to the client's
// own lifetime by the shell, so there is nothing to reap.
func KillStaleCores(exe string) int { return 0 }

// KillStalePortableCores is Windows-only; elsewhere no portable core outlives
// its client.
func KillStalePortableCores() int { return 0 }
