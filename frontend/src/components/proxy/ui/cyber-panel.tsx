import React from "react"

interface CyberPanelProps {
  title?: string
  children: React.ReactNode
  className?: string
  icon?: React.ReactNode
  actions?: React.ReactNode
}

export function CyberPanel({ title, children, className = "", icon, actions }: CyberPanelProps) {
  return (
    <div
      className={`flex flex-col overflow-hidden transition-colors duration-150 ${className}`}
      style={{
        background: 'var(--card)',
        border: '1px solid var(--border-default)',
        borderRadius: '8px',
      }}
    >
      {(title || icon || actions) && (
        <div
          className="flex items-center gap-2 px-3 py-2 shrink-0"
          style={{
            borderBottom: '1px solid var(--border-default)',
            background: 'var(--muted)',
          }}
        >
          {icon && <div style={{ color: 'var(--accent)' }}>{icon}</div>}
          {title && (
            <h3
              className="text-[10px] font-semibold uppercase tracking-[0.14em]"
              style={{ color: 'var(--foreground-subtle)' }}
            >
              {title}
            </h3>
          )}
          {actions && <div className="ml-auto flex items-center gap-1">{actions}</div>}
        </div>
      )}
      <div className="flex-1 overflow-hidden relative">
        {children}
      </div>
    </div>
  )
}
