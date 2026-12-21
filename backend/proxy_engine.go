package backend

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"meowl/backend/traffic"

	"github.com/Knetic/govaluate"
	"github.com/elazarl/goproxy"
	"github.com/quic-go/quic-go/http3"
	"golang.org/x/net/http2"
	"google.golang.org/protobuf/proto"
)

var (
	proxyMu               sync.RWMutex
	proxy                 *goproxy.ProxyHttpServer
	interceptEnabled      bool
	requestBreakpoint     bool
	responseBreakpoint    bool
	interceptMu           sync.RWMutex
	pendingRequests       = make(map[string]chan InterceptSignal)
	pendingMu             sync.Mutex
	currentSrv            *http.Server
	currentHub            *Hub
	currentPort           = 8081
	currentAddr           = "127.0.0.1:8081"
	caCert                []byte
	caKey                 []byte
	caDir                 string
	caMu                  sync.RWMutex
	dnsCache              sync.Map
	interceptResponseNext = make(map[string]bool)
	interceptNextMu       sync.Mutex
	controlLoopMu         sync.Mutex
	controlLoopHub        *Hub
	telemetryLoopMu       sync.Mutex
	telemetryLoopHub      *Hub

	// Telemetry counters for live RPS & average latency
	telemetryReqs       int64
	telemetryLatencySum int64
	telemetryLatencyCnt int64
)

type dnsEntry struct {
	ips    []string
	expiry time.Time
}

// InterceptSignal carries the action (forward/drop) and optionally the edited raw request/response
type InterceptSignal struct {
	Action  string
	Payload string
}

func init() {
	if len(goproxy.GoproxyCa.Certificate) > 0 {
		caCert = goproxy.GoproxyCa.Certificate[0]
	}
}

// InitCA loads a persistent Meowl Root CA from dir, or generates and saves one if absent.
func InitCA(dir string) {
	caMu.Lock()
	caDir = dir
	caMu.Unlock()

	if dir != "" {
		_ = os.MkdirAll(dir, 0755)
		certPath := filepath.Join(dir, "meowl-ca.pem")
		keyPath := filepath.Join(dir, "meowl-ca-key.pem")

		if certPEM, err1 := os.ReadFile(certPath); err1 == nil {
			if keyPEM, err2 := os.ReadFile(keyPath); err2 == nil {
				if tlsCert, err3 := tls.X509KeyPair(certPEM, keyPEM); err3 == nil {
					if leaf, err4 := x509.ParseCertificate(tlsCert.Certificate[0]); err4 == nil {
						tlsCert.Leaf = leaf
					}
					applyCA(tlsCert, tlsCert.Certificate[0], keyPEM)
					log.Printf("[Proxy] Loaded persistent Root CA from %s", certPath)
					return
				}
			}
		}
	}

	if err := RegenerateCA(); err != nil {
		log.Printf("[Proxy] Failed to generate persistent Root CA, using default: %v", err)
	}
}

func applyCA(tlsCert tls.Certificate, derBytes []byte, keyPEM []byte) {
	caMu.Lock()
	caCert = derBytes
	caKey = keyPEM
	goproxy.GoproxyCa = tlsCert
	tlsCfg := goproxy.TLSConfigFromCA(&goproxy.GoproxyCa)
	goproxy.OkConnect = &goproxy.ConnectAction{
		Action:    goproxy.ConnectAccept,
		TLSConfig: tlsCfg,
	}
	goproxy.MitmConnect = &goproxy.ConnectAction{
		Action:    goproxy.ConnectMitm,
		TLSConfig: tlsCfg,
	}
	goproxy.HTTPMitmConnect = &goproxy.ConnectAction{
		Action:    goproxy.ConnectHTTPMitm,
		TLSConfig: tlsCfg,
	}
	goproxy.RejectConnect = &goproxy.ConnectAction{
		Action:    goproxy.ConnectReject,
		TLSConfig: tlsCfg,
	}
	caMu.Unlock()
}

// --- Rules Application ---

func matchPattern(text, pattern string) bool {
	if pattern == "" {
		return false
	}
	if pattern == ".*" {
		return true
	}
	isForcedRegex := strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") && len(pattern) > 2
	cleanPattern := pattern
	if isForcedRegex {
		cleanPattern = pattern[1 : len(pattern)-1]
	}

	re, err := regexp.Compile(cleanPattern)
	if err == nil {
		return re.MatchString(text)
	}
	if !isForcedRegex {
		return strings.Contains(strings.ToLower(text), strings.ToLower(pattern))
	}
	return false
}

func replacePattern(text, pattern, replacement string) string {
	isForcedRegex := strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") && len(pattern) > 2
	cleanPattern := pattern
	if isForcedRegex {
		cleanPattern = pattern[1 : len(pattern)-1]
	}

	re, err := regexp.Compile(cleanPattern)
	if err == nil {
		return re.ReplaceAllString(text, replacement)
	}
	if !isForcedRegex {
		return strings.ReplaceAll(text, pattern, replacement)
	}
	return text
}

func evaluateDSL(expression string, vars map[string]interface{}) bool {
	if expression == "" {
		return true
	}
	expr, err := govaluate.NewEvaluableExpression(expression)
	if err != nil {
		log.Printf("[DSL] Error parsing expression '%s': %v", expression, err)
		return false
	}
	result, err := expr.Evaluate(vars)
	if err != nil {
		log.Printf("[DSL] Error evaluating expression: %v", err)
		return false
	}
	if b, ok := result.(bool); ok {
		return b
	}
	return false
}

