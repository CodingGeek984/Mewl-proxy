package backend

import (
	"context"
	"log"
	"sync"
	"time"

	"meowl/backend/traffic"

	"github.com/praetorian-inc/titus"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const maxTitusAlerts = 500

var (
	titusScanner *titus.Scanner
	appCtx       context.Context
	titusMu      sync.RWMutex
	titusAlerts  = make([]TitusMatch, 0)
)

type TitusMatch struct {
	ReqID    string `json:"req_id"`
	URL      string `json:"url"`
	RuleName string `json:"rule_name"`
	RuleID   string `json:"rule_id"`
	Match    string `json:"match"`
	Source   string `json:"source"`
	Time     string `json:"time"`
}

// InitTitus initializes the Praetorian Titus secrets scanner
func InitTitus(ctx context.Context) {
	titusMu.Lock()
	appCtx = ctx
	titusMu.Unlock()

	scanner, err := titus.NewScanner()
	if err != nil {
		log.Printf("[Titus] Failed to initialize scanner: %v", err)
		return
	}
	titusMu.Lock()
	titusScanner = scanner
	titusMu.Unlock()
	log.Println("[Titus] Passive secrets scanner initialized")
}

// GetTitusAlerts returns all passive secrets findings collected during this session.
func GetTitusAlerts() []TitusMatch {
	titusMu.RLock()
	defer titusMu.RUnlock()
	out := make([]TitusMatch, len(titusAlerts))
	copy(out, titusAlerts)
	return out
}

func (a *App) GetTitusAlerts() []TitusMatch {
	return GetTitusAlerts()
}

func emitTitusAlert(alert TitusMatch) {
	titusMu.Lock()
	if len(titusAlerts) >= maxTitusAlerts {
		titusAlerts = append([]TitusMatch{alert}, titusAlerts[:maxTitusAlerts-1]...)
	} else {
		titusAlerts = append([]TitusMatch{alert}, titusAlerts...)
	}
	ctx := appCtx
	titusMu.Unlock()

	if ctx != nil {
		runtime.EventsEmit(ctx, "titus_alert", alert)
	}
	if currentHub != nil {
		select {
		case currentHub.Broadcast <- WSMessage{Type: "titus_alert", Data: alert}:
		default:
		}
	}
}

// PassivelyScanTraffic runs the Titus scanner against raw HTTP traffic asynchronously
func PassivelyScanTraffic(event *traffic.TrafficEvent) {
	titusMu.RLock()
	scanner := titusScanner
	titusMu.RUnlock()
	if scanner == nil || event == nil {
		return
	}

	// Run passively in a goroutine
	go func(evt *traffic.TrafficEvent) {
		urlContext := evt.Host + evt.Path
		nowStr := time.Now().Format("15:04:05")

		// Scan Request block
		if evt.RequestRaw != "" {
			if reqMatches, err := scanner.ScanString(evt.RequestRaw); err == nil {
				for _, m := range reqMatches {
					emitTitusAlert(TitusMatch{
						ReqID:    evt.Uid,
						URL:      urlContext,
						RuleName: m.RuleName,
						RuleID:   m.RuleID,
						Match:    string(m.Snippet.Matching),
						Source:   "Request",
						Time:     nowStr,
					})
				}
			}
		}

		// Scan Response block
		if evt.ResponseRaw != "" {
			if resMatches, err := scanner.ScanString(evt.ResponseRaw); err == nil {
				for _, m := range resMatches {
					emitTitusAlert(TitusMatch{
						ReqID:    evt.Uid,
						URL:      urlContext,
						RuleName: m.RuleName,
						RuleID:   m.RuleID,
						Match:    string(m.Snippet.Matching),
						Source:   "Response",
						Time:     nowStr,
					})
				}
			}
		}
	}(event)
}
