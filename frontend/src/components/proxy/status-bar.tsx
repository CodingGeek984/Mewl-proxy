"use client"

import { Activity, Database, Terminal, Wifi, WifiOff } from "lucide-react"
import { useProxyWebsocket } from "@/lib/proxy-store"

export function StatusBar() {
  const { isConnected, requests, telemetry } = useProxyWebsocket()
  const last = requests[0]

  return (
    <div
      className="flex h-7 items-center gap-4 px-3 font-mono text-[10px] z-10 shrink-0 select-none"
      style={{
        background: 'var(--background)',
        borderTop: '1px solid var(--border-default)',
        color: 'var(--foreground-subtle)',
      }}
    >
      <div className="flex items-center gap-1.5">
        <div
          className="size-1.5 rounded-full"
          style={{
            background: isConnected ? '#22C55E' : '#FF0080',
          }}
        />
        {isConnected
          ? <Wifi className="size-3 text-[#22C55E]" />
          : <WifiOff className="size-3 text-[#FF0080]" />
        }
        <span className="uppercase tracking-wider text-[#A1A1AA]">{isConnected ? "WS online" : "WS offline"}</span>
      </div>
      <div className="hidden items-center gap-1.5 sm:flex">
        <Database className="size-3 text-[#D946EF]" />
        <span className="text-[#A1A1AA]">{requests.length} requests</span>
      </div>
      {telemetry && (
        <div className="hidden sm:flex items-center gap-2.5 text-[#71717A]">
          <Activity className="size-3 text-[#D946EF]" />
          <span>{telemetry.rps} req/s</span>
          <span>{telemetry.latency}ms avg</span>
        </div>
      )}
      <div className="min-w-0 flex-1 items-center gap-1.5 hidden md:flex">
        <Terminal className="size-3 text-[#22C55E]" />
        <span className="truncate text-[#A1A1AA]">
          {last ? (
            <>
              <span className="text-[#22C55E]">[ok]</span>{" "}
              <span className="text-[#F4F4F5]">{last.method} {last.host}{last.path}</span>{" "}
              <span className="text-[#71717A]">-&gt; {last.status_code || "pending"}</span>
            </>
          ) : (
            <>
              <span className="text-[#D946EF]">[i]</span> waiting for proxy traffic
            </>
          )}
        </span>
      </div>
      <div className="ml-auto hidden sm:block">
        <span className="text-[10px] uppercase tracking-[0.14em] text-[#71717A]">
          Meowl <span className="text-gradient-accent font-semibold">v1.0</span>
        </span>
      </div>
    </div>
  )
}