func replaceHeaderRule(headers http.Header, pattern, replacement string) bool {
	modified := false
	for k, values := range headers {
		for i, v := range values {
			fullLine := k + ": " + v
			if matchPattern(fullLine, pattern) {
				replaced := replacePattern(fullLine, pattern, replacement)
				if idx := strings.Index(replaced, ":"); idx > 0 {
					newKey := strings.TrimSpace(replaced[:idx])
					newVal := strings.TrimSpace(replaced[idx+1:])
					if strings.EqualFold(newKey, k) {
						headers[k][i] = newVal
					} else {
						headers.Del(k)
						headers.Add(newKey, newVal)
					}
				} else {
					headers[k][i] = replaced
				}
				modified = true
			} else if matchPattern(v, pattern) {
				headers[k][i] = replacePattern(v, pattern, replacement)
				modified = true
			}
		}
	}
	return modified
}

func matchHeaderRule(headers http.Header, pattern string) bool {
	for k, values := range headers {
		for _, v := range values {
			if matchPattern(k+": "+v, pattern) || matchPattern(v, pattern) {
				return true
			}
		}
	}
	return false
}

// applyRequestRules applies custom JS scripts and proxy rules.
// Returns (possibly modified body, shouldDrop).
func applyRequestRules(r *http.Request, body []byte, category string) ([]byte, bool) {
	// Execute Custom JavaScript Extensions FIRST
	scriptsMu.RLock()
	hasScripts := len(activeScripts) > 0
	scriptsMu.RUnlock()
	if hasScripts {
		rawReq := dumpRequest(r, body)
		modifiedRaw := RunScriptsOnRequest(rawReq)
		if modifiedRaw != rawReq {
			applyEditedRequest(r, modifiedRaw)
			if r.Body != nil {
				newBody, _ := io.ReadAll(r.Body)
				body = newBody
				r.Body = io.NopCloser(bytes.NewBuffer(body))
			}
		}
	}

	rules := GetRules()

	vars := map[string]interface{}{
		"method": r.Method,
		"url":    r.URL.String(),
		"host":   r.Host,
		"path":   r.URL.Path,
		"body":   string(body),
	}

	for _, rule := range rules {
		if !rule.Enabled || !strings.EqualFold(rule.Category, category) {
			continue
		}

		if rule.CelExpression != "" {
			if !evaluateDSL(rule.CelExpression, vars) {
				continue
			}
		}

		ruleType := strings.ToLower(rule.Type)
		ruleScope := strings.ToLower(rule.Scope)

		if ruleType == "drop" || ruleType == "filter" {
			matched := false
			switch ruleScope {
			case "url":
				matched = matchPattern(r.URL.String(), rule.Pattern)
			case "request_header":
				matched = matchHeaderRule(r.Header, rule.Pattern)
			case "request_body":
				matched = matchPattern(string(body), rule.Pattern)
			case "all":
				matched = matchPattern(r.URL.String(), rule.Pattern) || matchHeaderRule(r.Header, rule.Pattern) || matchPattern(string(body), rule.Pattern)
			}
			if matched {
				log.Printf("[Rules] Drop triggered for %s", r.URL.String())
				return body, true
			}
		}

		if ruleType == "delay" && rule.DelayMs > 0 {
			matched := false
			switch ruleScope {
			case "url":
				matched = matchPattern(r.URL.String(), rule.Pattern)
			case "request_header":
				matched = matchHeaderRule(r.Header, rule.Pattern)
			case "request_body":
				matched = matchPattern(string(body), rule.Pattern)
			case "all":
				matched = matchPattern(r.URL.String(), rule.Pattern) || matchPattern(string(body), rule.Pattern)
			}
			if matched {
				time.Sleep(time.Duration(rule.DelayMs) * time.Millisecond)
			}
		}

		if ruleType == "replace" || ruleType == "matchreplace" {
			switch ruleScope {
			case "url":
				u := r.URL.String()
				if matchPattern(u, rule.Pattern) {
					newU := replacePattern(u, rule.Pattern, rule.Replacement)
					if parsed, err := url.Parse(newU); err == nil {
						r.URL = parsed
						if parsed.Host != "" {
							r.Host = parsed.Host
						}
					}
				}
			case "request_header":
				replaceHeaderRule(r.Header, rule.Pattern, rule.Replacement)
			case "request_body":
				bodyStr := string(body)
				if matchPattern(bodyStr, rule.Pattern) {
					body = []byte(replacePattern(bodyStr, rule.Pattern, rule.Replacement))
				}
			case "all":
				if matchPattern(r.URL.String(), rule.Pattern) {
					newU := replacePattern(r.URL.String(), rule.Pattern, rule.Replacement)
					if parsed, err := url.Parse(newU); err == nil {
						r.URL = parsed
					}
				}
				replaceHeaderRule(r.Header, rule.Pattern, rule.Replacement)
				if matchPattern(string(body), rule.Pattern) {
					body = []byte(replacePattern(string(body), rule.Pattern, rule.Replacement))
				}
			}
		}
	}

	r.ContentLength = int64(len(body))
	if len(body) > 0 {
		r.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	}
	return body, false
}

