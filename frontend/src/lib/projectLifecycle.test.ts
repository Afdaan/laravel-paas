import { describe, expect, it } from 'vitest'
import {
  getProjectLifecycleErrorMessage,
  getProjectLifecycleQueuedMessageKey,
  isProjectLifecycleBusyError,
} from './projectLifecycle'

const t = (key: string) => key

describe('projectLifecycle helpers', () => {
  it('returns queued translation keys for start, stop, and restart', () => {
    expect(getProjectLifecycleQueuedMessageKey('start')).toBe('projectDetail.actions.startStarted')
    expect(getProjectLifecycleQueuedMessageKey('stop')).toBe('projectDetail.actions.stopStarted')
    expect(getProjectLifecycleQueuedMessageKey('restart')).toBe('projectDetail.actions.restartStarted')
  })

  it('detects 409 busy responses', () => {
    expect(isProjectLifecycleBusyError({ response: { status: 409 } })).toBe(true)
    expect(isProjectLifecycleBusyError({ response: { status: 503 } })).toBe(false)
    expect(isProjectLifecycleBusyError(new Error('network'))).toBe(false)
  })

  it('maps 402 billing payment due errors', () => {
    expect(
      getProjectLifecycleErrorMessage(
        { response: { status: 402, data: { code: 'BILLING_PAYMENT_DUE' } } },
        'start',
        t,
      ),
    ).toBe('projectDetail.messages.billingPaymentDue')
  })

  it('maps 503 billing gate unavailable separately from publish failure', () => {
    expect(
      getProjectLifecycleErrorMessage(
        { response: { status: 503, data: { code: 'BILLING_GATE_UNAVAILABLE' } } },
        'restart',
        t,
      ),
    ).toBe('projectDetail.messages.billingUnavailable')

    expect(
      getProjectLifecycleErrorMessage(
        { response: { status: 503, data: { error: 'queue unavailable' } } },
        'restart',
        t,
      ),
    ).toBe('projectDetail.messages.actionPublishFailed')
  })

  it('maps 409 busy, 404 unavailable per action, and generic fallback', () => {
    expect(
      getProjectLifecycleErrorMessage({ response: { status: 409 } }, 'stop', t),
    ).toBe('projectDetail.messages.actionBusy')

    expect(
      getProjectLifecycleErrorMessage({ response: { status: 404 } }, 'start', t),
    ).toBe('projectDetail.messages.startUnavailable')
    expect(
      getProjectLifecycleErrorMessage({ response: { status: 404 } }, 'stop', t),
    ).toBe('projectDetail.messages.stopUnavailable')
    expect(
      getProjectLifecycleErrorMessage({ response: { status: 404 } }, 'restart', t),
    ).toBe('projectDetail.messages.restartUnavailable')

    expect(
      getProjectLifecycleErrorMessage({ response: { status: 500 } }, 'restart', t),
    ).toBe('common.error')
  })
})
