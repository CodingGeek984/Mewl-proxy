import { useState, useEffect } from "react"
import { Minus, Square, Copy, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { WindowMinimise, WindowToggleMaximise, WindowIsMaximised, Quit } from "@wailsjs/runtime/runtime"

function hasWailsRuntime(): boolean {
  return typeof window !== "undefined" && Boolean((window as any).runtime)
}

export function WindowControls() {
  const [isMaximized, setIsMaximized] = useState(false)

  useEffect(() => {
    if (!hasWailsRuntime()) return
    const checkMaximized = async () => {
      try {
        const maximized = await WindowIsMaximised()
        setIsMaximized(maximized)
      } catch { /* ignore outside Wails */ }
    }
    checkMaximized()
    const interval = setInterval(checkMaximized, 500)
    return () => clearInterval(interval)
  }, [])

  return (
    <div className="flex items-center h-full no-drag gap-0.5 pr-1">
      <Button
        variant="ghost"
        size="icon"
        className="h-7 w-8 rounded-md text-[#71717A] hover:bg-[#1E1E22] hover:text-[#22C55E] transition-colors"
        onClick={() => { if (hasWailsRuntime()) WindowMinimise() }}
      >
        <Minus className="size-3.5" />
      </Button>

      <Button
        variant="ghost"
        size="icon"
        className="h-7 w-8 rounded-md text-[#71717A] hover:bg-[#1E1E22] hover:text-[#F4F4F5] transition-colors"
        onClick={() => { if (hasWailsRuntime()) WindowToggleMaximise() }}
      >
        {isMaximized ? <Copy className="size-3 rotate-90" /> : <Square className="size-3" />}
      </Button>

      <Button
        variant="ghost"
        size="icon"
        className="h-7 w-8 rounded-md text-[#71717A] hover:bg-[#FF0080] hover:text-white transition-colors"
        onClick={() => { if (hasWailsRuntime()) Quit() }}
      >
        <X className="size-3.5" />
      </Button>
    </div>
  )
}