// applyResponseRules applies custom JS scripts and proxy rules to responses.
// Returns (possibly modified body, shouldDrop).
func applyResponseRules(resp *http.Response, body []byte, category string) ([]byte, bool) {
	scriptsMu.RLock()
	hasScripts := len(activeScripts) > 0
	scriptsMu.RUnlock()
	if hasScripts {
		rawRes := dumpResponse(resp, body)
		modifiedRaw := RunScriptsOnResponse(rawRes)
		if modifiedRaw != rawRes {
			applyEditedResponse(resp, modifiedRaw)
			if resp.Body != nil {
				newBody, _ := io.ReadAll(resp.Body)
				body = newBody
				resp.Body = io.NopCloser(bytes.NewBuffer(body))
			}
		}
	}

	rules := GetRules()
	modified := false

	reqURL := ""
	reqHost := ""
	if resp.Request != nil {
		reqURL = resp.Request.URL.String()
		reqHost = resp.Request.Host
	}

	vars := map[string]interface{}{
		"status": resp.StatusCode,
		"url":    reqURL,
		"host":   reqHost,
		"body":   string(body),
		"mime":   resp.Header.Get("Content-Type"),
	}

	for _, rule := range rules {
		if !rule.Enabled || !strings.EqualFold(rule.Category, category) {
			continue
		}

		if rule.CelExpression != "" {
			if !evaluateDSL(rule.CelExpression, vars) {
				continue
			}
		}

		ruleType := strings.ToLower(rule.Type)
		ruleScope := strings.ToLower(rule.Scope)

		if ruleType == "drop" || ruleType == "filter" {
			matched := false
			switch ruleScope {
			case "response_header":
				matched = matchHeaderRule(resp.Header, rule.Pattern)
			case "response_body":
				matched = matchPattern(string(body), rule.Pattern)
			case "all":
				if resp.Request != nil {
					matched = matchPattern(resp.Request.URL.String(), rule.Pattern) || matchPattern(string(body), rule.Pattern)
				} else {
					matched = matchPattern(string(body), rule.Pattern)
				}
			}
			if matched {
				log.Printf("[Rules] Drop triggered for response from %s", reqURL)
				return body, true
			}
		}

		if ruleType == "delay" && rule.DelayMs > 0 {
			matched := false
			switch ruleScope {
			case "url":
				if resp.Request != nil {
					matched = matchPattern(resp.Request.URL.String(), rule.Pattern)
				}
			case "response_body":
				matched = matchPattern(string(body), rule.Pattern)
			case "all":
				if resp.Request != nil {
					matched = matchPattern(resp.Request.URL.String(), rule.Pattern) || matchPattern(string(body), rule.Pattern)
				} else {
					matched = matchPattern(string(body), rule.Pattern)
				}
			}
			if matched {
				time.Sleep(time.Duration(rule.DelayMs) * time.Millisecond)
			}
		}

		if ruleType == "replace" || ruleType == "matchreplace" {
			switch ruleScope {
			case "response_header":
				if replaceHeaderRule(resp.Header, rule.Pattern, rule.Replacement) {
					modified = true
				}
			case "response_body":
				bodyStr := string(body)
				if matchPattern(bodyStr, rule.Pattern) {
					body = []byte(replacePattern(bodyStr, rule.Pattern, rule.Replacement))
					modified = true
				}
			case "all":
				if replaceHeaderRule(resp.Header, rule.Pattern, rule.Replacement) {
					modified = true
				}
				if matchPattern(string(body), rule.Pattern) {
					body = []byte(replacePattern(string(body), rule.Pattern, rule.Replacement))
					modified = true
				}
			}
		}
	}
	if modified {
		resp.ContentLength = int64(len(body))
		resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	}
	return body, false
}

func isInScope(r *http.Request) bool {
	if r == nil || r.URL == nil {
		return true
	}
	rules := GetScopeRules()
	if len(rules) == 0 {
		return true
	}

	included := false
	hasIncludeRules := false

	host := r.URL.Host
	if host == "" {
		host = r.Host
	}

	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}

		if rule.Protocol != "Any" && !strings.EqualFold(rule.Protocol, r.URL.Scheme) {
			continue
		}

		hostMatched := matchPattern(host, rule.Host)
		pathMatched := matchPattern(r.URL.Path, rule.Path)

		if hostMatched && pathMatched {
			if strings.EqualFold(rule.Type, "exclude") {
				return false
			}
			if strings.EqualFold(rule.Type, "include") {
				included = true
			}
		}

		if strings.EqualFold(rule.Type, "include") {
			hasIncludeRules = true
		}
	}

	if !hasIncludeRules {
		return true
	}
	return included
}

func shouldIntercept(r *http.Request, body []byte, category string) bool {
	rules := GetRules()
	followProxy := GetSetting("follow_proxy_rules", "true") == "true"
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		if rule.Category == category || (followProxy && rule.Category == "proxy") {
			matched := false
			switch strings.ToLower(rule.Scope) {
			case "url":
				matched = matchPattern(r.URL.String(), rule.Pattern)
			case "request_header":
				matched = matchHeaderRule(r.Header, rule.Pattern)
			case "request_body":
				matched = matchPattern(string(body), rule.Pattern)
			case "all":
				matched = matchPattern(r.URL.String(), rule.Pattern) || matchPattern(string(body), rule.Pattern)
			}
			if matched {
				return true
			}
		}
	}
	return false
}

func shouldInterceptResponse(resp *http.Response, body []byte, category string) bool {
	rules := GetRules()
	followProxy := GetSetting("follow_proxy_rules", "true") == "true"
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		if rule.Category == category || (followProxy && rule.Category == "proxy") {
			matched := false
			switch strings.ToLower(rule.Scope) {
			case "response_header":
				matched = matchHeaderRule(resp.Header, rule.Pattern)
			case "response_body":
				matched = matchPattern(string(body), rule.Pattern)
			case "all":
				if resp.Request != nil {
					matched = matchPattern(resp.Request.URL.String(), rule.Pattern) || matchPattern(string(body), rule.Pattern)
				} else {
					matched = matchPattern(string(body), rule.Pattern)
				}
			}
			if matched {
				return true
			}
		}
	}
	return false
}

func StopGoProxy() {
	proxyMu.Lock()
	srv := currentSrv
	currentSrv = nil
	proxyMu.Unlock()

	if srv != nil {
		log.Println("[Proxy] Stopping current proxy listener...")
		_ = srv.Close()
	}
	// Release any pending intercepted requests so connections do not hang
	releaseAllPendingIntercepts()
}

func releaseAllPendingIntercepts() {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	for uid, ch := range pendingRequests {
		select {
		case ch <- InterceptSignal{Action: "forward"}:
		default:
		}
		delete(pendingRequests, uid)
		if currentHub != nil {
			select {
			case currentHub.Broadcast <- WSMessage{Type: "intercept_removed", Data: uid}:
			default:
			}
		}
	}
}

