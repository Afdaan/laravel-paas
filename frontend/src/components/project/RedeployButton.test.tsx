import { describe, expect, it, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { RedeployButton } from './RedeployButton'
import { projectsAPI } from '../../services/api'

vi.mock('../../lib/useTranslation', () => ({
  default: () => ({ t: (key: string) => key }),
}))

vi.mock('../../services/api', () => ({
  projectsAPI: {
    redeploy: vi.fn(),
  },
}))

vi.mock('sonner', () => ({
  toast: {
    promise: vi.fn(),
    message: vi.fn(),
  },
}))

describe('RedeployButton confirmation safeguards', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('does not redeploy before confirm and sends cached redeploy once on confirm', async () => {
    vi.mocked(projectsAPI.redeploy).mockResolvedValue({
      status: 202,
      data: { job_id: 'job-redeploy-1' },
    } as never)

    render(
      <RedeployButton
        projectId="proj-1"
        status="running"
        deploymentStatus="completed"
        showOptions={false}
      />,
    )

    fireEvent.click(screen.getByRole('button', { name: 'projectDetail.actions.redeploy' }))
    expect(projectsAPI.redeploy).not.toHaveBeenCalled()
    expect(screen.getByText('projectDetail.messages.redeployConfirm')).toBeInTheDocument()

    // Cancel sends no request
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }))
    expect(projectsAPI.redeploy).not.toHaveBeenCalled()

    // Reopen and confirm
    fireEvent.click(screen.getByRole('button', { name: 'projectDetail.actions.redeploy' }))
    const confirmButtons = screen.getAllByRole('button', { name: 'projectDetail.actions.redeploy' })
    const modalConfirmBtn = confirmButtons[confirmButtons.length - 1]
    fireEvent.click(modalConfirmBtn)

    await waitFor(() => {
      expect(projectsAPI.redeploy).toHaveBeenCalledTimes(1)
    })
    expect(projectsAPI.redeploy).toHaveBeenCalledWith('proj-1', false)
  })

  it('opens split dropdown menu with both Redeploy and Clean Redeploy options, cancels cleanly, and confirms each action once', async () => {
    vi.mocked(projectsAPI.redeploy).mockResolvedValue({
      status: 202,
      data: { job_id: 'job-clean-1' },
    } as never)

    render(
      <RedeployButton
        projectId="proj-1"
        status="running"
        deploymentStatus="completed"
        showOptions
      />,
    )

    // Click chevron trigger — opens menu with both options and descriptions, no confirmation yet
    const menuTrigger = screen.getByRole('button', { name: 'projectDetail.actions.redeployOptions' })
    fireEvent.click(menuTrigger)

    expect(screen.queryByText('projectDetail.messages.redeployConfirm')).not.toBeInTheDocument()
    expect(screen.queryByText('projectDetail.messages.redeployCleanConfirm')).not.toBeInTheDocument()

    const cachedItem = await screen.findByText('projectDetail.actions.redeployFast')
    expect(screen.getByText('projectDetail.actions.redeployFastDesc')).toBeInTheDocument()
    expect(screen.getByText('projectDetail.actions.redeployClean')).toBeInTheDocument()
    expect(screen.getByText('projectDetail.actions.redeployCleanDesc')).toBeInTheDocument()
    expect(document.querySelector('[data-slot="dropdown-menu-separator"]')).toBeNull()

    // Selecting Redeploy from menu opens cached confirmation; cancelling sends no request
    fireEvent.click(cachedItem)
    expect(projectsAPI.redeploy).not.toHaveBeenCalled()
    expect(screen.getByText('projectDetail.messages.redeployConfirm')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }))
    expect(projectsAPI.redeploy).not.toHaveBeenCalled()

    // Reopen menu, choose Clean Redeploy, cancel sends no request, then confirm sends clean=true once
    fireEvent.click(menuTrigger)
    const cleanItem = await screen.findByText('projectDetail.actions.redeployClean')
    fireEvent.click(cleanItem)

    expect(projectsAPI.redeploy).not.toHaveBeenCalled()
    expect(screen.getByText('projectDetail.messages.redeployCleanConfirm')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }))
    expect(projectsAPI.redeploy).not.toHaveBeenCalled()

    fireEvent.click(menuTrigger)
    fireEvent.click(await screen.findByText('projectDetail.actions.redeployClean'))
    fireEvent.click(screen.getByRole('button', { name: 'projectDetail.actions.redeployClean' }))

    await waitFor(() => {
      expect(projectsAPI.redeploy).toHaveBeenCalledTimes(1)
    })
    expect(projectsAPI.redeploy).toHaveBeenCalledWith('proj-1', true)
  })

  it('closes stale confirmation if project becomes locked while dialog is open', () => {
    const { rerender } = render(
      <RedeployButton
        projectId="proj-1"
        status="running"
        deploymentStatus="completed"
        showOptions={false}
      />,
    )

    fireEvent.click(screen.getByRole('button', { name: 'projectDetail.actions.redeploy' }))
    expect(screen.getByText('projectDetail.messages.redeployConfirm')).toBeInTheDocument()

    rerender(
      <RedeployButton
        projectId="proj-1"
        status="building"
        deploymentStatus="building"
        showOptions={false}
      />,
    )

    expect(screen.queryByText('projectDetail.messages.redeployConfirm')).not.toBeInTheDocument()
    expect(projectsAPI.redeploy).not.toHaveBeenCalled()
  })
})
