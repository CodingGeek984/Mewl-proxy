import { useEffect, useRef, useState } from "react"
import { ScrollText, Terminal, Play, Pause, Trash2, Search } from "lucide-react"
import { CyberPanel } from "@/components/proxy/ui/cyber-panel"
import { Button } from "@/components/ui/button"
import { useProxyWebsocket } from "@/lib/proxy-store"

export function LogsModule() {
  const { logs, clearLogs } = useProxyWebsocket()
  const [isPaused, setIsPaused] = useState(false)
  const [pausedSnapshot, setPausedSnapshot] = useState<string[] | null>(null)
  const [search, setSearch] = useState("")
  const bottomRef = useRef<HTMLDivElement>(null)

  const displayedLogs = isPaused && pausedSnapshot ? pausedSnapshot : logs

  const togglePause = () => {
    if (!isPaused) {
      setPausedSnapshot(logs)
      setIsPaused(true)
    } else {
      setPausedSnapshot(null)
      setIsPaused(false)
    }
  }

  useEffect(() => {
    if (!isPaused && bottomRef.current) {
      bottomRef.current.scrollIntoView({ behavior: "smooth" })
    }
  }, [displayedLogs.length, isPaused])

  const filteredLogs = displayedLogs.filter(l => l.toLowerCase().includes(search.toLowerCase()))

  return (
    <div className="flex h-full flex-col overflow-hidden p-2 bg-[#111113]">
      <CyberPanel
        title={`System Logs (${displayedLogs.length})`}
        icon={<Terminal className="size-3" />}
        className="flex-1"
        actions={
          <div className="flex items-center gap-2">
            <div className="flex items-center h-6 px-2 w-44 rounded bg-[#1E1E22] border border-[#2E2E32] focus-within:border-[#D946EF]">
              <Search className="size-3 mr-1.5 text-[#71717A]" />
              <input
                className="flex-1 bg-transparent border-none outline-none text-[10px] font-mono text-[#A1A1AA] focus:text-[#F4F4F5] placeholder:text-[#71717A]"
                placeholder="Filter logs..."
                value={search}
                onChange={e => setSearch(e.target.value)}
              />
            </div>

            <Button
              variant="ghost"
              size="sm"
              onClick={togglePause}
              className={`h-6 px-2 text-[10px] uppercase font-semibold tracking-wider border ${
                isPaused
                  ? "text-[#D946EF] border-[#D946EF]/40 bg-[#D946EF]/10 hover:bg-[#D946EF]/15"
                  : "text-[#22C55E] border-[#22C55E]/30 bg-[#22C55E]/10 hover:bg-[#22C55E]/15"
              }`}
            >
              {isPaused ? <Play className="size-3 mr-1" /> : <Pause className="size-3 mr-1" />}
              {isPaused ? "Resume" : "Pause"}
            </Button>

            <Button
              variant="ghost"
              size="sm"
              onClick={() => { clearLogs(); setPausedSnapshot(null) }}
              className="h-6 px-2 text-[10px] text-[#71717A] hover:text-[#D946EF] hover:bg-[#1E1E22]"
            >
              <Trash2 className="size-3" />
            </Button>
          </div>
        }
      >
        <div className="flex-1 h-full overflow-auto bg-[#131316] p-4 font-mono text-[11px] leading-relaxed relative">
          {filteredLogs.length === 0 ? (
            <div className="absolute inset-0 flex items-center justify-center text-[#71717A] uppercase font-semibold tracking-widest text-xs">
              <ScrollText className="size-8 mr-3 opacity-50" /> No logs yet
            </div>
          ) : (
            filteredLogs.map((logLine, i) => {
              const lower = logLine.toLowerCase()
              const isCritical = lower.includes("error") || lower.includes("failed") || lower.includes("warn") || lower.includes("drop")
              const isOk = lower.includes("successfully") || lower.includes("listening") || lower.includes("initialized") || lower.includes("started")
              const isActive = lower.includes("starting") || lower.includes("restarting") || lower.includes("updating")
              return (
                <div
                  key={i}
                  className={`whitespace-pre-wrap break-all mb-1 ${
                    isCritical
                      ? "text-[#D946EF]"
                      : isOk
                        ? "text-[#22C55E]"
                        : isActive
                          ? "text-[#F4F4F5]"
                          : "text-[#A1A1AA]"
                  }`}
                >
                  <span className="mr-2 text-[#71717A]">
                    {isCritical ? "[i]" : isOk ? "[ok]" : ">"}
                  </span>
                  {logLine}
                </div>
              )
            })
          )}
          <div ref={bottomRef} />
        </div>
      </CyberPanel>
    </div>
  )
}
