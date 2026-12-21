package backend

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"meowl/backend/traffic"
)

func setupTestEnv(t *testing.T) *Hub {
	t.Helper()
	tmpDir := t.TempDir()
	CloseDB()
	InitDB(filepath.Join(tmpDir, "test_history.db"))
	InitCA(tmpDir)
	t.Cleanup(func() {
		StopGoProxy()
		CloseDB()
	})
	hub := NewHub()
	go hub.Run()
	return hub
}

func getFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestDBInterceptsAndHistoryLifecycle(t *testing.T) {
	setupTestEnv(t)

	// Empty DB returns non-nil slices (encodes as [] not null in JSON)
	if hist := GetHistory(); hist == nil || len(hist) != 0 {
		t.Fatalf("expected non-nil empty history slice, got %#v", hist)
	}
	if ints := GetIntercepts(); ints == nil || len(ints) != 0 {
		t.Fatalf("expected non-nil empty intercepts slice, got %#v", ints)
	}

	evt := TrafficEvent{
		UID:                 "test-uid-1",
		Method:              "POST",
		Host:                "example.com",
		Path:                "/api/login",
		Query:               "v=1",
		StatusCode:          0,
		RequestSize:         120,
		RequestHeadersSize:  80,
		PayloadRequestSize:  40,
		UrlLength:           30,
		Source:              "intercept",
		RequestRaw:          "POST /api/login?v=1 HTTP/1.1\nHost: example.com\n\n{\"u\":\"a\"}",
	}

	InsertIntercept(&evt)

	ints := GetIntercepts()
	if len(ints) != 1 || ints[0].UID != "test-uid-1" {
		t.Fatalf("expected 1 intercept record, got %#v", ints)
	}
	if ints[0].RequestHeadersSize != 80 || ints[0].UrlLength != 30 {
		t.Fatalf("expected extended intercept fields persisted, got %+v", ints[0])
	}

	moved := MoveInterceptToHistory("test-uid-1", 200, "HTTP/1.1 200 OK\n\nok", evt.RequestRaw, "2026-12-22T00:00:00Z", 12, "")
	if !moved {
		t.Fatalf("expected MoveInterceptToHistory to return true")
	}

	if intsAfter := GetIntercepts(); len(intsAfter) != 0 {
		t.Fatalf("expected 0 intercepts after move, got %d", len(intsAfter))
	}
	hist := GetHistory()
	if len(hist) != 1 || hist[0].StatusCode != 200 {
		t.Fatalf("expected 1 history item with status 200, got %#v", hist)
	}
}

func TestCustomScriptsPersistenceAndExecution(t *testing.T) {
	setupTestEnv(t)
	app := NewApp()

	scripts := []CustomScript{
		{
			ID:      "s1",
			Name:    "Add Header",
			Enabled: true,
			Code: `
				function onRequest(raw) {
					return raw.replace("HTTP/1.1\n", "HTTP/1.1\nX-Meowl-Script: active\n");
				}
				function onResponse(raw) {
					return raw.replace("hello", "patched");
				}
			`,
		},
	}

	if err := app.SaveCustomScripts(scripts); err != nil {
		t.Fatalf("SaveCustomScripts failed: %v", err)
	}

	// Reload from DB to verify persistence
	scriptsMu.Lock()
	activeScripts = nil
	scriptsMu.Unlock()
	LoadCustomScripts()

	loaded := app.GetCustomScripts()
	if len(loaded) != 1 || loaded[0].Name != "Add Header" {
		t.Fatalf("expected 1 persisted script, got %#v", loaded)
	}

	reqOut := RunScriptsOnRequest("GET / HTTP/1.1\nHost: test\n\n")
	if !strings.Contains(reqOut, "X-Meowl-Script: active") {
		t.Fatalf("expected script to modify request, got: %s", reqOut)
	}

	resOut := RunScriptsOnResponse("HTTP/1.1 200 OK\n\nhello world")
	if !strings.Contains(resOut, "patched world") {
		t.Fatalf("expected script to modify response, got: %s", resOut)
	}
}

func TestLiveProxyForwardingRulesAndScripts(t *testing.T) {
	hub := setupTestEnv(t)

	// Clear any custom scripts from earlier tests
	app := NewApp()
	_ = app.SaveCustomScripts([]CustomScript{})

	// Target upstream HTTP server
	var observedUA string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observedUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><title>Meowl Target</title><body>hello upstream</body></html>"))
	}))
	defer upstream.Close()

	port := getFreePort(t)
	if err := StartGoProxy(hub, port); err != nil {
		t.Fatalf("StartGoProxy failed: %v", err)
	}
	if !IsProxyRunning() {
		t.Fatalf("expected IsProxyRunning() == true")
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
		Timeout:   5 * time.Second,
	}

	resp, err := client.Get(upstream.URL + "/index.html")
	if err != nil {
		t.Fatalf("proxied GET failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != 200 || !strings.Contains(string(body), "hello upstream") {
		t.Fatalf("unexpected proxied response: status=%d body=%q", resp.StatusCode, string(body))
	}
	// Default rule "Meowl Identity" rewrites User-Agent header
	if observedUA != "Meowl App/1.0" {
		t.Fatalf("expected default User-Agent rewrite rule to apply, got %q", observedUA)
	}

	hist := GetHistory()
	if len(hist) == 0 {
		t.Fatalf("expected request recorded in history")
	}
	if hist[0].Title != "Meowl Target" {
		t.Fatalf("expected HTML title extracted, got %q", hist[0].Title)
	}

	// Test Drop rule
	rules := append(GetRules(), Rule{
		ID:       "drop-secret",
		Category: "proxy",
		Name:     "Block Secret Path",
		Enabled:  true,
		Type:     "drop",
		Scope:    "url",
		Pattern:  "/blocked",
		Visible:  true,
	})
	if err := SaveRules(rules); err != nil {
		t.Fatalf("SaveRules failed: %v", err)
	}
	resp2, err := client.Get(upstream.URL + "/blocked")
	if err != nil {
		t.Fatalf("blocked GET failed: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 from drop rule, got %d", resp2.StatusCode)
	}
}

