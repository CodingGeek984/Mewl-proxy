import { useState, useEffect, useCallback, useRef } from "react"
import {
  Target,
  Settings,
  Cat,
  Search,
  Bell,
  Radio,
  Moon,
  Sun,
  ScrollText,
} from "lucide-react"
import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar"
import { AppSidebar, type ModuleId } from "@/components/proxy/app-sidebar"
import { StatusBar } from "@/components/proxy/status-bar"
import { DashboardModule } from "@/components/proxy/modules/dashboard"
import { MapModule } from "@/components/proxy/modules/target"
import { ProxyModule } from "@/components/proxy/modules/proxy"
import { RepeaterModule } from "@/components/proxy/modules/repeater"
import { IteratorModule } from "@/components/proxy/modules/iterator"
import { ExtensionsModule } from "@/components/proxy/modules/extensions"
import { SettingsModule } from "@/components/proxy/modules/settings"
import { DecoderModule } from "@/components/proxy/modules/decoder"
import { ComparerModule } from "@/components/proxy/modules/comparer"
import { CertificatesModule } from "@/components/proxy/modules/certificates"
import { LogsModule } from "@/components/proxy/modules/logs"
import { WebSocketProvider } from "@/lib/proxy-store"
import { WindowControls } from "@/components/proxy/window-controls"
import { useTheme } from "@/lib/theme"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useProxyWebsocket } from "@/lib/proxy-store"

function AppTopBar({ activeModule, onModuleChange, searchInputRef }: {
  activeModule: ModuleId
  onModuleChange: (module: ModuleId) => void
  searchInputRef: React.RefObject<HTMLInputElement | null>
}) {
  const { isConnected, requests, telemetry, titusAlerts, searchRaw, setSearchRaw, setSearchActive } = useProxyWebsocket()
  const { theme, setTheme } = useTheme()
  const isDark = theme !== "daylight"
  void activeModule

  return (
    <div className="app-topbar no-drag">
      <div className="flex min-w-0 items-center gap-3">
        <div className="app-logo-mark">
          <Cat className="size-4" />
        </div>
        <div className="hidden min-w-0 flex-col xl:flex">
          <div className="text-[12px] font-semibold tracking-wide text-[#FFFFFF]">
            Meowl <span className="text-gradient-accent">Proxy</span>
          </div>
          <div className="text-[9px] uppercase tracking-[0.16em] text-[#71717A]">Interception Suite</div>
        </div>
        <div className="topbar-pill hidden max-w-[360px] xl:flex">
          <Target className="size-3 text-[#D946EF]" />
          <span className="truncate font-mono text-[#A1A1AA]">Target: all traffic</span>
        </div>
      </div>

      <div className="flex min-w-0 flex-1 items-center justify-center px-3">
        <div className="relative w-full max-w-xl">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-3.5 -translate-y-1/2 text-[#71717A]" />
          <Input
            ref={searchInputRef}
            value={searchRaw}
            onChange={(e) => setSearchRaw(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                setSearchActive(searchRaw)
                onModuleChange("history")
              } else if (e.key === "Escape") {
                setSearchRaw("")
                setSearchActive("")
              }
            }}
            className="h-8 rounded-lg border-[#2E2E32] bg-[#1E1E22] pl-9 pr-3 text-xs text-[#A1A1AA] focus:text-[#F4F4F5] placeholder:text-[#71717A] focus-visible:border-[#D946EF] focus-visible:ring-1 focus-visible:ring-[#D946EF]/35"
            placeholder="Search history, hosts, headers, bodies... (Enter)"
          />
        </div>
      </div>

      <div className="flex items-center gap-2">
        <div className={`connection-chip ${isConnected ? "is-online" : "is-offline"}`}>
          <span className="size-1.5 rounded-full bg-current" />
          <span>{isConnected ? "Connected" : "Disconnected"}</span>
          <span className="hidden font-mono text-[#A1A1AA] 2xl:inline">{telemetry?.rps ?? 0} r/s</span>
        </div>
        <button className="topbar-icon" title="Proxy listener" onClick={() => onModuleChange("proxy")}>
          <Radio className="size-4" />
        </button>
        <button className="topbar-icon" title={`${requests.length} captured requests`} onClick={() => onModuleChange("history")}>
          <ScrollText className="size-4" />
        </button>
        <button className="topbar-icon relative" title={`${titusAlerts.length} passive scanner alert(s)`} onClick={() => onModuleChange("dashboard")}>
          <Bell className="size-4" />
          {titusAlerts.length > 0 && (
            <span className="absolute -right-0.5 -top-0.5 size-2 rounded-full bg-[#D946EF]" />
          )}
        </button>
        <button
          className="topbar-icon"
          title="Toggle theme"
          onClick={() => setTheme(isDark ? "daylight" : "midnight")}
        >
          {isDark ? <Moon className="size-4" /> : <Sun className="size-4" />}
        </button>
        <Button variant="ghost" size="icon" className="topbar-icon" onClick={() => onModuleChange("settings")}>
          <Settings className="size-4" />
        </Button>
      </div>
    </div>
  )
}

