import React from "react"
import { Input } from "@/components/ui/input"

interface MonoInputProps extends React.InputHTMLAttributes<HTMLInputElement> {
  icon?: React.ReactNode
}

export const MonoInput = React.forwardRef<HTMLInputElement, MonoInputProps>(
  ({ icon, className = "", ...props }, ref) => {
    return (
      <div className="relative flex items-center w-full">
        {icon && (
          <div className="absolute left-2.5 text-[#71717A] pointer-events-none">
            {icon}
          </div>
        )}
        <Input
          ref={ref}
          className={`font-mono text-[11px] h-8 bg-[#1E1E22] border-[#2E2E32] text-[#A1A1AA] focus:text-[#F4F4F5] placeholder:text-[#71717A] hover:border-[#3F3F46] focus-visible:ring-1 focus-visible:ring-[#D946EF]/40 focus-visible:border-[#D946EF] transition-colors ${icon ? "pl-8" : "pl-3"} ${className}`}
          {...props}
        />
      </div>
    )
  }
)
MonoInput.displayName = "MonoInput"
