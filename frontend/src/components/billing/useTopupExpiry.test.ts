import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { useTopupExpiryMap, type TopupExpirySource } from './useTopupExpiry'

describe('useTopupExpiryMap', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('preserves anchored server_time offset when a row is filtered out and shown again', () => {
    const serverBaseMs = Date.parse('2026-12-30T15:00:00Z')
    const clientBaseMs = serverBaseMs + 5 * 60 * 1000
    vi.setSystemTime(clientBaseMs)

    const row: TopupExpirySource = {
      id: 101,
      status: 'pending',
      expires_at: new Date(serverBaseMs + 60_000).toISOString(),
      server_time: new Date(serverBaseMs).toISOString(),
    }

    const { result, rerender } = renderHook(
      ({ topups }: { topups: TopupExpirySource[] }) => useTopupExpiryMap(topups, 'en'),
      { initialProps: { topups: [row] } },
    )

    expect(result.current.getExpiryState(row)?.countdown).toBe('01:00')

    // Filter row away and advance time by 20 seconds
    rerender({ topups: [] })
    act(() => {
      vi.advanceTimersByTime(20_000)
    })

    // Show the exact same row again — countdown must continue from 00:40, NOT restart at 01:00
    rerender({ topups: [row] })
    expect(result.current.getExpiryState(row)?.countdown).toBe('00:40')
  })
})
