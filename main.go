package main

import (
	"embed"
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"meowl/backend"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

var wshub *backend.Hub

func resolveDataDir() string {
	// In dev mode (running from repository root), keep using ./backend for backwards compatibility.
	if info, err := os.Stat("backend"); err == nil && info.IsDir() {
		return "backend"
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		dir := filepath.Join(cfgDir, "meowl")
		_ = os.MkdirAll(dir, 0755)
		return dir
	}
	return "."
}

func startInternalAPIServer(app *backend.App, hub *backend.Hub) {
	mux := http.NewServeMux()
	handler := corsMiddleware(mux)

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		backend.ServeWs(hub, w, r)
	})

	mux.HandleFunc("/api/history", func(w http.ResponseWriter, r *http.Request) {
		history := backend.GetHistory()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(history)
	})

	mux.HandleFunc("/api/intercepts", func(w http.ResponseWriter, r *http.Request) {
		intercepts := backend.GetIntercepts()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(intercepts)
	})

	mux.HandleFunc("/api/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		backend.ClearHistory()
		hub.Broadcast <- backend.WSMessage{Type: "history_cleared", Data: nil}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true}`))
	})

	mux.HandleFunc("/api/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			UIDs []string `json:"uids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.UIDs) == 0 {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		backend.DeleteRequests(req.UIDs)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true}`))
	})

	mux.HandleFunc("/api/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var events []backend.TrafficEvent
		if err := json.NewDecoder(r.Body).Decode(&events); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		for i := range events {
			backend.InsertRequest(&events[i])
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "imported": len(events)})
	})

	mux.HandleFunc("/api/rules", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			rules := backend.GetRules()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(rules)
			return
		}
		if r.Method == http.MethodPost {
			var rules []backend.Rule
			if err := json.NewDecoder(r.Body).Decode(&rules); err != nil {
				http.Error(w, "Invalid request", http.StatusBadRequest)
				return
			}
			if err := backend.SaveRules(rules); err != nil {
				http.Error(w, "Failed to save rules", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true}`))
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	})

	mux.HandleFunc("/api/scope", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(backend.GetScopeRules())
			return
		}
		if r.Method == http.MethodPost {
			var rules []backend.ScopeRule
			if err := json.NewDecoder(r.Body).Decode(&rules); err != nil {
				http.Error(w, "Invalid request", http.StatusBadRequest)
				return
			}
			if err := backend.SaveScopeRules(rules); err != nil {
				http.Error(w, "Failed to save scope rules", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok": true}`))
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	})

	mux.HandleFunc("/api/scripts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(app.GetCustomScripts())
			return
		}
		if r.Method == http.MethodPost {
			var scripts []backend.CustomScript
			if err := json.NewDecoder(r.Body).Decode(&scripts); err != nil {
				http.Error(w, "Invalid request", http.StatusBadRequest)
				return
			}
			if err := app.SaveCustomScripts(scripts); err != nil {
				http.Error(w, "Failed to save scripts", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok": true}`))
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	})

	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			key := r.URL.Query().Get("key")
			def := r.URL.Query().Get("default")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"value": backend.GetSetting(key, def)})
			return
		}
		if r.Method == http.MethodPost {
			var req struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Key == "" {
				http.Error(w, "Invalid request", http.StatusBadRequest)
				return
			}
			if err := backend.SetSetting(req.Key, req.Value); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok": true}`))
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	})

	mux.HandleFunc("/api/logs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			backend.ClearLogs()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok": true}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(backend.GetLogs())
	})

	mux.HandleFunc("/api/titus", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(backend.GetTitusAlerts())
	})

	mux.HandleFunc("/api/proxy/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(app.GetProxySettings())
	})

	mux.HandleFunc("/api/proxy/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ok := app.StartProxy()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": ok, "running": ok})
	})

	mux.HandleFunc("/api/proxy/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		app.StopProxy()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true, "running": app.IsProxyRunning()})
	})

	mux.HandleFunc("/api/proxy/port", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Port int `json:"port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		ok := app.SetProxySettings(req.Port)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": ok})
	})

	mux.HandleFunc("/api/resend", backend.HandleResend)
	mux.HandleFunc("/api/wappalyzer", backend.HandleWappalyzer)

	mux.HandleFunc("/api/cert", func(w http.ResponseWriter, r *http.Request) {
		certData := backend.GetCACert()
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", `attachment; filename="meowl-ca.pem"`)
		_, _ = w.Write([]byte(certData))
	})

	mux.HandleFunc("/api/ca/regenerate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		res := app.RegenerateCA()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"result": res})
	})

	mux.HandleFunc("/api/restart-proxy", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		app.RestartProxy()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true}`))
	})

	log.Println("Internal API & WS started on 127.0.0.1:8000")
	if err := http.ListenAndServe("127.0.0.1:8000", handler); err != nil {
		log.Printf("Internal API server stopped: %v", err)
	}
}

func main() {
	headless := flag.Bool("headless", false, "Run proxy and API server without opening desktop GUI window")
	flag.Parse()

	dataDir := resolveDataDir()

	// Initialize WebSocket Hub first so log broadcaster can push live logs
	wshub = backend.NewHub()
	go wshub.Run()

	// Tee logs to debug file + live WebSocket log ring buffer
	logPath := filepath.Join(dataDir, "backend_debug.log")
	logBroadcaster := backend.NewLogBroadcaster(wshub)
	if logFile, logErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); logErr == nil {
		log.SetOutput(io.MultiWriter(logFile, logBroadcaster))
	} else {
		log.SetOutput(io.MultiWriter(os.Stderr, logBroadcaster))
	}

	// Initialize SQLite database
	backend.InitDB(filepath.Join(dataDir, "history.db"))

	// Load persistent Root CA and custom JS extensions
	backend.InitCA(dataDir)
	backend.LoadCustomScripts()

	// Load configured proxy port (default 8081)
	port := 8081
	if p, err := strconv.Atoi(backend.GetSetting("proxy_port", "8081")); err == nil && p >= 1 && p <= 65535 {
		port = p
	}

	// Start Go-based Proxy Engine
	if err := backend.StartGoProxy(wshub, port); err != nil {
		log.Printf("[Proxy] Initial startup on port %d failed: %v", port, err)
	}

	app := backend.NewApp()

	// HTTP API & WebSockets offloaded to background goroutine
	go startInternalAPIServer(app, wshub)

	if *headless {
		backend.InitTitus(nil)
		log.Printf("[Meowl] Running in headless mode (Proxy: 127.0.0.1:%d, API: 127.0.0.1:8000)", port)
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		backend.StopGoProxy()
		backend.CloseDB()
		return
	}

	err := wails.Run(&options.App{
		Title:            "Meowl",
		Width:            1400,
		Height:           900,
		Frameless:        true,
		WindowStartState: options.Maximised,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 17, G: 17, B: 19, A: 255},
		OnStartup:        app.Startup,
		OnShutdown:       app.Shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent:              false,
			WindowIsTranslucent:               false,
			DisableWindowIcon:                 false,
			DisableFramelessWindowDecorations: false,
		},
	})

	if err != nil {
		log.Fatal("Error starting Wails:", err.Error())
	}
}

// corsMiddleware adds basic CORS headers for Vite local dev
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, DELETE")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}
