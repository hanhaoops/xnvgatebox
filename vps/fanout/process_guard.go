package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// A privileged supervisor becomes PID 1 in a private PID namespace. When its
// parent dies, Linux kills that supervisor and all descendants, including PPP hooks.
// This works on pre-pidfd kernels without signalling a recycled host PID.
func guardVPNProcess(cmd *exec.Cmd) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	path, args := cmd.Path, append([]string(nil), cmd.Args[1:]...)
	cmd.Path = executable
	cmd.Args = append([]string{executable, "--vpn-namespace-init", path}, args...)
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Cloneflags |= syscall.CLONE_NEWPID
	cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL
	return nil
}

// Keep namespace init privileged: sstpc/pppd may change UID, which clears their
// own PDEATHSIG. The supervisor keeps the parent-death contract for the tree.
func init() {
	if len(os.Args) < 2 || os.Args[1] != "--vpn-namespace-init" {
		return
	}
	if os.Getpid() != 1 || os.Geteuid() != 0 || len(os.Args) < 3 {
		os.Exit(125)
	}
	child := exec.Command(os.Args[2], os.Args[3:]...)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := child.Run(); err != nil {
		if status, ok := err.(*exec.ExitError); ok && status.ExitCode() > 0 {
			os.Exit(status.ExitCode())
		}
		os.Exit(125)
	}
	os.Exit(0)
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
		err := guardVPNProcess(cmd)
		if err == nil {
			err = cmd.Start()
		}
		started <- err
		if err == nil {
			finished <- cmd.Wait()
		}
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

// OpenVPN 2.4 prints valid --version output but exits with its usage status (1).
// Accept that documented legacy result only after parsing a supported version.
func openvpnVersionResult(version []byte, commandErr error) ([]string, error) {
	args, err := openvpnCipherOptions(string(version))
	if err != nil {
		return nil, err
	}
	if commandErr != nil {
		status, ok := commandErr.(*exec.ExitError)
		if !ok || status.ExitCode() != 1 || args[2] != "--ncp-ciphers" {
			return nil, fmt.Errorf("无法检查 OpenVPN 版本")
		}
	}
	return args, nil
}
