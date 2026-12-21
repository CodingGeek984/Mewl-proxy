package backend

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/projectdiscovery/katana/pkg/engine/standard"
	"github.com/projectdiscovery/katana/pkg/output"
	"github.com/projectdiscovery/katana/pkg/types"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type SpiderResult struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Source    string `json:"source"`
	Timestamp string `json:"time"`
}

type SpiderConfig struct {
	URL      string `json:"url"`
	Mode     string `json:"mode"` // passive, standard, ajax
	MaxDepth int    `json:"max_depth"`
}

var (
	spiderCtx    context.Context
	spiderCancel context.CancelFunc
	spiderMu     sync.Mutex
)

func emitSpiderEvent(ctx context.Context, eventName string, payload interface{}) {
	if ctx != nil {
		runtime.EventsEmit(ctx, eventName, payload)
	}
	if currentHub != nil {
		select {
		case currentHub.Broadcast <- WSMessage{Type: eventName, Data: payload}:
		default:
		}
	}
}

// StartSpider launches the Katana engine or passive history extraction based on config.
func (a *App) StartSpider(config SpiderConfig) error {
	spiderMu.Lock()
	defer spiderMu.Unlock()

	if spiderCancel != nil {
		spiderCancel()
	}

	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	spiderCtx, spiderCancel = context.WithCancel(baseCtx)
	localCtx := spiderCtx

	targetURL := strings.TrimSpace(config.URL)
	if targetURL == "" {
		return fmt.Errorf("target URL is required")
	}
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		targetURL = "https://" + targetURL
	}
	if config.MaxDepth <= 0 {
		config.MaxDepth = 3
	}

	log.Printf("[Spider] Starting %s crawl for %s (depth: %d)", config.Mode, targetURL, config.MaxDepth)

	go func() {
		crawlMode := config.Mode

		// Passive mode: extract unique URLs matching target domain from proxy history
		if crawlMode == "passive" {
			log.Printf("[Spider] Passive mode: scanning proxy history for %s", targetURL)
			parsed, err := url.Parse(targetURL)
			targetHost := targetURL
			if err == nil && parsed.Host != "" {
				targetHost = strings.ToLower(parsed.Hostname())
			}

			history := GetHistory()
			seen := make(map[string]bool)
			for idx, evt := range history {
				select {
				case <-localCtx.Done():
					emitSpiderEvent(a.ctx, "spider_stopped", map[string]string{"status": "cancelled"})
					return
				default:
				}

				hostLower := strings.ToLower(strings.Split(evt.Host, ":")[0])
				if targetHost != "" && hostLower != targetHost && !strings.HasSuffix(hostLower, "."+targetHost) {
					continue
				}
				scheme := "http"
				if evt.TLS {
					scheme = "https"
				}
				full := fmt.Sprintf("%s://%s%s", scheme, evt.Host, evt.Path)
				if evt.Query != "" {
					full += "?" + evt.Query
				}
				if seen[full] {
					continue
				}
				seen[full] = true

				emitSpiderEvent(a.ctx, "spider_result", map[string]string{
					"id":     fmt.Sprintf("passive_%d_%d", time.Now().UnixNano(), idx),
					"url":    full,
					"source": "history",
					"time":   evt.Time,
					"mode":   "passive",
				})
			}

			log.Printf("[Spider] Passive scan completed for %s (%d unique URLs)", targetURL, len(seen))
			emitSpiderEvent(a.ctx, "spider_stopped", map[string]string{"status": "completed"})
			return
		}

		// Default options for standard / ajax crawling
		options := &types.Options{
			MaxDepth:     config.MaxDepth,
			FieldScope:   "rdn",            // root domain and subdomains
			BodyReadSize: 2 * 1024 * 1024,  // 2MB
			RateLimit:    150,
			Strategy:     "depth-first",
			Timeout:      10,
			Retries:      1,
			ExtensionFilter: []string{
				"css", "jpg", "jpeg", "png", "svg", "gif", "woff", "woff2", "ttf", "eot", "mp4", "mp3", "avi",
			},
		}

		// Route Katana through Meowl's proxy for traffic visibility & rule application
		_, port := GetProxySettings()
		if port > 0 && IsProxyRunning() {
			proxyAddr := fmt.Sprintf("http://127.0.0.1:%d", port)
			options.Proxy = proxyAddr
			log.Printf("[Spider] Routing through Meowl proxy: %s", proxyAddr)
		}

		if crawlMode == "ajax" || crawlMode == "headless" {
			options.Headless = true
			options.UseInstalledChrome = true
		}

		// Configure output callback to stream results via Wails
		options.OnResult = func(result output.Result) {
			select {
			case <-localCtx.Done():
				return
			default:
				if result.Request != nil && result.Request.URL != "" {
					emitSpiderEvent(a.ctx, "spider_result", map[string]string{
						"id":     fmt.Sprintf("%s_%d", result.Timestamp.Format("150405.000"), time.Now().UnixNano()),
						"url":    result.Request.URL,
						"source": result.Request.Source,
						"time":   result.Timestamp.Format("15:04:05"),
						"mode":   crawlMode,
					})
				}
			}
		}

		crawlerOptions, err := types.NewCrawlerOptions(options)
		if err != nil {
			log.Printf("[Spider] Options error: %v", err)
			emitSpiderEvent(a.ctx, "spider_stopped", map[string]string{"error": err.Error()})
			return
		}

		crawler, err := standard.New(crawlerOptions)
		if err != nil {
			log.Printf("[Spider] Engine init error: %v", err)
			emitSpiderEvent(a.ctx, "spider_stopped", map[string]string{"error": err.Error()})
			return
		}

		defer crawler.Close()

		err = crawler.Crawl(targetURL)
		if err != nil && !strings.Contains(err.Error(), "context canceled") {
			log.Printf("[Spider] Crawl error: %v", err)
			emitSpiderEvent(a.ctx, "spider_stopped", map[string]string{"error": err.Error()})
			return
		}

		log.Printf("[Spider] Finished crawl for %s", targetURL)
		emitSpiderEvent(a.ctx, "spider_stopped", map[string]string{"status": "completed"})
	}()

	return nil
}

func (a *App) StopSpider() error {
	spiderMu.Lock()
	defer spiderMu.Unlock()
	if spiderCancel != nil {
		log.Println("[Spider] Stopping crawler...")
		spiderCancel()
		spiderCancel = nil
	}
	return nil
}
