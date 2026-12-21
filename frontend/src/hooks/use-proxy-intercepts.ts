import { useState, useCallback, useRef } from 'react'

export function useProxyIntercepts(wsRef: React.RefObject<WebSocket | null>) {
    const [isInterceptEnabled, setIsInterceptEnabled] = useState(false)
    const [requestBreakpoint, setRequestBreakpoint] = useState(false)
    const [responseBreakpoint, setResponseBreakpoint] = useState(false)

    const reqBPRef = useRef(false)
    const resBPRef = useRef(false)

    const sendBreakpoints = useCallback((req: boolean, res: boolean) => {
        if (wsRef.current?.readyState === WebSocket.OPEN) {
            wsRef.current.send(JSON.stringify({
                type: "set_breakpoints",
                request: req,
                response: res,
            }))
        }
    }, [wsRef])

    const handleSetIsInterceptEnabled = useCallback((val: boolean) => {
        setIsInterceptEnabled(val)
        if (val && !reqBPRef.current && !resBPRef.current) {
            // Turning Intercept ON automatically enables request breakpoint if neither is active
            reqBPRef.current = true
            setRequestBreakpoint(true)
            sendBreakpoints(true, resBPRef.current)
        } else if (!val) {
            reqBPRef.current = false
            resBPRef.current = false
            setRequestBreakpoint(false)
            setResponseBreakpoint(false)
            sendBreakpoints(false, false)
        }
        if (wsRef.current?.readyState === WebSocket.OPEN) {
            wsRef.current.send(JSON.stringify({ type: "intercept_action", action: val ? "on" : "off" }))
        }
    }, [wsRef, sendBreakpoints])

    const sendInterceptAction = useCallback((action: "on" | "off" | "forward" | "drop" | "intercept_response", uid?: string, payload?: string) => {
        if (wsRef.current?.readyState === WebSocket.OPEN) {
            wsRef.current.send(JSON.stringify({ type: "intercept_action", action, uid, payload }))
        }
    }, [wsRef])

    const handleSetRequestBreakpoint = useCallback((val: boolean) => {
        reqBPRef.current = val
        setRequestBreakpoint(val)
        sendBreakpoints(val, resBPRef.current)
        if (!val && !resBPRef.current) {
            setIsInterceptEnabled(false)
            if (wsRef.current?.readyState === WebSocket.OPEN) {
                wsRef.current.send(JSON.stringify({ type: "intercept_action", action: "off" }))
            }
        }
    }, [wsRef, sendBreakpoints])

    const handleSetResponseBreakpoint = useCallback((val: boolean) => {
        resBPRef.current = val
        setResponseBreakpoint(val)
        sendBreakpoints(reqBPRef.current, val)
        if (!val && !reqBPRef.current) {
            setIsInterceptEnabled(false)
            if (wsRef.current?.readyState === WebSocket.OPEN) {
                wsRef.current.send(JSON.stringify({ type: "intercept_action", action: "off" }))
            }
        }
    }, [wsRef, sendBreakpoints])

    const syncFromBackend = useCallback((state: { enabled: boolean; requestBreakpoint?: boolean; responseBreakpoint?: boolean }) => {
        setIsInterceptEnabled(!!state.enabled)
        if (typeof state.requestBreakpoint === "boolean") {
            reqBPRef.current = state.requestBreakpoint
            setRequestBreakpoint(state.requestBreakpoint)
        }
        if (typeof state.responseBreakpoint === "boolean") {
            resBPRef.current = state.responseBreakpoint
            setResponseBreakpoint(state.responseBreakpoint)
        }
    }, [])

    return {
        isInterceptEnabled,
        setIsInterceptEnabled: handleSetIsInterceptEnabled,
        requestBreakpoint,
        setRequestBreakpoint: handleSetRequestBreakpoint,
        responseBreakpoint,
        setResponseBreakpoint: handleSetResponseBreakpoint,
        sendInterceptAction,
        syncFromBackend,
    }
}
