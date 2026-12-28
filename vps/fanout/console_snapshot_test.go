package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleSnapshotPrivateAndConsistent(t *testing.T) {
	_, _, m, c := thirdPartyFixture(t)
	useSettings(t)
	m.nodes = []Node{{HostName: "demo.invalid", Config: "never-export-profile"}}
	mux := http.NewServeMux()
	c.routes(mux)
	a, _, err := NewAuth(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/console/snapshot", nil)
	w := httptest.NewRecorder()
	a.Wrap(mux).ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatal("snapshot available without a management session")
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/console/snapshot", nil))
	if w.Code != 405 {
		t.Fatal("snapshot accepted a write")
	}
	oldIP := publicIPOverride
	setPublicIPOverride("192.0.2.1")
	t.Cleanup(func() { setPublicIPOverride(oldIP) })
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("invalid snapshot response")
	}
	for _, private := range []string{"supplier-user", "supplier-secret", "fixture-private", "never-export-profile"} {
		if strings.Contains(w.Body.String(), private) {
			t.Fatal("private data in snapshot")
		}
	}
	var data struct {
		Summary      struct{ Allocated, Candidates int }
		View         ExitsView
		Nodes        []Node
		Proxies      []struct{ ID int }
		Subscription struct{ URL string }
	}
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Summary.Allocated != 1 || len(data.View.Exits) != 1 ||
		len(data.Nodes) != 1 || data.Summary.Candidates != 1 || len(data.Proxies) != 1 || data.Proxies[0].ID != 2 ||
		!strings.Contains(data.Subscription.URL, "/sub?token=") {
		t.Fatal("missing console data")
	}
}

func TestHostDirectRemarkLiveConfigReuse(t *testing.T) {
	n, run, ts := rollbackFixture(t)
	ib := n.store.byID(1)
	ib.BoundTo, ib.HostDirect = "", true
	if err := n.OnTunnelsChanged(ts); err != nil || run.starts != 1 {
		t.Fatal("initial startup skipped due to stale files", err)
	}
	remark := "香港备用机"
	if err := n.UpdateInbound(1, InboundPatch{Remark: &remark}, ts); err != nil {
		t.Fatal(err)
	}
	if err := n.OnTunnelsChanged(ts); err != nil || run.starts != 1 || run.stops != 0 {
		t.Fatal("remark or repeated sync disrupted live connections", err)
	}
	n.transactionHook = func(stage string) error {
		if stage == "after_native_write" {
			return errors.New("synthetic write failure")
		}
		return nil
	}
	bad := "uncommitted"
	if n.UpdateInbound(1, InboundPatch{Remark: &bad}, ts) == nil {
		t.Fatal("failed transaction reported success")
	}
	n.transactionHook = nil
	disk, err := loadNativeStore(n.dir)
	if err != nil || disk.byID(1).Remark != remark || n.store.byID(1).Remark != remark || run.starts != 1 || run.stops != 0 {
		t.Fatal("rollback did not preserve remark and running instance")
	}
	run.running = false
	if err := n.OnTunnelsChanged(ts); err != nil || run.starts != 2 {
		t.Fatal("dead process not replaced", err)
	}
	ts[0].Status = "failed"
	if err := n.OnTunnelsChanged(ts); err != nil || run.starts != 3 || strings.Contains(string(run.configs[2]), "fixture-pass") {
		t.Fatal("changed route did not remove unhealthy SOCKS outbound", err)
	}
	port := 30002
	if err := n.UpdateInbound(1, InboundPatch{Port: &port}, ts); err != nil || run.starts != 4 {
		t.Fatal("changed listener not applied", err)
	}
}

func TestHostDirectDuplicateSlotSyncKeepsRuntime(t *testing.T) {
	n, run, ts := rollbackFixture(t)
	n.store.byID(1).BoundSlot = 1
	if err := n.OnTunnelsChanged(ts); err != nil {
		t.Fatal(err)
	}
	ts[0].Node.HostName = "changed"
	if err := n.Rebind("a", ts[0], ts); err != nil || run.starts != 1 || n.store.byID(1).BoundTo != "changed" {
		t.Fatal("same stable route restarted Xray or lost binding", err)
	}
	ts[0].setCredential(SocksCred{User: "fixture-user", Pass: "new-pass"})
	if err := n.ResyncOutbound(ts[0], ts); err != nil || run.starts != 2 {
		t.Fatal("new credentials did not reach Xray", err)
	}
}

func TestHostDirectReloadsRotatedTLSFiles(t *testing.T) {
	n, run, ts := rollbackFixture(t)
	ib := n.store.byID(1)
	cert, key := filepath.Join(n.dir, "cert"), filepath.Join(n.dir, "key")
	ib.Security, ib.TLS = "tls", &tlsConfig{CertFile: cert, KeyFile: key}
	for _, path := range []string{cert, key} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		file   string
		starts int
	}{{"", 1}, {"", 1}, {cert, 2}, {key, 3}} {
		if step.file != "" {
			if err := os.WriteFile(step.file, []byte("rotated"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := n.OnTunnelsChanged(ts); err != nil || run.starts != step.starts {
			t.Fatal("unexpected TLS reuse decision", err)
		}
	}
}
