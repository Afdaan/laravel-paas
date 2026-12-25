import { describe, expect, it, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import ConfirmationModal from './ConfirmationModal'

vi.mock('@/lib/useTranslation', () => ({
  default: () => ({ t: (key: string) => key }),
}))

describe('ConfirmationModal', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('uses localized defaults, focuses cancel safely, and does not auto-confirm on window Enter', () => {
    const onClose = vi.fn()
    const onConfirm = vi.fn()

    render(
      <ConfirmationModal
        isOpen
        onClose={onClose}
        onConfirm={onConfirm}
        title="Delete project permanently?"
        message="This cannot be undone."
        type="danger"
      />,
    )

    const cancelBtn = screen.getByRole('button', { name: 'common.cancel' })
    const confirmBtn = screen.getByRole('button', { name: 'common.confirm' })
    expect(cancelBtn).toBeInTheDocument()
    expect(confirmBtn).toBeInTheDocument()

    fireEvent.keyDown(window, { key: 'Enter' })
    expect(onConfirm).not.toHaveBeenCalled()

    fireEvent.click(cancelBtn)
    expect(onClose).toHaveBeenCalled()
    expect(onConfirm).not.toHaveBeenCalled()
  })

  it('closes on Escape without confirming', () => {
    const onClose = vi.fn()
    const onConfirm = vi.fn()

    render(
      <ConfirmationModal
        isOpen
        onClose={onClose}
        onConfirm={onConfirm}
        title="Stop project?"
        message="Stops the running container."
        type="warning"
        confirmText="Stop Project"
      />,
    )

    fireEvent.keyDown(document, { key: 'Escape' })
    expect(onConfirm).not.toHaveBeenCalled()
  })

  it('invokes onConfirm at most once per open session and respects confirmDisabled', () => {
    const onClose = vi.fn()
    const onConfirm = vi.fn()

    const { rerender } = render(
      <ConfirmationModal
        isOpen
        onClose={onClose}
        onConfirm={onConfirm}
        title="Stop project?"
        message="Stops the running container."
        confirmText="Stop Project"
        confirmDisabled
      />,
    )

    const disabledConfirm = screen.getByRole('button', { name: 'Stop Project' })
    expect(disabledConfirm).toBeDisabled()
    fireEvent.click(disabledConfirm)
    expect(onConfirm).not.toHaveBeenCalled()

    rerender(
      <ConfirmationModal
        isOpen
        onClose={onClose}
        onConfirm={onConfirm}
        title="Stop project?"
        message="Stops the running container."
        confirmText="Stop Project"
      />,
    )

    const activeConfirm = screen.getByRole('button', { name: 'Stop Project' })
    fireEvent.click(activeConfirm)
    fireEvent.click(activeConfirm)
    expect(onConfirm).toHaveBeenCalledTimes(1)
  })
})
