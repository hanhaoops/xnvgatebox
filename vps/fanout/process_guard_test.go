package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestOpenVPNVersionCipherOptions(t *testing.T) {
	for _, version := range []string{"OpenVPN 2.4.7 x86_64", "OpenVPN 2.5.1 x86_64", "OpenVPN 2.6.19 x86_64"} {
		args, err := openvpnCipherOptions(version)
		if err != nil || len(args) != 4 || args[1] != "AES-128-CBC" {
			t.Fatal("lost legacy data cipher", err)
		}
		if strings.Contains(version, "2.4.") && args[2] != "--ncp-ciphers" {
			t.Fatal("OpenVPN 2.4 received a 2.5-only option")
		}
		if !strings.Contains(version, "2.4.") && args[2] != "--data-ciphers" {
			t.Fatal("modern cipher negotiation changed")
		}
	}
	for _, version := range []string{"", "not-openvpn", "OpenVPN 2.3.18", "OpenVPN 3.0"} {
		if _, err := openvpnCipherOptions(version); err == nil {
			t.Fatal("unsupported version accepted")
		}
	}
}

func TestOpenVPNInstalledCipherOptions(t *testing.T) {
	if _, err := exec.LookPath("openvpn"); err != nil {
		t.Skip("OpenVPN not installed in this test host")
	}
	version, err := exec.Command("openvpn", "--version").Output()
	args, err := openvpnVersionResult(version, err)
	if err != nil {
		t.Fatal(err)
	}
	args = append(args, "--show-ciphers")
	out, showErr := exec.Command("openvpn", args...).CombinedOutput()
	legacyUsage := false
	if status, ok := showErr.(*exec.ExitError); ok {
		legacyUsage = status.ExitCode() == 1 && args[2] == "--ncp-ciphers"
	}
	if (showErr != nil && !legacyUsage) || !strings.Contains(string(out), "AES-128-CBC") {
		t.Fatalf("installed OpenVPN rejected selected options: %v", showErr)
	}
}

func TestOpenVPNLegacyVersionExit(t *testing.T) {
	exitOne := exec.Command("/bin/sh", "-c", "exit 1").Run()
	if _, err := openvpnVersionResult([]byte("OpenVPN 2.4.7 x86_64"), exitOne); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"OpenVPN 2.6.19 x86_64", "invalid"} {
		if _, err := openvpnVersionResult([]byte(version), exitOne); err == nil {
			t.Fatal("unexpected failing command accepted")
		}
	}
}

func TestLegacyVPNGuardChild(t *testing.T) {
	marker := os.Getenv("XNV_TEST_GUARD_MARKER")
	if marker == "" {
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLegacyVPNGuardDropChild$", "-test.timeout=30s")
	cmd.Env = append(os.Environ(), "XNV_TEST_GUARD_DROP=1")
	if os.Getenv("XNV_TEST_GUARD_PGID") == "1" {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	done, err := startVPNProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); <-done }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pids := legacyGuardTree(cmd.Process.Pid)
		if len(pids) >= 4 {
			blob, _ := json.Marshal(pids)
			if err := os.WriteFile(marker, blob, 0600); err != nil {
				t.Fatal(err)
			}
			select {}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("guarded child did not create its descendant")
}

func legacyGuardTree(root int) []int {
	pids := []int{root}
	seen := map[int]bool{root: true}
	for at := 0; at < len(pids); at++ {
		paths, _ := filepath.Glob(filepath.Join("/proc", strconv.Itoa(pids[at]), "task", "*", "children"))
		for _, path := range paths {
			blob, _ := os.ReadFile(path)
			for _, field := range strings.Fields(string(blob)) {
				pid, err := strconv.Atoi(field)
				if err == nil && !seen[pid] {
					seen[pid] = true
					pids = append(pids, pid)
				}
			}
		}
	}
	return pids
}

func TestLegacyVPNGuardDropChild(t *testing.T) {
	if os.Getenv("XNV_TEST_GUARD_DROP") != "1" {
		return
	}
	if err := syscall.Setgid(65534); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setuid(65534); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("/bin/sh", "-c", "sleep 600 & wait").Run(); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyVPNGuardParentDeathKillsDescendants(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires a disposable privileged Linux host")
	}
	for _, mode := range []string{"openvpn", "sstp"} {
		t.Run(mode, func(t *testing.T) { legacyGuardParentDeath(t, mode == "sstp") })
	}
}

func legacyGuardParentDeath(t *testing.T, group bool) {
	control := exec.Command("sleep", "600")
	if err := control.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = control.Process.Kill(); _ = control.Wait() }()
	marker := filepath.Join(t.TempDir(), "children.json")
	parent := exec.Command(os.Args[0], "-test.run=^TestLegacyVPNGuardChild$", "-test.timeout=30s")
	parent.Env = append(os.Environ(), "XNV_TEST_GUARD_MARKER="+marker)
	if group {
		parent.Env = append(parent.Env, "XNV_TEST_GUARD_PGID=1")
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Process.Kill(); _ = parent.Wait() }()
	var pids []int
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if blob, err := os.ReadFile(marker); err == nil && json.Unmarshal(blob, &pids) == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(pids) < 4 {
		t.Fatal("guard test failed to start; PID namespaces must be available")
	}
	if err := parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = parent.Wait()
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		alive := false
		for _, pid := range pids {
			if blob, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat")); err == nil {
				fields := strings.Fields(string(blob)[strings.LastIndex(string(blob), ")")+2:])
				if len(fields) > 0 && fields[0] != "Z" {
					alive = true
				}
			}
		}
		if !alive {
			if err := control.Process.Signal(syscall.Signal(0)); err != nil {
				t.Fatal("unrelated process was affected")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("parent death left a live VPN descendant")
}