func GetCACert() string {
	caMu.RLock()
	defer caMu.RUnlock()
	if len(goproxy.GoproxyCa.Certificate) == 0 {
		return ""
	}
	certBlock := &pem.Block{
		Type:  "CERTIFICATE",
		Bytes: goproxy.GoproxyCa.Certificate[0],
	}
	return string(pem.EncodeToMemory(certBlock))
}

func GetProxySettings() (string, int) {
	proxyMu.RLock()
	defer proxyMu.RUnlock()
	return currentAddr, currentPort
}

func RegenerateCA() error {
	log.Println("[Proxy] Regenerating Root CA...")

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}

	serialNumberLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialNumberLimit)
	if err != nil {
		return err
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{"Meowl Project"},
			CommonName:   "Meowl Root CA",
		},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature | x509.KeyUsageCRLSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return err
	}

	pkcs8Key, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8Key})

	leaf, _ := x509.ParseCertificate(derBytes)
	tlsCert := tls.Certificate{
		Certificate: [][]byte{derBytes},
		PrivateKey:  priv,
		Leaf:        leaf,
	}

	applyCA(tlsCert, derBytes, keyPEM)

	caMu.RLock()
	dir := caDir
	caMu.RUnlock()
	if dir != "" {
		_ = os.MkdirAll(dir, 0755)
		_ = os.WriteFile(filepath.Join(dir, "meowl-ca.pem"), certPEM, 0644)
		_ = os.WriteFile(filepath.Join(dir, "meowl-ca-key.pem"), keyPEM, 0600)
	}

	log.Println("[Proxy] Root CA regenerated successfully.")
	return nil
}

func SetBreakpoints(request bool, response bool) {
	interceptMu.Lock()
	requestBreakpoint = request
	responseBreakpoint = response
	interceptMu.Unlock()
}

func GetInterceptState() (bool, bool, bool) {
	interceptMu.RLock()
	defer interceptMu.RUnlock()
	return interceptEnabled, requestBreakpoint, responseBreakpoint
}

func getIPCached(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if val, ok := dnsCache.Load(host); ok {
		entry := val.(dnsEntry)
		if time.Now().Before(entry.expiry) && len(entry.ips) > 0 {
			return entry.ips[0]
		}
	}
	ips, err := net.LookupIP(host)
	if err == nil && len(ips) > 0 {
		ip := ips[0].String()
		dnsCache.Store(host, dnsEntry{ips: []string{ip}, expiry: time.Now().Add(5 * time.Minute)})
		return ip
	}
	return host
}

func buildUpstreamTLSConfig() *tls.Config {
	verifyTLS := GetSetting("verify_upstream_tls", "false") == "true"
	minTLS12 := GetSetting("min_tls_12", "true") == "true"

	cfg := &tls.Config{
		InsecureSkipVerify: !verifyTLS,
	}
	if minTLS12 {
		cfg.MinVersion = tls.VersionTLS12
	}
	return cfg
}

func startControlLoop(hub *Hub) {
	controlLoopMu.Lock()
	if controlLoopHub == hub {
		controlLoopMu.Unlock()
		return
	}
	controlLoopHub = hub
	controlLoopMu.Unlock()

	go func() {
		for cmd := range hub.ControlCommands {
			switch cmd.Type {
			case traffic.ControlSignal_INTERCEPT_ON:
				interceptMu.Lock()
				interceptEnabled = true
				interceptMu.Unlock()
				hub.Broadcast <- WSMessage{Type: "intercept_state", Data: map[string]interface{}{"enabled": true}}
			case traffic.ControlSignal_INTERCEPT_OFF:
				interceptMu.Lock()
				interceptEnabled = false
				interceptMu.Unlock()
				releaseAllPendingIntercepts()
				hub.Broadcast <- WSMessage{Type: "intercept_state", Data: map[string]interface{}{"enabled": false}}
			case traffic.ControlSignal_RELEASE_REQUEST:
				pendingMu.Lock()
				if ch, ok := pendingRequests[cmd.TargetUid]; ok {
					ch <- InterceptSignal{Action: "forward", Payload: cmd.Payload}
					delete(pendingRequests, cmd.TargetUid)
					hub.Broadcast <- WSMessage{Type: "intercept_removed", Data: cmd.TargetUid}
				}
				pendingMu.Unlock()
			case traffic.ControlSignal_DROP_REQUEST:
				pendingMu.Lock()
				if ch, ok := pendingRequests[cmd.TargetUid]; ok {
					ch <- InterceptSignal{Action: "drop"}
					delete(pendingRequests, cmd.TargetUid)
					DeleteIntercept(cmd.TargetUid)
					hub.Broadcast <- WSMessage{Type: "intercept_removed", Data: cmd.TargetUid}
				}
				pendingMu.Unlock()
			case traffic.ControlSignal_RELEASE_AND_INTERCEPT_RESPONSE:
				pendingMu.Lock()
				if ch, ok := pendingRequests[cmd.TargetUid]; ok {
					interceptNextMu.Lock()
					interceptResponseNext[cmd.TargetUid] = true
					interceptNextMu.Unlock()
					ch <- InterceptSignal{Action: "forward", Payload: cmd.Payload}
					delete(pendingRequests, cmd.TargetUid)
					hub.Broadcast <- WSMessage{Type: "intercept_removed", Data: cmd.TargetUid}
				}
				pendingMu.Unlock()
			}
		}
	}()
}

func startTelemetryLoop(hub *Hub) {
	telemetryLoopMu.Lock()
	if telemetryLoopHub == hub {
		telemetryLoopMu.Unlock()
		return
	}
	telemetryLoopHub = hub
	telemetryLoopMu.Unlock()

	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			rps := atomic.SwapInt64(&telemetryReqs, 0)
			latSum := atomic.SwapInt64(&telemetryLatencySum, 0)
			latCnt := atomic.SwapInt64(&telemetryLatencyCnt, 0)
			avgLat := int64(0)
			if latCnt > 0 {
				avgLat = latSum / latCnt
			}
			select {
			case hub.Broadcast <- WSMessage{
				Type: "telemetry",
				Data: map[string]interface{}{
					"rps":     rps,
					"latency": avgLat,
				},
			}:
			default:
			}
		}
	}()
}

