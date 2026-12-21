import { useState, useCallback } from 'react'
import type { Rule } from '@/types/proxy'
import * as api from '@/lib/backend-api'

export function useProxyRules() {
    const [rules, setRules] = useState<Rule[]>([])

    const saveRules = useCallback(async (newRules: Rule[]) => {
        try {
            const res = await api.saveRules(newRules)
            if (res === "Success") setRules(newRules)
        } catch (e) {
            console.error('Failed to save rules:', e)
        }
    }, [])

    return {
        rules,
        setRules,
        saveRules
    }
}