function ProxyAppContent() {
  const [activeModule, setActiveModule] = useState<ModuleId>("proxy")
  const { theme, setTheme } = useTheme()
  const { isInterceptEnabled, setIsInterceptEnabled } = useProxyWebsocket()
  const searchInputRef = useRef<HTMLInputElement | null>(null)

  const [hasBg, setHasBg] = useState(false)
  const isDark = theme !== 'daylight'

  // Global keyboard shortcuts matching Settings -> Hotkeys
  useEffect(() => {
    const quickModules: Record<string, ModuleId> = {
      "1": "dashboard",
      "2": "proxy",
      "3": "intercept",
      "4": "history",
      "5": "repeater",
      "6": "intruder",
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey)) return
      const target = e.target as HTMLElement | null
      const inInput = target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)
      if (e.key.toLowerCase() === "k") {
        e.preventDefault()
        searchInputRef.current?.focus()
        return
      }
      if (e.shiftKey && e.key.toLowerCase() === "t") {
        e.preventDefault()
        setTheme(isDark ? "daylight" : "midnight")
        return
      }
      if (inInput) return
      if (e.key.toLowerCase() === "i") {
        e.preventDefault()
        setIsInterceptEnabled(!isInterceptEnabled)
      } else if (quickModules[e.key]) {
        e.preventDefault()
        setActiveModule(quickModules[e.key])
      }
    }
    window.addEventListener("keydown", onKeyDown)
    return () => window.removeEventListener("keydown", onKeyDown)
  }, [isDark, isInterceptEnabled, setIsInterceptEnabled, setTheme])

  const applyBg = useCallback(() => {
    const url = localStorage.getItem("proxy_bg_url") || ""
    const opacity = Number(localStorage.getItem("proxy_bg_opacity") || 0.15)
    const darkness = Number(localStorage.getItem("proxy_bg_darkness") || 0.6)

    const STYLE_ID = "proxy-bg-style"
    let el = document.getElementById(STYLE_ID) as HTMLStyleElement | null
    if (!el) {
      el = document.createElement("style")
      el.id = STYLE_ID
      document.head.appendChild(el)
    }

    if (url) {
      el.textContent = `
        body::before {
          content: '';
          position: fixed; inset: 0; z-index: -10;
          background-image: url(${JSON.stringify(url)});
          background-size: cover; background-position: center;
          background-attachment: fixed;
          opacity: ${opacity};
          pointer-events: none;
        }
        body::after {
          content: '';
          position: fixed; inset: 0; z-index: -10;
          background: rgba(0,0,0,${darkness});
          pointer-events: none;
        }
        #root, body { background: transparent !important; }
      `
      setHasBg(true)
    } else {
      el.textContent = ""
      setHasBg(false)
    }
  }, [])

  useEffect(() => {
    applyBg()
    window.addEventListener("proxy-bg-update", applyBg)
    return () => window.removeEventListener("proxy-bg-update", applyBg)
  }, [applyBg])

  return (
    <div className={`flex flex-col h-screen w-screen overflow-hidden relative proxy-root-container ${hasBg ? 'proxy-has-bg bg-transparent' : ''}`}
      style={{ background: hasBg ? 'transparent' : 'var(--background-base)' }}
    >
      {/* Window Border */}
      <div className="meowl-window-border active" />

      <div className="custom-titlebar flex items-center shrink-0 h-8 z-50 select-none px-2 relative">
        <div className="flex items-center h-full">
          <WindowControls />
        </div>

        {/* Title — Center */}
        <div className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 flex items-center gap-2 pointer-events-none">
          <span className="text-[11px] font-semibold tracking-wider uppercase text-[#71717A]">
            Meowl <span className="text-[#F4F4F5]">Proxy</span>
          </span>
        </div>
      </div>

      <SidebarProvider defaultOpen={false}>
        <AppSidebar activeModule={activeModule} onModuleChange={setActiveModule} />
        <SidebarInset className={`flex flex-col h-full overflow-hidden ${hasBg ? 'bg-transparent' : ''}`}
          style={{ background: hasBg ? 'transparent' : 'var(--background-base)' }}
        >
          <AppTopBar activeModule={activeModule} onModuleChange={setActiveModule} searchInputRef={searchInputRef} />

          <div className="flex-1 overflow-hidden relative z-10">
            {activeModule === "dashboard" && <DashboardModule />}
            {activeModule === "map" && <MapModule />}
            {activeModule === "proxy" && <ProxyModule key="proxy-overview" defaultTab="overview" />}
            {activeModule === "history" && <ProxyModule key="proxy-history" defaultTab="history" />}
            {activeModule === "intercept" && <ProxyModule key="proxy-intercept" defaultTab="intercept" />}
            {activeModule === "rules" && <ProxyModule key="proxy-rules" defaultTab="match" />}
            {activeModule === "repeater" && <RepeaterModule />}
            {activeModule === "intruder" && <IteratorModule />}
            {activeModule === "decoder" && <DecoderModule />}
            {activeModule === "comparer" && <ComparerModule />}
            {activeModule === "extensions" && <ExtensionsModule />}
            {activeModule === "certificates" && <CertificatesModule />}
            {activeModule === "logs" && <LogsModule />}
            {activeModule === "settings" && <SettingsModule />}
          </div>

          {/* Status bar */}
          <StatusBar />
        </SidebarInset>
      </SidebarProvider>
    </div>
  )
}

export function ProxyApp() {
  return (
    <WebSocketProvider>
      <ProxyAppContent />
    </WebSocketProvider>
  )
}
