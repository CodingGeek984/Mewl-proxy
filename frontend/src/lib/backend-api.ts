// Safe Wails-or-HTTP bridge so the UI works identically inside Wails desktop
// and in standalone Vite browser dev mode against http://127.0.0.1:8000.

const API_BASE = "http://127.0.0.1:8000"

function wailsApp(): any {
  return (window as any)?.go?.backend?.App
}

export async function getSetting(key: string, defaultValue: string): Promise<string> {
  const app = wailsApp()
  if (app?.GetSetting) {
    return app.GetSetting(key, defaultValue)
  }
  const res = await fetch(`${API_BASE}/api/settings?key=${encodeURIComponent(key)}&default=${encodeURIComponent(defaultValue)}`)
  if (!res.ok) return defaultValue
  const data = await res.json()
  return data.value ?? defaultValue
}

export async function setSetting(key: string, value: string): Promise<string> {
  const app = wailsApp()
  if (app?.SetSetting) {
    return app.SetSetting(key, value)
  }
  const res = await fetch(`${API_BASE}/api/settings`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ key, value }),
  })
  return res.ok ? "Success" : "Error"
}

export async function getRules(): Promise<any[]> {
  const app = wailsApp()
  if (app?.GetRules) {
    return (await app.GetRules()) || []
  }
  const res = await fetch(`${API_BASE}/api/rules`)
  if (!res.ok) return []
  return (await res.json()) || []
}

export async function saveRules(rules: any[]): Promise<string> {
  const app = wailsApp()
  if (app?.SaveRules) {
    return app.SaveRules(rules)
  }
  const res = await fetch(`${API_BASE}/api/rules`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(rules),
  })
  return res.ok ? "Success" : "Error"
}

export async function saveScopeRules(rules: any[]): Promise<string> {
  const app = wailsApp()
  if (app?.SaveScopeRules) {
    return app.SaveScopeRules(rules)
  }
  const res = await fetch(`${API_BASE}/api/scope`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(rules),
  })
  return res.ok ? "Success" : "Error"
}

export async function getProxySettings(): Promise<{ host: string; address: string; port: number; running: boolean }> {
  const app = wailsApp()
  if (app?.GetProxySettings) {
    const s = await app.GetProxySettings()
    return {
      host: s?.host || "127.0.0.1",
      address: s?.address || `127.0.0.1:${s?.port || 8081}`,
      port: Number(s?.port) || 8081,
      running: typeof s?.running === "boolean" ? s.running : true,
    }
  }
  const res = await fetch(`${API_BASE}/api/proxy/status`)
  if (!res.ok) return { host: "127.0.0.1", address: "127.0.0.1:8081", port: 8081, running: false }
  return res.json()
}

export async function setProxyPort(port: number): Promise<boolean> {
  const app = wailsApp()
  if (app?.SetProxySettings) {
    return app.SetProxySettings(port)
  }
  const res = await fetch(`${API_BASE}/api/proxy/port`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ port }),
  })
  if (!res.ok) return false
  const data = await res.json()
  return !!data.ok
}

export async function startProxy(): Promise<boolean> {
  const app = wailsApp()
  if (app?.StartProxy) return app.StartProxy()
  const res = await fetch(`${API_BASE}/api/proxy/start`, { method: "POST" })
  if (!res.ok) return false
  const data = await res.json()
  return !!data.running
}

export async function stopProxy(): Promise<boolean> {
  const app = wailsApp()
  if (app?.StopProxy) return app.StopProxy()
  const res = await fetch(`${API_BASE}/api/proxy/stop`, { method: "POST" })
  return res.ok
}

export async function restartProxy(): Promise<void> {
  const app = wailsApp()
  if (app?.RestartProxy) {
    await app.RestartProxy()
    return
  }
  await fetch(`${API_BASE}/api/restart-proxy`, { method: "POST" })
}

export async function getCACert(): Promise<string> {
  const app = wailsApp()
  if (app?.GetCACert) return app.GetCACert()
  const res = await fetch(`${API_BASE}/api/cert`)
  if (!res.ok) return ""
  return res.text()
}

export async function regenerateCA(): Promise<string> {
  const app = wailsApp()
  if (app?.RegenerateCA) return app.RegenerateCA()
  const res = await fetch(`${API_BASE}/api/ca/regenerate`, { method: "POST" })
  if (!res.ok) return "Error"
  const data = await res.json()
  return data.result || "Success"
}

export async function resendRequest(rawReq: string, host: string, useTLS: boolean): Promise<string> {
  const app = wailsApp()
  if (app?.ResendRequest) {
    return app.ResendRequest(rawReq, host, useTLS)
  }
  const res = await fetch(`${API_BASE}/api/resend`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ raw_request: rawReq, host, use_tls: useTLS }),
  })
  if (!res.ok) {
    const msg = await res.text()
    throw new Error(msg || `HTTP ${res.status}`)
  }
  const data = await res.json()
  return data.response || ""
}

export async function getCustomScripts(): Promise<any[]> {
  const app = wailsApp()
  if (app?.GetCustomScripts) return (await app.GetCustomScripts()) || []
  const res = await fetch(`${API_BASE}/api/scripts`)
  if (!res.ok) return []
  return (await res.json()) || []
}

export async function saveCustomScripts(scripts: any[]): Promise<void> {
  const app = wailsApp()
  if (app?.SaveCustomScripts) {
    await app.SaveCustomScripts(scripts)
    return
  }
  await fetch(`${API_BASE}/api/scripts`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(scripts),
  })
}

export async function getLogs(): Promise<string[]> {
  const app = wailsApp()
  if (app?.GetLogs) return (await app.GetLogs()) || []
  const res = await fetch(`${API_BASE}/api/logs`)
  if (!res.ok) return []
  return (await res.json()) || []
}

export async function clearLogs(): Promise<void> {
  const app = wailsApp()
  if (app?.ClearLogs) {
    await app.ClearLogs()
    return
  }
  await fetch(`${API_BASE}/api/logs`, { method: "DELETE" })
}

export async function getTitusAlerts(): Promise<any[]> {
  const app = wailsApp()
  if (app?.GetTitusAlerts) return (await app.GetTitusAlerts()) || []
  const res = await fetch(`${API_BASE}/api/titus`)
  if (!res.ok) return []
  return (await res.json()) || []
}

export async function importHistoryEvents(events: any[]): Promise<void> {
  await fetch(`${API_BASE}/api/import`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(events),
  })
}