func StartGoProxy(hub *Hub, port int) error {
	if port <= 0 || port > 65535 {
		port = 8081
	}

	// Ensure any previous proxy server is stopped cleanly before binding
	StopGoProxy()

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	log.Printf("[Proxy] Starting Go-based Proxy Engine on %s", addr)

	LoadProxyPool()
	dynamicProxyFunc := GetProxyFunc()
	customResolver := GetCustomResolver()
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	if customResolver != nil {
		dialer.Resolver = customResolver
	}

	tlsCfg := buildUpstreamTLSConfig()
	tr := &http.Transport{
		Proxy:                 dynamicProxyFunc,
		DialContext:           dialer.DialContext,
		TLSClientConfig:       tlsCfg,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	_ = http2.ConfigureTransport(tr)

	newProxy := goproxy.NewProxyHttpServer()
	newProxy.Verbose = false
	newProxy.Tr = tr

	h3tr := &http3.Transport{TLSClientConfig: tlsCfg}

	if hub != nil {
		startControlLoop(hub)
		startTelemetryLoop(hub)
	}

	newProxy.OnRequest().HandleConnect(goproxy.AlwaysMitm)

	newProxy.OnRequest().DoFunc(func(r *http.Request, ctx *goproxy.ProxyCtx) (*http.Request, *http.Response) {
		if r.Method == http.MethodConnect {
			return r, nil
		}

		atomic.AddInt64(&telemetryReqs, 1)

		uid := fmt.Sprintf("%p_%d", r, time.Now().UnixNano())
		forceH3 := GetSetting("force_http3_upstream", "false") == "true"
		if r.URL.Scheme == "https" && forceH3 {
			ctx.RoundTripper = goproxy.RoundTripperFunc(func(req *http.Request, ctx *goproxy.ProxyCtx) (*http.Response, error) {
				return h3tr.RoundTrip(req)
			})
		}

		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewBuffer(body))
		}

		now := time.Now()
		event := &traffic.TrafficEvent{
			Uid:        uid,
			Method:     r.Method,
			Host:       r.Host,
			Path:       r.URL.Path,
			Query:      r.URL.RawQuery,
			Tls:        r.URL.Scheme == "https" || r.TLS != nil,
			Protocol:   r.Proto,
			Time:       now.Format("15:04:05"),
			StartTime:  now.Format(time.RFC3339Nano),
			RequestRaw: dumpRequest(r, body),
			SourceIp:   r.RemoteAddr,
			Source:     "Browser",
			Extension:  path.Ext(r.URL.Path),
		}

		if host, p, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			event.SourceIp = host
			fmt.Sscanf(p, "%d", &event.Lport)
		}
		if _, p, err := net.SplitHostPort(r.Host); err == nil {
			fmt.Sscanf(p, "%d", &event.Rport)
		} else {
			if event.Tls {
				event.Rport = 443
			} else {
				event.Rport = 80
			}
		}

		var reqHeaderBuf strings.Builder
		for k, vv := range r.Header {
			for _, v := range vv {
				reqHeaderBuf.WriteString(k)
				reqHeaderBuf.WriteString(": ")
				reqHeaderBuf.WriteString(v)
				reqHeaderBuf.WriteByte('\n')
			}
		}
		reqLine := fmt.Sprintf("%s %s %s\n", r.Method, r.URL.RequestURI(), r.Proto)
		event.ReqHeadersSize = int64(reqHeaderBuf.Len() + len(reqLine))
		event.PayloadRequestSize = int64(len(body))
		event.RequestSize = event.ReqHeadersSize + event.PayloadRequestSize
		event.HeadersSize = event.ReqHeadersSize
		event.UrlLength = int64(len(r.URL.String()))
		event.Length = event.UrlLength
		if r.Header.Get("Cookie") != "" {
			event.HasCookie = true
		}

		idMu.Lock()
		globalID++
		assignedID := globalID
		idMu.Unlock()
		event.Id = uint32(assignedID)
		ctx.UserData = event

		var drop bool
		body, drop = applyRequestRules(r, body, "proxy")
		if drop {
			return r, goproxy.NewResponse(r, goproxy.ContentTypeText, http.StatusForbidden, "Request dropped by Meowl Proxy Rule")
		}
		r.Body = io.NopCloser(bytes.NewBuffer(body))
		event.RequestRaw = dumpRequest(r, body)
		event.PayloadRequestSize = int64(len(body))
		event.RequestSize = event.ReqHeadersSize + event.PayloadRequestSize

		interceptMu.RLock()
		doIntercept := interceptEnabled && (requestBreakpoint || shouldIntercept(r, body, "intercept"))
		interceptMu.RUnlock()
		inScope := isInScope(r)

		if doIntercept {
			event.Source = "intercept"
			dbEvent := TrafficEventFromProto(event)
			InsertIntercept(&dbEvent)
			if hub != nil {
				batch := &traffic.WSBatch{Events: []*traffic.TrafficEvent{event}}
				if data, err := proto.Marshal(batch); err == nil {
					hub.Broadcast <- WSMessage{Type: "new_traffic_bin", BinaryData: data}
				}
			}

			signalChan := make(chan InterceptSignal, 1)
			pendingMu.Lock()
			pendingRequests[uid] = signalChan
			pendingMu.Unlock()
			signal := <-signalChan
			if signal.Action == "drop" {
				return r, goproxy.NewResponse(r, goproxy.ContentTypeText, http.StatusForbidden, "Request dropped by Meowl Interceptor")
			}
			if signal.Payload != "" {
				applyEditedRequest(r, signal.Payload)
				event.RequestRaw = signal.Payload
				if r.Body != nil {
					editedBody, _ := io.ReadAll(r.Body)
					r.Body = io.NopCloser(bytes.NewBuffer(editedBody))
					event.PayloadRequestSize = int64(len(editedBody))
					event.RequestSize = int64(len(signal.Payload))
				}
				UpdateInterceptRequest(event.Uid, event.RequestRaw, event.PayloadRequestSize, event.RequestSize)
			}
		} else if inScope && hub != nil {
			batch := &traffic.WSBatch{Events: []*traffic.TrafficEvent{event}}
			if data, err := proto.Marshal(batch); err == nil {
				hub.Broadcast <- WSMessage{Type: "new_traffic_bin", BinaryData: data}
			}
		}

		return r, nil
	})

	newProxy.OnResponse().DoFunc(func(resp *http.Response, ctx *goproxy.ProxyCtx) *http.Response {
		if resp == nil {
			return nil
		}
		event, ok := ctx.UserData.(*traffic.TrafficEvent)
		if !ok {
			return resp
		}

		event.StatusCode = int32(resp.StatusCode)
		fullMime := resp.Header.Get("Content-Type")
		if idx := strings.Index(fullMime, ";"); idx != -1 {
			event.MimeType = strings.TrimSpace(fullMime[:idx])
		} else {
			event.MimeType = fullMime
		}

		if event.StartTime != "" {
			if st, err := time.Parse(time.RFC3339Nano, event.StartTime); err == nil {
				lat := time.Since(st).Milliseconds()
				event.Latency = int32(lat)
				atomic.AddInt64(&telemetryLatencySum, lat)
				atomic.AddInt64(&telemetryLatencyCnt, 1)
			}
		}
		event.EndTime = time.Now().Format(time.RFC3339)
		if resp.Header.Get("Set-Cookie") != "" {
			event.HasCookie = true
			event.SetCookies = int32(len(resp.Header["Set-Cookie"]))
		}

		if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
			event.TlsIssuer = resp.TLS.PeerCertificates[0].Issuer.CommonName
		}

		var body []byte
		if resp.Body != nil {
			body, _ = io.ReadAll(resp.Body)
			var drop bool
			body, drop = applyResponseRules(resp, body, "proxy")
			if drop {
				return goproxy.NewResponse(resp.Request, goproxy.ContentTypeText, http.StatusForbidden, "Response dropped by Meowl Proxy Rule")
			}
			resp.Body = io.NopCloser(bytes.NewBuffer(body))
		}

		var resHeaderBuf strings.Builder
		for k, vv := range resp.Header {
			for _, v := range vv {
				resHeaderBuf.WriteString(k)
				resHeaderBuf.WriteString(": ")
				resHeaderBuf.WriteString(v)
				resHeaderBuf.WriteByte('\n')
			}
		}
		resLine := fmt.Sprintf("%s %d %s\n", resp.Proto, resp.StatusCode, http.StatusText(resp.StatusCode))
		event.ResHeadersSize = int64(resHeaderBuf.Len() + len(resLine))
		event.HeadersSize = event.ReqHeadersSize + event.ResHeadersSize
		event.PayloadResponseSize = int64(len(body))
		event.Size = event.ResHeadersSize + event.PayloadResponseSize
		event.ResponseRaw = dumpResponse(resp, body)

		if resp.Request != nil {
			event.ServerIp = getIPCached(resp.Request.Host)
		}
		if strings.Contains(strings.ToLower(event.MimeType), "html") {
			event.Title = extractTitle(body)
		}

		interceptNextMu.Lock()
		perRequestIntercept := interceptResponseNext[event.Uid]
		delete(interceptResponseNext, event.Uid)
		interceptNextMu.Unlock()

		interceptMu.RLock()
		wasIntercepted := event.Source == "intercept"
		doIntercept := (interceptEnabled && (responseBreakpoint || shouldInterceptResponse(resp, body, "intercept"))) || perRequestIntercept
		interceptMu.RUnlock()

		if doIntercept {
			event.Source = "intercept"
			if !wasIntercepted {
				dbEvent := TrafficEventFromProto(event)
				InsertIntercept(&dbEvent)
			}
			UpdateInterceptWithResponse(event.Uid, int(event.StatusCode), event.ResponseRaw, event.EndTime, int(event.Latency), event.TlsIssuer)
			if hub != nil {
				batch := &traffic.WSBatch{Events: []*traffic.TrafficEvent{event}}
				if data, err := proto.Marshal(batch); err == nil {
					hub.Broadcast <- WSMessage{Type: "new_traffic_bin", BinaryData: data}
				}
			}

			signalChan := make(chan InterceptSignal, 1)
			pendingMu.Lock()
			pendingRequests[event.Uid] = signalChan
			pendingMu.Unlock()
			signal := <-signalChan
			if signal.Action == "drop" {
				return goproxy.NewResponse(ctx.Req, goproxy.ContentTypeText, http.StatusForbidden, "Response dropped by Meowl Interceptor")
			}
			if signal.Payload != "" {
				applyEditedResponse(resp, signal.Payload)
				body, _ = io.ReadAll(resp.Body)
				resp.Body = io.NopCloser(bytes.NewBuffer(body))
				event.ResponseRaw = signal.Payload
				event.StatusCode = int32(resp.StatusCode)
				event.PayloadResponseSize = int64(len(body))
				event.Size = event.ResHeadersSize + event.PayloadResponseSize
			}
		}

		if !isInScope(ctx.Req) {
			return resp
		}

		// Completed event is promoted to History (no longer pending intercept)
		if event.Source == "intercept" {
			event.Source = "Browser"
		}
		dbEvent := TrafficEventFromProto(event)
		if !MoveInterceptToHistory(event.Uid, int(event.StatusCode), event.ResponseRaw, event.RequestRaw, event.EndTime, int(event.Latency), event.TlsIssuer) {
			InsertRequest(&dbEvent)
		}

		PassivelyScanTraffic(event)

		if hub != nil {
			batch := &traffic.WSBatch{Events: []*traffic.TrafficEvent{event}}
			if data, err := proto.Marshal(batch); err == nil {
				hub.Broadcast <- WSMessage{Type: "new_traffic_bin", BinaryData: data}
			}
		}
		return resp
	})

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("[Proxy] Failed to listen on %s: %v", addr, err)
		return err
	}

	srv := &http.Server{Addr: addr, Handler: newProxy}
	proxyMu.Lock()
	proxy = newProxy
	currentHub = hub
	currentPort = port
	currentAddr = addr
	currentSrv = srv
	proxyMu.Unlock()

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[Proxy] Server stopped with error: %v", err)
		}
	}()
	log.Printf("[Proxy] Listening on %s", addr)
	return nil
}

