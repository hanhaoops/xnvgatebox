package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// The VPN leader becomes PID 1 in a private PID namespace. When its parent
// dies, Linux kills that leader and all descendants, including PPP hooks.
// This works on pre-pidfd kernels without signalling a recycled host PID.
func guardVPNProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Cloneflags |= syscall.CLONE_NEWPID
	cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL
}

// Linux PDEATHSIG belongs to the creating thread. Keep that thread alive until
// Wait completes, so normal Go thread retirement cannot terminate a healthy VPN.
func startVPNProcess(cmd *exec.Cmd) (<-chan error, error) {
	started := make(chan error, 1)
	finished := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if mainNetns != nil {
			if err := unix.Setns(int(mainNetns.Fd()), unix.CLONE_NEWNET); err != nil {
				started <- err
				close(finished)
				return // End this locked thread; never return an unknown namespace to Go.
			}
		}
		defer runtime.UnlockOSThread()
		guardVPNProcess(cmd)
		err := cmd.Start()
		started <- err
		if err == nil { finished <- cmd.Wait() }
		close(finished)
	}()
	return finished, <-started
}

func openvpnCipherOptions(version string) ([]string, error) {
	fields := strings.Fields(version)
	var major, minor int
	if len(fields) < 2 || fields[0] != "OpenVPN" {
		return nil, fmt.Errorf("无法识别 OpenVPN 版本")
	}
	if _, err := fmt.Sscanf(fields[1], "%d.%d", &major, &minor); err != nil || major != 2 || minor < 4 {
		return nil, fmt.Errorf("需要 OpenVPN 2.4 或更新的 2.x 版本")
	}
	if minor == 4 {
		return []string{"--cipher", "AES-128-CBC", "--ncp-ciphers", "AES-256-GCM:AES-128-GCM"}, nil
	}
	return []string{"--cipher", "AES-128-CBC", "--data-ciphers", "AES-128-CBC:AES-256-GCM:AES-128-GCM:CHACHA20-POLY1305"}, nil
}
