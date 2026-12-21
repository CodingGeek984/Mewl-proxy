import { KeyRound, Download, Info } from "lucide-react"
import { CyberPanel } from "@/components/proxy/ui/cyber-panel"
import { Button } from "@/components/ui/button"

export function CertificatesModule() {
  const handleDownload = async () => {
    try {
      // @ts-ignore
      if (window.go?.backend?.App?.SaveCACertToDisk) {
        // @ts-ignore
        const result = await window.go.backend.App.SaveCACertToDisk()
        if (result && result !== "cancelled") {
          alert(`Certificate successfully saved to:\n${result}`)
        }
      } else {
        window.location.href = "http://127.0.0.1:8000/api/cert"
      }
    } catch (e) {
      console.error(e)
      alert(`Error saving CA certificate: ${e}`)
    }
  }

  return (
    <div className="flex h-full flex-col overflow-hidden p-6 items-center justify-center bg-[#111113]">
      <div className="w-full max-w-2xl">
        <CyberPanel
          title="CA Certificate Installation"
          icon={<KeyRound className="size-3.5" />}
        >
          <div className="p-8 flex flex-col items-center text-center gap-6 bg-[#17171A]">
            <div className="size-16 rounded-xl bg-[#131316] flex items-center justify-center border border-[#27272A]">
              <KeyRound className="size-8 text-[#D946EF]" />
            </div>

            <div>
              <h2 className="text-lg font-semibold tracking-tight text-[#FFFFFF] mb-2">
                Meowl Proxy <span className="text-gradient-accent">CA Certificate</span>
              </h2>
              <p className="text-xs text-[#A1A1AA] max-w-md mx-auto leading-relaxed">
                To intercept HTTPS traffic, install the Meowl Root CA certificate as a trusted authority in your browser or operating system.
              </p>
            </div>

            <Button
              size="lg"
              onClick={handleDownload}
              className="cta-accent h-10 px-7 rounded-lg uppercase tracking-[0.14em] text-xs"
            >
              <Download className="size-4 mr-2.5" />
              Download CA Certificate
            </Button>

            <div className="w-full text-left bg-[#131316] border border-[#27272A] rounded-lg p-5 mt-2">
              <h3 className="flex items-center gap-2 text-[10px] font-semibold uppercase tracking-[0.14em] text-[#71717A] mb-4">
                <Info className="size-3.5 text-[#D946EF]" /> Installation Instructions
              </h3>
              <div className="space-y-4 text-[11px] font-mono text-[#A1A1AA]">
                <div>
                  <strong className="text-[#F4F4F5] block mb-1">Firefox:</strong>
                  Settings → Privacy &amp; Security → Certificates → View Certificates → Authorities → Import. Check &quot;Trust this CA to identify websites&quot;.
                </div>
                <div>
                  <strong className="text-[#F4F4F5] block mb-1">Chrome / Edge (Windows / Linux):</strong>
                  Settings → Security → Manage certificates → Authorities → Import into Trusted Root Certification Authorities.
                </div>
                <div>
                  <strong className="text-[#F4F4F5] block mb-1">macOS:</strong>
                  Open the certificate in Keychain Access, drag into System keychain, expand Trust, and choose Always Trust.
                </div>
              </div>
            </div>
          </div>
        </CyberPanel>
      </div>
    </div>
  )
}