func splitRawHTTP(raw string) (string, string) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	parts := strings.SplitN(normalized, "\n\n", 2)
	headerBlock := parts[0]
	body := ""
	if len(parts) > 1 {
		body = parts[1]
	}
	return headerBlock, body
}

func applyEditedRequest(r *http.Request, raw string) {
	headerBlock, newBody := splitRawHTTP(raw)
	lines := strings.Split(headerBlock, "\n")
	if len(lines) == 0 {
		return
	}
	reqParts := strings.SplitN(strings.TrimSpace(lines[0]), " ", 3)
	if len(reqParts) >= 2 {
		r.Method = reqParts[0]
		if p, err := url.Parse(reqParts[1]); err == nil {
			// Preserve existing scheme/host when edited request uses relative path
			if p.Scheme == "" && r.URL != nil {
				p.Scheme = r.URL.Scheme
			}
			if p.Host == "" && r.URL != nil {
				p.Host = r.URL.Host
			}
			r.URL = p
			if p.Host != "" {
				r.Host = p.Host
			}
		}
	}
	r.Header = make(http.Header)
	for _, line := range lines[1:] {
		if cIdx := strings.Index(line, ":"); cIdx > 0 {
			k, v := strings.TrimSpace(line[:cIdx]), strings.TrimSpace(line[cIdx+1:])
			r.Header.Add(k, v)
			if strings.EqualFold(k, "Host") {
				r.Host = v
				if r.URL != nil {
					r.URL.Host = v
				}
			}
		}
	}
	bodyBytes := []byte(newBody)
	r.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
	r.ContentLength = int64(len(bodyBytes))
	if len(bodyBytes) > 0 {
		r.Header.Set("Content-Length", fmt.Sprintf("%d", len(bodyBytes)))
	}
}

