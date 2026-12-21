import { useState, useEffect, useRef, useCallback } from 'react'
// @ts-ignore
import { traffic } from '@/lib/traffic'
import type { TrafficEvent, TelemetryEvent } from '@/types/proxy'

const MAX_REQUESTS = 10_000
const MAX_LOGS = 500
const MAX_ALERTS = 500
const FLUSH_INTERVAL_MS = 150

export interface TitusAlert {
    req_id: string
    url: string
    rule_name: string
    rule_id: string
    match: string
    source: string
    time?: string
}

function mergeEvents(prev: TrafficEvent[], incoming: TrafficEvent[]): TrafficEvent[] {
    if (incoming.length === 0) return prev
    const newItems = [...incoming].reverse()
    const nextMap = new Map<string, TrafficEvent>()
    for (const r of newItems) if (!nextMap.has(r._uid)) nextMap.set(r._uid, r)
    for (const r of prev) if (!nextMap.has(r._uid)) nextMap.set(r._uid, r)
    const merged = Array.from(nextMap.values())
    merged.sort((a, b) => (b.id || 0) - (a.id || 0))
    return merged.length > MAX_REQUESTS ? merged.slice(0, MAX_REQUESTS) : merged
}

export function useTrafficFlow(onInterceptState?: (state: { enabled: boolean; requestBreakpoint?: boolean; responseBreakpoint?: boolean }) => void) {
    const [isConnected, setIsConnected] = useState(false)
    const [isLive, setIsLive] = useState(true)
    const [requests, setRequests] = useState<TrafficEvent[]>([])
    const [intercepts, setIntercepts] = useState<TrafficEvent[]>([])
    const [telemetry, setTelemetry] = useState<TelemetryEvent | null>(null)
    const [bufferedCount, setBufferedCount] = useState(0)
    const [logs, setLogs] = useState<string[]>([])
    const [titusAlerts, setTitusAlerts] = useState<TitusAlert[]>([])

    const isLiveRef = useRef(true)
    const pendingLive = useRef<TrafficEvent[]>([])
    const pendingBuf = useRef<TrafficEvent[]>([])
    const wsRef = useRef<WebSocket | null>(null)
    const onInterceptStateRef = useRef(onInterceptState)
    onInterceptStateRef.current = onInterceptState

    const flushBuffer = useCallback(() => {
        const buf = pendingBuf.current
        pendingBuf.current = []
        setBufferedCount(0)
        if (buf.length > 0) {
            setRequests(prev => mergeEvents(prev, buf))
        }
    }, [])

    const handleSetIsLive = useCallback((val: boolean) => {
        isLiveRef.current = val
        setIsLive(val)
        if (val && pendingBuf.current.length > 0) {
            const buf = pendingBuf.current
            pendingBuf.current = []
            setBufferedCount(0)
            setRequests(prev => mergeEvents(prev, buf))
        }
    }, [])

    const clearHistoryState = useCallback(() => {
        pendingLive.current = []
        pendingBuf.current = []
        setRequests([])
        setIntercepts([])
        setBufferedCount(0)
    }, [])

    const deleteRequestsFromState = useCallback((uidSet: Set<string>) => {
        pendingLive.current = pendingLive.current.filter(r => !uidSet.has(r._uid))
        pendingBuf.current = pendingBuf.current.filter(r => !uidSet.has(r._uid))
        setRequests(prev => prev.filter(r => !uidSet.has(r._uid)))
    }, [])

    // ── WebSocket Logic ──────────────────────────────────────────────────────
    useEffect(() => {
        let reconnectTimer: ReturnType<typeof setTimeout>
        let unmounted = false

        function routeTrafficEvent(req: TrafficEvent) {
            const isPendingIntercept = req.source === "intercept"
            if (isPendingIntercept) {
                // Keep BOTH paused requests (status_code === 0) AND paused responses (status_code > 0) in Intercept queue
                setIntercepts(prev => {
                    if (prev.find(r => r._uid === req._uid)) return prev.map(r => r._uid === req._uid ? req : r)
                    return [req, ...prev]
                })
            } else {
                // Completed event: remove from pending intercepts if it was previously intercepted
                setIntercepts(prev => prev.some(r => r._uid === req._uid) ? prev.filter(r => r._uid !== req._uid) : prev)
                if (isLiveRef.current) pendingLive.current.push(req)
                else pendingBuf.current.push(req)
            }
        }

        function connect() {
            if (unmounted) return
            try { wsRef.current = new WebSocket('ws://127.0.0.1:8000/ws') }
            catch {
                reconnectTimer = setTimeout(connect, 2000)
                return
            }

            const ws = wsRef.current
            ws.binaryType = "arraybuffer"

            ws.onopen = () => setIsConnected(true)
            ws.onclose = () => {
                setIsConnected(false)
                if (!unmounted) reconnectTimer = setTimeout(connect, 2000)
            }
            ws.onerror = () => {}

            ws.onmessage = (event) => {
                try {
                    if (event.data instanceof ArrayBuffer) {
                        const batch = traffic.WSBatch.decode(new Uint8Array(event.data))
                        batch.events.forEach((d: any) => {
                            const req: TrafficEvent = {
                                _uid: d.uid,
                                id: Number(d.id),
                                time: d.time || '',
                                tool: d.tool || '',
                                method: d.method || '',
                                host: d.host || '',
                                path: d.path || '',
                                query: d.query || '',
                                param_count: 0,
                                status_code: Number(d.statusCode) || 0,
                                size: Number(d.size) || 0,
                                request_size: Number(d.requestSize) || 0,
                                latency: Number(d.latency) || 0,
                                mime_type: d.mimeType || '',
                                tls: !!d.tls,
                                protocol: d.protocol || '',
                                lport: Number(d.lport) || null,
                                rport: Number(d.rport) || null,
                                source_ip: d.sourceIp || null,
                                server_ip: d.serverIp || null,
                                has_cookie: !!d.hasCookie,
                                extension: d.extension || '',
                                source: d.source || '',
                                length: Number(d.length) || 0,
                                payload_request_size: Number(d.payloadRequestSize) || 0,
                                payload_response_size: Number(d.payloadResponseSize) || 0,
                                headers_size: Number(d.headersSize) || 0,
                                title: d.title || '',
                                tls_issuer: d.tlsIssuer || '',
                                set_cookies: Number(d.setCookies) || 0,
                                start_time: d.startTime || '',
                                end_time: d.endTime || '',
                                req_headers_size: Number(d.reqHeadersSize) || 0,
                                res_headers_size: Number(d.resHeadersSize) || 0,
                                url_length: Number(d.urlLength) || 0,
                                request_raw: d.requestRaw || '',
                                response_raw: d.responseRaw || '',
                            }
                            routeTrafficEvent(req)
                        })
                        return
                    }

                    const msg = JSON.parse(event.data as string)
                    if (msg.type === 'new_traffic') {
                        const req: TrafficEvent = { ...msg.data, _uid: msg.data._uid || msg.data.uid || crypto.randomUUID() }
                        routeTrafficEvent(req)
                    } else if (msg.type === 'new_traffic_batch') {
                        const items: TrafficEvent[] = (msg.data as any[]).map(
                            (d: any) => ({ ...d, _uid: d._uid || d.uid || crypto.randomUUID() } as TrafficEvent)
                        )
                        if (isLiveRef.current) pendingLive.current.push(...items)
                        else pendingBuf.current.push(...items)
                    } else if (msg.type === 'intercept_removed') {
                        const uid = msg.data as string
                        setIntercepts(prev => prev.filter(r => r._uid !== uid))
                    } else if (msg.type === 'intercept_state' && msg.data) {
                        onInterceptStateRef.current?.(msg.data)
                    } else if (msg.type === 'history_cleared') {
                        clearHistoryState()
                    } else if (msg.type === 'telemetry') {
                        setTelemetry(msg.data as TelemetryEvent)
                    } else if (msg.type === 'log' && typeof msg.data === 'string') {
                        setLogs(prev => {
                            const next = [...prev, msg.data as string]
                            return next.length > MAX_LOGS ? next.slice(next.length - MAX_LOGS) : next
                        })
                    } else if (msg.type === 'titus_alert' && msg.data) {
                        setTitusAlerts(prev => [msg.data as TitusAlert, ...prev].slice(0, MAX_ALERTS))
                    }
                } catch { /* ignore */ }
            }
        }

        connect()
        return () => {
            unmounted = true
            clearTimeout(reconnectTimer)
            wsRef.current?.close()
        }
    }, [clearHistoryState])

    // ── Flush Timer ──────────────────────────────────────────────────────────
    useEffect(() => {
        const id = setInterval(() => {
            const live = pendingLive.current
            if (live.length > 0) {
                pendingLive.current = []
                setRequests(prev => mergeEvents(prev, live))
            }
            // Keep pendingBuf intact while paused; only reflect its count
            const bufLen = pendingBuf.current.length
            setBufferedCount(prev => (prev !== bufLen ? bufLen : prev))
        }, FLUSH_INTERVAL_MS)
        return () => clearInterval(id)
    }, [])

    return {
        isConnected,
        isLive,
        setIsLive: handleSetIsLive,
        requests,
        setRequests,
        intercepts,
        setIntercepts,
        telemetry,
        bufferedCount,
        flushBuffer,
        clearHistoryState,
        deleteRequestsFromState,
        logs,
        setLogs,
        titusAlerts,
        setTitusAlerts,
        wsRef
    }
}
