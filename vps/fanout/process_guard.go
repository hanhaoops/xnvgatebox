package main

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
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