func TestRepeaterResendCRLFAndLF(t *testing.T) {
	setupTestEnv(t)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Echo-Method", r.Method)
		_, _ = w.Write([]byte("echo:" + string(b)))
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)

	rawCRLF := "POST /test HTTP/1.1\r\nHost: " + u.Host + "\r\nContent-Type: text/plain\r\n\r\npayload-crlf"
	res, err := ResendRequest(rawCRLF, u.Host, false)
	if err != nil {
		t.Fatalf("ResendRequest CRLF failed: %v", err)
	}
	if !strings.Contains(res, "echo:payload-crlf") {
		t.Fatalf("expected echoed CRLF body, got: %s", res)
	}
}

func TestFuzzerUTF8MarkersAndExecution(t *testing.T) {
	setupTestEnv(t)

	base := "GET /user?id=§123§&role=§guest§ HTTP/1.1\nHost: example.com\n\n"
	matches := [][]int{
		{strings.Index(base, "§123§"), strings.Index(base, "§123§") + len("§123§")},
		{strings.Index(base, "§guest§"), strings.Index(base, "§guest§") + len("§guest§")},
	}
	built := createRequest(base, matches, []string{"999"})
	expected := "GET /user?id=999&role=guest HTTP/1.1\nHost: example.com\n\n"
	if built != expected {
		t.Fatalf("UTF-8 marker substitution mismatch:\ngot:  %q\nwant: %q", built, expected)
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("item=" + r.URL.Query().Get("q")))
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)

	err := StartFuzzerEngine(nil, FuzzOptions{
		SessionID:  "sess-1",
		TargetURL:  upstream.URL,
		RawRequest: fmt.Sprintf("GET /search?q=§test§ HTTP/1.1\nHost: %s\n\n", u.Host),
		AttackType: "sniper",
		Threads:    2,
		TimeoutMs:  3000,
		PayloadConfigs: []FuzzPayloadConfig{
			{Type: "Simple list", SimpleText: "alpha\nbeta"},
		},
	})
	if err != nil {
		t.Fatalf("StartFuzzerEngine failed: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		fuzzStoreMu.RLock()
		n := len(fuzzStore)
		fuzzStoreMu.RUnlock()
		if n >= 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	fuzzStoreMu.RLock()
	count := len(fuzzStore)
	var sampleID string
	for id := range fuzzStore {
		sampleID = id
		break
	}
	fuzzStoreMu.RUnlock()

	if count != 2 {
		t.Fatalf("expected 2 fuzzer results in store, got %d", count)
	}

	app := NewApp()
	detail := app.GetFuzzResponse(sampleID)
	if ok, _ := detail["ok"].(bool); !ok {
		t.Fatalf("expected GetFuzzResponse ok=true, got %#v", detail)
	}
}

func TestCACertPersistenceAndLogs(t *testing.T) {
	hub := setupTestEnv(t)

	pem1 := GetCACert()
	if !strings.Contains(pem1, "BEGIN CERTIFICATE") {
		t.Fatalf("expected PEM certificate, got %q", pem1)
	}

	if err := RegenerateCA(); err != nil {
		t.Fatalf("RegenerateCA failed: %v", err)
	}
	pem2 := GetCACert()
	if pem1 == pem2 {
		t.Fatalf("expected regenerated CA to differ from previous CA")
	}

	ClearLogs()
	lb := NewLogBroadcaster(hub)
	_, _ = lb.Write([]byte("line one\nline two\n"))
	logs := GetLogs()
	if len(logs) != 2 || logs[0] != "line one" || logs[1] != "line two" {
		t.Fatalf("unexpected log buffer contents: %#v", logs)
	}
}

func TestInterceptOffReleasesPending(t *testing.T) {
	hub := setupTestEnv(t)
	startControlLoop(hub)

	ch := make(chan InterceptSignal, 1)
	pendingMu.Lock()
	pendingRequests["uid-pending"] = ch
	pendingMu.Unlock()

	hub.ControlCommands <- &traffic.ControlSignal{Type: traffic.ControlSignal_INTERCEPT_OFF}

	select {
	case sig := <-ch:
		if sig.Action != "forward" {
			t.Fatalf("expected forward signal on INTERCEPT_OFF, got %+v", sig)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for pending intercept to release on INTERCEPT_OFF")
	}
}