func applyEditedResponse(resp *http.Response, raw string) {
	headerBlock, newBody := splitRawHTTP(raw)
	lines := strings.Split(headerBlock, "\n")
	if len(lines) == 0 {
		return
	}
	stParts := strings.SplitN(strings.TrimSpace(lines[0]), " ", 3)
	if len(stParts) >= 2 {
		fmt.Sscanf(stParts[1], "%d", &resp.StatusCode)
		if len(stParts) >= 3 {
			resp.Status = fmt.Sprintf("%d %s", resp.StatusCode, stParts[2])
		} else {
			resp.Status = fmt.Sprintf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		}
	}
	resp.Header = make(http.Header)
	for _, line := range lines[1:] {
		if cIdx := strings.Index(line, ":"); cIdx > 0 {
			resp.Header.Add(strings.TrimSpace(line[:cIdx]), strings.TrimSpace(line[cIdx+1:]))
		}
	}
	bodyBytes := []byte(newBody)
	resp.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
	resp.ContentLength = int64(len(bodyBytes))
	resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(bodyBytes)))
}

func ResendRequest(rawReq string, targetHost string, useTLS bool) (string, error) {
	headerBlock, bodyStr := splitRawHTTP(rawReq)
	lines := strings.Split(headerBlock, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return "", fmt.Errorf("empty request")
	}
	reqParts := strings.SplitN(strings.TrimSpace(lines[0]), " ", 3)
	method, reqPath := "GET", "/"
	if len(reqParts) >= 1 && reqParts[0] != "" {
		method = reqParts[0]
	}
	if len(reqParts) >= 2 && reqParts[1] != "" {
		reqPath = reqParts[1]
	}
	if targetHost == "" {
		for _, l := range lines[1:] {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(l)), "host:") {
				targetHost = strings.TrimSpace(l[strings.Index(l, ":")+1:])
				break
			}
		}
	}
	scheme := "http"
	if useTLS || strings.HasSuffix(targetHost, ":443") {
		scheme = "https"
	}
	fullURL := reqPath
	if !strings.HasPrefix(reqPath, "http://") && !strings.HasPrefix(reqPath, "https://") {
		if !strings.HasPrefix(reqPath, "/") {
			reqPath = "/" + reqPath
		}
		fullURL = fmt.Sprintf("%s://%s%s", scheme, targetHost, reqPath)
	}
	req, err := http.NewRequest(method, fullURL, strings.NewReader(bodyStr))
	if err != nil {
		return "", err
	}
	for _, l := range lines[1:] {
		if cIdx := strings.Index(l, ":"); cIdx > 0 {
			k := strings.TrimSpace(l[:cIdx])
			v := strings.TrimSpace(l[cIdx+1:])
			if strings.EqualFold(k, "Host") {
				req.Host = v
				continue
			}
			if strings.EqualFold(k, "Content-Length") {
				continue
			}
			req.Header.Add(k, v)
		}
	}
	tr := &http.Transport{
		TLSClientConfig: buildUpstreamTLSConfig(),
		Proxy:           GetProxyFunc(),
	}
	client := &http.Client{
		Timeout:   30 * time.Second,
		Transport: tr,
	}
	startTime := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	latency := int(time.Since(startTime).Milliseconds())
	respBody, _ := io.ReadAll(resp.Body)
	responseRaw := dumpResponse(resp, respBody)

	uid := fmt.Sprintf("rep-%d", time.Now().UnixNano())
	dbEvent := TrafficEvent{
		UID:                 uid,
		Method:              method,
		Host:                req.URL.Host,
		Path:                req.URL.Path,
		Query:               req.URL.RawQuery,
		StatusCode:          resp.StatusCode,
		MimeType:            resp.Header.Get("Content-Type"),
		Size:                int64(len(responseRaw)),
		RequestSize:         int64(len(rawReq)),
		PayloadRequestSize:  int64(len(bodyStr)),
		PayloadResponseSize: int64(len(respBody)),
		Protocol:            resp.Proto,
		TLS:                 req.URL.Scheme == "https",
		ServerIP:            getIPCached(req.URL.Host),
		SourceIP:            "127.0.0.1",
		RequestRaw:          rawReq,
		ResponseRaw:         responseRaw,
		Latency:             latency,
		Source:              "repeater",
		Time:                startTime.Format("15:04:05"),
		StartTime:           startTime.Format(time.RFC3339),
		EndTime:             time.Now().Format(time.RFC3339),
		UrlLength:           int64(len(fullURL)),
		Length:              int64(len(fullURL)),
	}
	InsertRequest(&dbEvent)

	proxyMu.RLock()
	hub := currentHub
	proxyMu.RUnlock()

	if hub != nil {
		protoEvent := &traffic.TrafficEvent{
			Uid:                 uid,
			Id:                  uint32(dbEvent.ID),
			Method:              method,
			Host:                dbEvent.Host,
			Path:                dbEvent.Path,
			Query:               dbEvent.Query,
			StatusCode:          int32(resp.StatusCode),
			MimeType:            dbEvent.MimeType,
			Size:                dbEvent.Size,
			RequestSize:         dbEvent.RequestSize,
			PayloadRequestSize:  dbEvent.PayloadRequestSize,
			PayloadResponseSize: dbEvent.PayloadResponseSize,
			Protocol:            resp.Proto,
			Tls:                 dbEvent.TLS,
			ServerIp:            dbEvent.ServerIP,
			SourceIp:            dbEvent.SourceIP,
			RequestRaw:          rawReq,
			ResponseRaw:         responseRaw,
			Latency:             int32(latency),
			Source:              "repeater",
			Time:                dbEvent.Time,
			StartTime:           dbEvent.StartTime,
			EndTime:             dbEvent.EndTime,
		}
		batch := &traffic.WSBatch{Events: []*traffic.TrafficEvent{protoEvent}}
		if data, err := proto.Marshal(batch); err == nil {
			hub.Broadcast <- WSMessage{Type: "new_traffic_bin", BinaryData: data}
		}
	}
	return responseRaw, nil
}

