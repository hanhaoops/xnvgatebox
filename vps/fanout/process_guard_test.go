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
		if err != nil || len(args) != 4 || args[1] != "AES-128-CBC" { t.Fatal("lost legacy data cipher", err) }
		if strings.Contains(version, "2.4.") && args[2] != "--ncp-ciphers" { t.Fatal("OpenVPN 2.4 received a 2.5-only option") }
		if !strings.Contains(version, "2.4.") && args[2] != "--data-ciphers" { t.Fatal("modern cipher negotiation changed") }
	}
	for _, version := range []string{"", "not-openvpn", "OpenVPN 2.3.18", "OpenVPN 3.0"} {
		if _, err := openvpnCipherOptions(version); err == nil { t.Fatal("unsupported version accepted") }
	}
}

func TestOpenVPNInstalledCipherOptions(t *testing.T) {
	if _, err := exec.LookPath("openvpn"); err != nil { t.Skip("OpenVPN not installed in this test host") }
	version, err := exec.Command("openvpn", "--version").Output(); if err != nil { t.Fatal(err) }
	args, err := openvpnCipherOptions(string(version)); if err != nil { t.Fatal(err) }
	args=append(args,"--show-ciphers")
	if out, err := exec.Command("openvpn", args...).CombinedOutput(); err != nil || !strings.Contains(string(out),"AES-128-CBC") { t.Fatalf("installed OpenVPN rejected selected options: %v",err) }
}

func TestLegacyVPNGuardChild(t *testing.T) {
	marker:=os.Getenv("XNV_TEST_GUARD_MARKER")
	if marker=="" { return }
	cmd:=exec.Command(os.Args[0],"-test.run=^TestLegacyVPNGuardDropChild$","-test.timeout=30s")
	cmd.Env=append(os.Environ(),"XNV_TEST_GUARD_DROP=1")
	done,err:=startVPNProcess(cmd);if err!=nil { t.Fatal(err) }
	defer func(){ _=cmd.Process.Kill(); <-done }()
	deadline:=time.Now().Add(5*time.Second)
	for time.Now().Before(deadline) {
		pids,err:=os.ReadFile(filepath.Join("/proc",strconv.Itoa(cmd.Process.Pid),"task",strconv.Itoa(cmd.Process.Pid),"children"))
		if err==nil && len(strings.Fields(string(pids)))>0 {
			child,_:=strconv.Atoi(strings.Fields(string(pids))[0])
			grandchildren,_:=os.ReadFile(filepath.Join("/proc",strconv.Itoa(child),"task",strconv.Itoa(child),"children"))
			if len(strings.Fields(string(grandchildren)))==0 {time.Sleep(10*time.Millisecond);continue}
			grandchild,_:=strconv.Atoi(strings.Fields(string(grandchildren))[0]);blob,_:=json.Marshal([]int{cmd.Process.Pid,child,grandchild})
			if err:=os.WriteFile(marker,blob,0600);err!=nil {t.Fatal(err)}
			select{}
		}
		time.Sleep(10*time.Millisecond)
	}
	t.Fatal("guarded child did not create its descendant")
}

func TestLegacyVPNGuardDropChild(t *testing.T) {
	if os.Getenv("XNV_TEST_GUARD_DROP")!="1" {return}
	if err:=syscall.Setgid(65534);err!=nil {t.Fatal(err)}
	if err:=syscall.Setuid(65534);err!=nil {t.Fatal(err)}
	if err:=exec.Command("/bin/sh","-c","sleep 600 & wait").Run();err!=nil {t.Fatal(err)}
}

func TestLegacyVPNGuardParentDeathKillsDescendants(t *testing.T) {
	if os.Geteuid()!=0 { t.Skip("requires a disposable privileged Linux host") }
	control:=exec.Command("sleep","600");if err:=control.Start();err!=nil {t.Fatal(err)}
	defer func(){_=control.Process.Kill();_=control.Wait()}()
	marker:=filepath.Join(t.TempDir(),"children.json")
	parent:=exec.Command(os.Args[0],"-test.run=^TestLegacyVPNGuardChild$","-test.timeout=30s")
	parent.Env=append(os.Environ(),"XNV_TEST_GUARD_MARKER="+marker)
	if err:=parent.Start();err!=nil {t.Fatal(err)}
	defer func(){_=parent.Process.Kill();_=parent.Wait()}()
	var pids []int
	deadline:=time.Now().Add(8*time.Second)
	for time.Now().Before(deadline) {
		if blob,err:=os.ReadFile(marker);err==nil && json.Unmarshal(blob,&pids)==nil {break}
		time.Sleep(10*time.Millisecond)
	}
	if len(pids)!=3 {t.Fatal("guard test failed to start; PID namespaces must be available")}
	if err:=parent.Process.Kill();err!=nil {t.Fatal(err)}
	_=parent.Wait()
	deadline=time.Now().Add(5*time.Second)
	for time.Now().Before(deadline) {
		alive:=false
		for _,pid:=range pids {
			if blob,err:=os.ReadFile(filepath.Join("/proc",strconv.Itoa(pid),"stat"));err==nil {
				fields:=strings.Fields(string(blob)[strings.LastIndex(string(blob),")")+2:]);if len(fields)>0 && fields[0]!="Z" {alive=true}
			}
		}
		if !alive {if err:=control.Process.Signal(syscall.Signal(0));err!=nil {t.Fatal("unrelated process was affected")};return}
		time.Sleep(10*time.Millisecond)
	}
	t.Fatal("parent death left a live VPN descendant")
}
