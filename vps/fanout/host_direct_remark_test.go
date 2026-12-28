package main

import (
    "encoding/base64"
    "encoding/json"
    "net/http/httptest"
    "net/url"
    "testing"
)

func TestHostDirectRemarkSurvivesRestartAndAllSubscriptionFormats(t *testing.T) {
    n, runtime, ts := rollbackFixture(t)
    direct := *n.store.Inbounds[0]
    direct.ID, direct.Port, direct.HostDirect, direct.BoundTo = 2, 30000, true, ""
    direct.Remark = "VPS 本机直出"
    n.store.Inbounds = append(n.store.Inbounds, &direct)
    n.store.NextID = 3
    usePanel(t, n)
    useSettings(t)
    m := NewManager(32, t.TempDir())
    m.tunnels[1] = ts[0]
    token, err := subToken()
    if err != nil { t.Fatal(err) }
    name := "德国 VPS <备用> & #1"
    w := httptest.NewRecorder()
    apiInboundUpdate(m)(w, httptest.NewRequest("POST", "/api/panel/inbound/update?id=2&name_mode=custom&remark="+url.QueryEscape(name), nil))
    if w.Code != 200 { t.Fatal("rename failed", w.Code) }
    stored, err := loadNativeStore(n.dir)
    if err != nil { t.Fatal(err) }
    expected := direct
    expected.Remark, expected.NameMode = name, "custom"
    want, _ := json.Marshal(expected)
    got, _ := json.Marshal(stored.byID(2))
    if string(want) != string(got) { t.Fatal("rename changed connection identity or did not persist") }
    n.store, n.committed = stored, stored
    invalidateInbounds()
    for _, format := range []string{"links", "base64", "clash"} {
        w = httptest.NewRecorder()
        handleSub(m)(w, httptest.NewRequest("GET", "/sub?token="+token+"&vpn=0&third=0&target="+format, nil))
        if w.Code != 200 { t.Fatal("subscription failed", format, w.Code) }
        if format == "clash" {
            var cfg struct { Proxies []struct { Name string `json:"name"` } `json:"proxies"` }
            if json.Unmarshal(w.Body.Bytes(), &cfg) != nil || len(cfg.Proxies) != 1 || cfg.Proxies[0].Name != name { t.Fatal("Clash lost direct remark") }
        } else {
            body := w.Body.String()
            if format == "base64" { decoded, err := base64.StdEncoding.DecodeString(body); if err != nil { t.Fatal(err) }; body = string(decoded) }
            u, err := url.Parse(body)
            if err != nil || u.Fragment != name || u.Port() != "30000" { t.Fatal("subscription lost direct remark or changed port", format) }
        }
    }
    if err := n.setHostDirect(false, "unused.invalid", ts); err != nil { t.Fatal(err) }
    if err := n.setHostDirect(true, "unused.invalid", ts); err != nil { t.Fatal(err) }
    if n.store.byID(2).Remark != name { t.Fatal("toggle reset custom remark") }
    runtime.reject = true
    rejected := "must not persist"
    if n.UpdateInbound(2, InboundPatch{Remark: &rejected}, ts) == nil || n.store.byID(2).Remark != name { t.Fatal("rejected change lost saved remark") }
}