func dumpRequest(r *http.Request, body []byte) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s %s %s\n", r.Method, r.URL.RequestURI(), r.Proto))
	if r.Host != "" && r.Header.Get("Host") == "" {
		sb.WriteString(fmt.Sprintf("Host: %s\n", r.Host))
	}
	for k, vv := range r.Header {
		for _, v := range vv {
			sb.WriteString(fmt.Sprintf("%s: %s\n", k, v))
		}
	}
	sb.WriteByte('\n')
	sb.Write(body)
	return sb.String()
}

func dumpResponse(resp *http.Response, body []byte) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s %d %s\n", resp.Proto, resp.StatusCode, http.StatusText(resp.StatusCode)))
	for k, vv := range resp.Header {
		for _, v := range vv {
			sb.WriteString(fmt.Sprintf("%s: %s\n", k, v))
		}
	}
	sb.WriteByte('\n')
	sb.Write(body)
	return sb.String()
}

var titleRegex = regexp.MustCompile("(?is)<title[^>]*>(.*?)</title>")

func extractTitle(body []byte) string {
	matches := titleRegex.FindSubmatch(body)
	if len(matches) > 1 {
		return strings.TrimSpace(string(matches[1]))
	}
	return ""
}

func TrafficEventFromProto(e *traffic.TrafficEvent) TrafficEvent {
	return TrafficEvent{
		UID:                 e.Uid,
		ID:                  int(e.Id),
		Method:              e.Method,
		Host:                e.Host,
		Path:                e.Path,
		Query:               e.Query,
		StatusCode:          int(e.StatusCode),
		MimeType:            e.MimeType,
		Size:                e.Size,
		RequestSize:         e.RequestSize,
		Protocol:            e.Protocol,
		TLS:                 e.Tls,
		TLSIssuer:           e.TlsIssuer,
		ServerIP:            e.ServerIp,
		SourceIP:            e.SourceIp,
		RequestRaw:          e.RequestRaw,
		ResponseRaw:         e.ResponseRaw,
		Extension:           e.Extension,
		Latency:             int(e.Latency),
		Source:              e.Source,
		Time:                e.Time,
		StartTime:           e.StartTime,
		EndTime:             e.EndTime,
		RPort:               int(e.Rport),
		LPort:               int(e.Lport),
		HasCookie:           e.HasCookie,
		SetCookies:          int(e.SetCookies),
		Title:               e.Title,
		Length:              e.Length,
		PayloadRequestSize:  e.PayloadRequestSize,
		PayloadResponseSize: e.PayloadResponseSize,
		HeadersSize:         e.HeadersSize,
		RequestHeadersSize:  e.ReqHeadersSize,
		ResponseHeadersSize: e.ResHeadersSize,
		UrlLength:           e.UrlLength,
	}
}

func IsProxyRunning() bool {
	proxyMu.RLock()
	defer proxyMu.RUnlock()
	return currentSrv != nil
}
