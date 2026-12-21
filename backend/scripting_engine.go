package backend

import (
	"log"
	"sync"
	"time"

	"github.com/dop251/goja"
)

type CustomScript struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Code        string `json:"code"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"createdAt"`
}

var (
	scriptsMu     sync.RWMutex
	activeScripts []CustomScript
)

// LoadCustomScripts restores custom JS extensions from SQLite on startup.
func LoadCustomScripts() {
	loaded := GetCustomScriptsFromDB()
	scriptsMu.Lock()
	activeScripts = loaded
	scriptsMu.Unlock()
	if len(loaded) > 0 {
		log.Printf("[Scripting] Loaded %d custom scripts from database", len(loaded))
	}
}

func (a *App) GetCustomScripts() []CustomScript {
	scriptsMu.RLock()
	defer scriptsMu.RUnlock()
	out := make([]CustomScript, len(activeScripts))
	copy(out, activeScripts)
	return out
}

func (a *App) SaveCustomScripts(scripts []CustomScript) error {
	cp := make([]CustomScript, len(scripts))
	copy(cp, scripts)
	scriptsMu.Lock()
	activeScripts = cp
	scriptsMu.Unlock()

	if err := SaveCustomScriptsToDB(cp); err != nil {
		log.Printf("[Scripting] Failed to persist custom scripts: %v", err)
		return err
	}
	log.Printf("[Scripting] Saved %d custom scripts", len(cp))
	return nil
}

func runHookWithTimeout(script CustomScript, hookName string, input string) string {
	vm := goja.New()
	timer := time.AfterFunc(2*time.Second, func() {
		vm.Interrupt("script execution timeout")
	})
	defer timer.Stop()

	if _, err := vm.RunString(script.Code); err != nil {
		log.Printf("[Scripting] Script parse error %s: %v", script.Name, err)
		return input
	}

	fnVal := vm.Get(hookName)
	if fnVal == nil || goja.IsUndefined(fnVal) || goja.IsNull(fnVal) {
		return input
	}

	fn, ok := goja.AssertFunction(fnVal)
	if !ok {
		return input
	}

	res, err := fn(goja.Undefined(), vm.ToValue(input))
	if err != nil {
		log.Printf("[Scripting] Script runtime error (%s.%s): %v", script.Name, hookName, err)
		return input
	}
	if res == nil || goja.IsUndefined(res) || goja.IsNull(res) {
		return input
	}
	return res.String()
}

func RunScriptsOnRequest(reqRaw string) string {
	scriptsMu.RLock()
	if len(activeScripts) == 0 {
		scriptsMu.RUnlock()
		return reqRaw
	}
	scripts := make([]CustomScript, len(activeScripts))
	copy(scripts, activeScripts)
	scriptsMu.RUnlock()

	for _, script := range scripts {
		if !script.Enabled {
			continue
		}
		reqRaw = runHookWithTimeout(script, "onRequest", reqRaw)
	}
	return reqRaw
}

func RunScriptsOnResponse(resRaw string) string {
	scriptsMu.RLock()
	if len(activeScripts) == 0 {
		scriptsMu.RUnlock()
		return resRaw
	}
	scripts := make([]CustomScript, len(activeScripts))
	copy(scripts, activeScripts)
	scriptsMu.RUnlock()

	for _, script := range scripts {
		if !script.Enabled {
			continue
		}
		resRaw = runHookWithTimeout(script, "onResponse", resRaw)
	}
	return resRaw
}
