import { useState } from "react"
import { Braces, ArrowDown, ArrowUp, Zap, Trash2, Copy } from "lucide-react"
import { CyberPanel } from "@/components/proxy/ui/cyber-panel"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@/components/ui/resizable"

function utf8ToBase64(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let binary = ""
  bytes.forEach(b => { binary += String.fromCharCode(b) })
  return btoa(binary)
}

function base64ToUtf8(b64: string): string {
  const binary = atob(b64.trim())
  const bytes = Uint8Array.from(binary, c => c.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

function htmlEncode(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;")
}

function htmlDecode(text: string): string {
  const el = document.createElement("textarea")
  el.innerHTML = text
  return el.value
}

export function DecoderModule() {
  const [inputText, setInputText] = useState("")
  const [outputText, setOutputText] = useState("")
  const [encodingChain, setEncodingChain] = useState<string[]>([])

  const processText = (text: string, action: string, type: string) => {
    try {
      if (action === "encode") {
        if (type === "base64") return utf8ToBase64(text)
        if (type === "url") return encodeURIComponent(text)
        if (type === "hex") {
          return Array.from(new TextEncoder().encode(text))
            .map(b => b.toString(16).padStart(2, "0"))
            .join("")
        }
        if (type === "html") return htmlEncode(text)
      } else if (action === "decode") {
        if (type === "base64") return base64ToUtf8(text)
        if (type === "url") return decodeURIComponent(text)
        if (type === "hex") {
          const clean = text.replace(/[^0-9a-fA-F]/g, "")
          if (clean.length % 2 !== 0) return "Error: odd hex length"
          const bytes = new Uint8Array(clean.length / 2)
          for (let i = 0; i < clean.length; i += 2) {
            bytes[i / 2] = parseInt(clean.slice(i, i + 2), 16)
          }
          return new TextDecoder().decode(bytes)
        }
        if (type === "html") return htmlDecode(text)
      }
      return text
    } catch (e: any) {
      return `Error processing text: ${e?.message || e}`
    }
  }

  const handleAction = (action: "encode" | "decode", type: string) => {
    const result = processText(inputText, action, type)
    setOutputText(result)
    setEncodingChain([...encodingChain, `${action === 'encode' ? 'Encode' : 'Decode'} as ${type.toUpperCase()}`])
  }

  const smartDecode = () => {
    let current = inputText.trim()
    const chain: string[] = []
    let changed = true
    let safety = 0

    while (changed && safety < 5) {
      changed = false
      safety++

      // Try URL Decode
      if (current.includes("%") && /%[0-9a-fA-F]{2}/.test(current)) {
        try {
          const dec = decodeURIComponent(current)
          if (dec !== current) { current = dec; chain.push("URL Decode"); changed = true; continue }
        } catch { /* ignore */ }
      }

      // Try HTML Entity Decode
      if (/&(#\d+|#x[0-9a-fA-F]+|[a-zA-Z]+);/.test(current)) {
        const dec = htmlDecode(current)
        if (dec !== current) { current = dec; chain.push("HTML Decode"); changed = true; continue }
      }

      // Try Hex Decode (even length, at least 6 hex chars, decodes to printable text)
      if (/^[0-9a-fA-F]{6,}$/.test(current) && current.length % 2 === 0) {
        try {
          const dec = processText(current, "decode", "hex")
          if (/^[\x20-\x7E\n\r\t]+$/.test(dec)) {
            current = dec; chain.push("Hex Decode"); changed = true; continue
          }
        } catch { /* ignore */ }
      }

      // Try Base64 Decode
      if (/^[a-zA-Z0-9+/]+={0,2}$/.test(current) && current.length % 4 === 0 && current.length > 0) {
        try {
          const dec = base64ToUtf8(current)
          if (/^[\x20-\x7E\n\r\t]+$/.test(dec)) {
            current = dec; chain.push("Base64 Decode"); changed = true; continue
          }
        } catch { /* ignore */ }
      }
    }

    if (chain.length > 0) {
      setOutputText(current)
      setEncodingChain(chain)
    } else {
      setOutputText("Could not automatically decode.")
      setEncodingChain(["Smart Decode Failed"])
    }
  }

  return (
    <div className="flex h-full flex-col overflow-hidden p-2">
      <CyberPanel
        title="Decoder"
        icon={<Braces className="size-3" />}
        className="flex-1"
        actions={
          <div className="flex items-center gap-2">
            <Button variant="ghost" size="sm" onClick={() => { setInputText(""); setOutputText(""); setEncodingChain([]) }} className="h-6 px-2 text-[10px] text-[var(--tokyo-cyan)]/50 hover:text-[var(--tokyo-magenta)]">
              <Trash2 className="size-3 mr-1" /> Clear
            </Button>
          </div>
        }
      >
        <ResizablePanelGroup direction="vertical" className="h-full">
          {/* Top Panel - Input */}
          <ResizablePanel defaultSize={50} minSize={20} className="flex flex-col min-h-0 bg-[var(--tokyo-panel)]">
            <div className="flex items-center justify-between px-3 py-1.5 border-b border-[var(--tokyo-border-cyan)] bg-[var(--tokyo-panel-2)] shrink-0">
              <span className="text-[10px] font-bold uppercase tracking-widest text-[var(--tokyo-cyan)]">Input</span>
              <div className="flex items-center gap-1">
                <Button variant="outline" size="sm" onClick={smartDecode} className="cta-accent h-6 text-[9px] uppercase mr-2 rounded">
                  <Zap className="size-3 mr-1" /> Smart Decode
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button variant="outline" size="sm" className="h-6 text-[9px] bg-[var(--tokyo-cyan-soft)] text-[var(--tokyo-cyan)] border-[var(--tokyo-border-cyan)] uppercase">
                      Encode as... <ArrowUp className="size-3 ml-1" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent className="text-[10px] min-w-[120px] bg-[var(--tokyo-panel-2)] border-[var(--tokyo-border-cyan)]">
                    {['url', 'base64', 'hex', 'html'].map(t => (
                      <DropdownMenuItem key={t} onClick={() => handleAction('encode', t)} className="uppercase text-[var(--tokyo-cyan)] hover:bg-[var(--tokyo-cyan-soft)] cursor-pointer">{t}</DropdownMenuItem>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>

                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button variant="outline" size="sm" className="h-6 text-[9px] bg-[var(--tokyo-magenta-soft)] text-[var(--tokyo-magenta)] border-[var(--tokyo-border-magenta)] uppercase">
                      Decode as... <ArrowDown className="size-3 ml-1" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent className="text-[10px] min-w-[120px] bg-[var(--tokyo-panel-2)] border-[var(--tokyo-border-cyan)]">
                    {['url', 'base64', 'hex', 'html'].map(t => (
                      <DropdownMenuItem key={t} onClick={() => handleAction('decode', t)} className="uppercase text-[var(--tokyo-magenta)] hover:bg-[var(--tokyo-magenta-soft)] cursor-pointer">{t}</DropdownMenuItem>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            </div>
            <textarea
              value={inputText}
              onChange={e => setInputText(e.target.value)}
              className="flex-1 w-full bg-transparent p-3 text-[11px] font-mono text-[var(--foreground)] outline-none resize-none"
              placeholder="Paste text here to decode or encode..."
            />
          </ResizablePanel>

          <ResizableHandle className="h-1 bg-[var(--tokyo-border-cyan)] hover:bg-[var(--tokyo-cyan)] transition-colors" />

          {/* Bottom Panel - Output */}
          <ResizablePanel defaultSize={50} minSize={20} className="flex flex-col min-h-0 bg-[var(--tokyo-panel)]">
            <div className="flex items-center justify-between px-3 py-1.5 border-b border-[var(--tokyo-border-cyan)] bg-[var(--tokyo-panel-2)] shrink-0">
              <div className="flex items-center gap-3">
                <span className="text-[10px] font-bold uppercase tracking-widest text-[var(--tokyo-cyan)]">Output</span>
                {encodingChain.length > 0 && (
                  <span className="text-[9px] text-[var(--tokyo-cyan)]/50 font-mono flex items-center gap-1">
                    <Zap className="size-3" /> {encodingChain.join(" → ")}
                  </span>
                )}
              </div>
              <Button variant="ghost" size="sm" onClick={() => navigator.clipboard.writeText(outputText)} className="h-6 px-2 text-[10px] text-[var(--tokyo-cyan)]/50 hover:text-[var(--tokyo-cyan)]">
                <Copy className="size-3 mr-1" /> Copy
              </Button>
            </div>
            <textarea
              value={outputText}
              readOnly
              className="flex-1 w-full bg-transparent p-3 text-[11px] font-mono text-[var(--foreground-muted)] outline-none resize-none"
              placeholder="Result will appear here..."
            />
          </ResizablePanel>
        </ResizablePanelGroup>
      </CyberPanel>
    </div>
  )
}
