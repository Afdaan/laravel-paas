import { describe, expect, it, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, fireEvent } from '@testing-library/react'
import { RestartButton } from './RestartButton'
import { projectsAPI } from '../../services/api'
import { toast } from 'sonner'

vi.mock('../../lib/useTranslation', () => ({
  default: () => ({ t: (key: string) => key }),
}))

vi.mock('../../services/api', () => ({
  projectsAPI: {
    restart: vi.fn(),
  },
}))

vi.mock('sonner', () => ({
  toast: {
    promise: vi.fn(),
    error: vi.fn(),
  },
}))

vi.mock('../ConfirmationModal', () => ({
  default: ({
    isOpen,
    onConfirm,
    confirmText,
  }: {
    isOpen: boolean
    onConfirm: () => void
    confirmText: string
  }) =>
    isOpen ? (
      <button type="button" onClick={onConfirm}>
        confirm:{confirmText}
      </button>
    ) : null,
}))

describe('RestartButton', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('queues restart on HTTP 202, passes job_id to onQueued, and calls onSuccess', async () => {
    const onStarted = vi.fn()
    const onQueued = vi.fn()
    const onSuccess = vi.fn()

    vi.mocked(projectsAPI.restart).mockResolvedValue({
      status: 202,
      data: { job_id: 'job-restart-123', message: 'Restart queued' },
    } as never)

    render(
      <RestartButton
        projectId="proj-1"
        status="running"
        deploymentStatus="completed"
        onStarted={onStarted}
        onQueued={onQueued}
        onSuccess={onSuccess}
      />,
    )

    fireEvent.click(screen.getByRole('button', { name: 'projectDetail.actions.restart' }))
    fireEvent.click(screen.getByRole('button', { name: 'confirm:projectDetail.actions.restart' }))

    await waitFor(() => {
      expect(onSuccess).toHaveBeenCalledTimes(1)
    })

    expect(onStarted).toHaveBeenCalledTimes(1)
    expect(onQueued).toHaveBeenCalledWith({ jobId: 'job-restart-123' })
    expect(toast.promise).toHaveBeenCalledWith(
      expect.any(Promise),
      expect.objectContaining({
        loading: 'common.loading',
        success: 'projectDetail.actions.restartStarted',
        error: expect.any(Function),
      }),
    )
  })

  it('maps 409 busy, 503 publish failure, and 402 billing errors via toast.promise and invokes onError', async () => {
    const onError = vi.fn()
    const busyError = { response: { status: 409, data: { error: 'busy' } } }

    vi.mocked(projectsAPI.restart).mockRejectedValue(busyError)

    render(
      <RestartButton
        projectId="proj-1"
        status="running"
        onError={onError}
      />,
    )

    fireEvent.click(screen.getByRole('button', { name: 'projectDetail.actions.restart' }))
    fireEvent.click(screen.getByRole('button', { name: 'confirm:projectDetail.actions.restart' }))

    await waitFor(() => {
      expect(onError).toHaveBeenCalledWith(busyError)
    })

    const toastConfig = vi.mocked(toast.promise).mock.calls[0][1] as {
      error: (err: unknown) => string
    }
    expect(toastConfig.error(busyError)).toBe('projectDetail.messages.actionBusy')
    expect(toastConfig.error({ response: { status: 503 } })).toBe('projectDetail.messages.actionPublishFailed')
    expect(toastConfig.error({ response: { status: 402, data: { code: 'BILLING_PAYMENT_DUE' } } })).toBe('projectDetail.messages.billingPaymentDue')
    expect(toastConfig.error({ response: { status: 404 } })).toBe('projectDetail.messages.restartUnavailable')
  })

  it('disables button when project is stopped, starting, or has active deployment', () => {
    const { rerender } = render(
      <RestartButton projectId="proj-1" status="stopped" />,
    )
    expect(screen.getByRole('button', { name: 'projectDetail.actions.restart' })).toBeDisabled()

    rerender(<RestartButton projectId="proj-1" status="starting" />)
    expect(screen.getByRole('button', { name: 'projectDetail.actions.restart' })).toBeDisabled()

    rerender(<RestartButton projectId="proj-1" status="running" deploymentStatus="queued" />)
    expect(screen.getByRole('button', { name: 'projectDetail.actions.restart' })).toBeDisabled()
  })

  it('closes stale confirmation and sends no request if project becomes stopped while open', () => {
    const { rerender } = render(
      <RestartButton projectId="proj-1" status="running" deploymentStatus="completed" />,
    )

    fireEvent.click(screen.getByRole('button', { name: 'projectDetail.actions.restart' }))
    expect(screen.getByRole('button', { name: 'confirm:projectDetail.actions.restart' })).toBeInTheDocument()

    rerender(<RestartButton projectId="proj-1" status="stopped" deploymentStatus="completed" />)
    expect(screen.queryByRole('button', { name: 'confirm:projectDetail.actions.restart' })).not.toBeInTheDocument()
    expect(projectsAPI.restart).not.toHaveBeenCalled()
  })
})
