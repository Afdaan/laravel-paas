import { useEffect, useMemo, useRef, useState } from 'react'

export type TopupExpirySource = {
  id: number
  status: string
  expires_at?: string
  server_time?: string
}

export type TopupExpiryState = {
  expiresAtMs: number
  remainingMs: number
  isExpired: boolean
  countdown: string
  deadlineWib: string
}

const MAX_CACHED_SERVER_TIMES = 100

export function parseTimestampMs(value?: string): number | null {
  if (!value) return null
  const ms = Date.parse(value)
  return Number.isFinite(ms) ? ms : null
}

export function isDuitkuPastDeadline(data: { expires_at?: string; server_time?: string }): boolean {
  const expiresMs = parseTimestampMs(data.expires_at)
  if (expiresMs === null) return false
  const serverMs = parseTimestampMs(data.server_time)
  return expiresMs <= (serverMs ?? Date.now())
}

export function formatCountdown(remainingMs: number): string {
  const totalSeconds = Math.max(0, Math.ceil(remainingMs / 1000))
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  const mm = String(minutes).padStart(2, '0')
  const ss = String(seconds).padStart(2, '0')
  if (hours > 0) {
    return `${String(hours).padStart(2, '0')}:${mm}:${ss}`
  }
  return `${mm}:${ss}`
}

function recordServerOffset(cache: Map<string, number>, serverTime?: string) {
  if (!serverTime || cache.has(serverTime)) return
  const serverMs = parseTimestampMs(serverTime)
  if (serverMs === null) return
  if (cache.size >= MAX_CACHED_SERVER_TIMES) {
    const oldestKey = cache.keys().next().value
    if (oldestKey !== undefined) {
      cache.delete(oldestKey)
    }
  }
  cache.set(serverTime, serverMs - Date.now())
}

/**
 * Tracks live countdown and WIB deadline state for Duitku topups.
 * Retains anchored server_time offsets in a bounded cache so filtering or
 * paginating away and back never restarts a row's countdown, and syncs
 * immediately when returning to an inactive tab.
 */
export function useTopupExpiryMap(
  topups: TopupExpirySource[],
  language: string,
) {
  const locale = language === 'id' ? 'id-ID' : 'en-US'
  const offsetsRef = useRef<Map<string, number>>(new Map())
  const [, setTick] = useState(0)

  for (const topup of topups) {
    if (topup.expires_at) {
      recordServerOffset(offsetsRef.current, topup.server_time)
    }
  }

  const getRemainingMs = (topup: TopupExpirySource, clientNowMs: number): number | null => {
    const expiresAtMs = parseTimestampMs(topup.expires_at)
    if (expiresAtMs === null) return null
    const offsetMs = topup.server_time ? (offsetsRef.current.get(topup.server_time) ?? 0) : 0
    return Math.max(0, expiresAtMs - (clientNowMs + offsetMs))
  }

  const nowMs = Date.now()
  let hasPendingWithExpiry = false
  let hasActivePendingCountdown = false
  for (const topup of topups) {
    if (topup.status !== 'pending') continue
    const remainingMs = getRemainingMs(topup, nowMs)
    if (remainingMs === null) continue
    hasPendingWithExpiry = true
    if (remainingMs > 0) {
      hasActivePendingCountdown = true
    }
  }

  useEffect(() => {
    if (!hasActivePendingCountdown) return
    const timer = window.setInterval(() => setTick((value) => value + 1), 1000)
    return () => window.clearInterval(timer)
  }, [hasActivePendingCountdown])

  useEffect(() => {
    if (!hasPendingWithExpiry) return
    const syncClock = () => setTick((value) => value + 1)
    document.addEventListener('visibilitychange', syncClock)
    window.addEventListener('focus', syncClock)
    return () => {
      document.removeEventListener('visibilitychange', syncClock)
      window.removeEventListener('focus', syncClock)
    }
  }, [hasPendingWithExpiry])

  const deadlineFormatter = useMemo(
    () =>
      new Intl.DateTimeFormat(locale, {
        day: 'numeric',
        month: 'short',
        year: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
        timeZone: 'Asia/Jakarta',
      }),
    [locale],
  )

  const getExpiryState = (topup: TopupExpirySource): TopupExpiryState | null => {
    const expiresAtMs = parseTimestampMs(topup.expires_at)
    if (expiresAtMs === null) return null
    const remainingMs = getRemainingMs(topup, Date.now()) ?? 0
    return {
      expiresAtMs,
      remainingMs,
      isExpired: remainingMs <= 0,
      countdown: formatCountdown(remainingMs),
      deadlineWib: `${deadlineFormatter.format(new Date(expiresAtMs))} WIB`,
    }
  }

  const isExpiredNow = (topup: TopupExpirySource): boolean => {
    const remainingMs = getRemainingMs(topup, Date.now())
    return remainingMs !== null && remainingMs <= 0
  }

  const forceSync = () => setTick((value) => value + 1)

  return { getExpiryState, isExpiredNow, forceSync }
}
