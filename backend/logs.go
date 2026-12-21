package backend

import (
	"bytes"
	"strings"
	"sync"
)

const maxLogEntries = 500

var (
	logMu      sync.RWMutex
	logEntries = make([]string, 0, maxLogEntries)
	logHub     *Hub
)

// LogBroadcaster implements io.Writer to capture Go log output, store it in a ring buffer,
// and push lines to connected WebSocket clients in real time.
type LogBroadcaster struct {
	hub *Hub
}

func NewLogBroadcaster(hub *Hub) *LogBroadcaster {
	logMu.Lock()
	logHub = hub
	logMu.Unlock()
	return &LogBroadcaster{hub: hub}
}

func (lb *LogBroadcaster) Write(p []byte) (int, error) {
	lines := bytes.Split(bytes.TrimRight(p, "\r\n"), []byte("\n"))
	for _, raw := range lines {
		line := strings.TrimSpace(string(raw))
		if line == "" {
			continue
		}
		logMu.Lock()
		if len(logEntries) >= maxLogEntries {
			copy(logEntries, logEntries[1:])
			logEntries[len(logEntries)-1] = line
		} else {
			logEntries = append(logEntries, line)
		}
		hub := lb.hub
		if hub == nil {
			hub = logHub
		}
		logMu.Unlock()

		if hub != nil {
			select {
			case hub.Broadcast <- WSMessage{Type: "log", Data: line}:
			default:
			}
		}
	}
	return len(p), nil
}

// GetLogs returns a copy of buffered backend log lines.
func GetLogs() []string {
	logMu.RLock()
	defer logMu.RUnlock()
	out := make([]string, len(logEntries))
	copy(out, logEntries)
	return out
}

// ClearLogs empties the in-memory log buffer.
func ClearLogs() {
	logMu.Lock()
	logEntries = logEntries[:0]
	logMu.Unlock()
}

// GetLogs exposes buffered backend logs to Wails frontend.
func (a *App) GetLogs() []string {
	return GetLogs()
}

// ClearLogs clears buffered backend logs from Wails frontend.
func (a *App) ClearLogs() {
	ClearLogs()
}
