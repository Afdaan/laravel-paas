import { describe, expect, it, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import UserProjectDetail from './ProjectDetail'
import { projectsAPI } from '../../services/api'
import type { Project } from '../../types'

const mockNavigate = vi.fn()

vi.mock('react-router-dom', async () => {
  const actual = await vi.importActual<typeof import('react-router-dom')>('react-router-dom')
  return {
    ...actual,
    useNavigate: () => mockNavigate,
  }
})

const mockT = (key: string) => key

vi.mock('../../lib/useTranslation', () => ({
  default: () => ({ t: mockT }),
}))

vi.mock('@/lib/useTranslation', () => ({
  default: () => ({ t: mockT }),
}))

let capturedPollCallback: (() => void) | null = null

vi.mock('@/lib/usePolling', () => ({
  usePolling: (cb: () => void, interval: number | null) => {
    if (interval === 5000 && !capturedPollCallback) {
      capturedPollCallback = cb
    }
  },
}))

vi.mock('sonner', () => ({
  toast: {
    promise: vi.fn(),
    success: vi.fn(),
    error: vi.fn(),
    message: vi.fn(),
  },
}))

vi.mock('../../services/api', () => ({
  projectsAPI: {
    get: vi.fn(),
    start: vi.fn(),
    stop: vi.fn(),
    restart: vi.fn(),
    redeploy: vi.fn(),
    delete: vi.fn(),
    listBranches: vi.fn(),
    getDeploymentEvents: vi.fn(),
    logs: vi.fn(),
    stats: vi.fn(),
  },
  githubAPI: {
    listInstallations: vi.fn(),
    listRepositories: vi.fn(),
    listBranches: vi.fn(),
  },
}))

vi.mock('../../components/project/detail/OverviewTab', () => ({
  OverviewTab: () => <div data-testid="overview-tab" />,
}))
vi.mock('../../components/project/detail/LogsTab', () => ({
  LogsTab: () => <div data-testid="logs-tab" />,
}))
vi.mock('../../components/project/detail/BuildTab', () => ({
  BuildTab: () => <div data-testid="build-tab" />,
}))
vi.mock('../../components/project/detail/DomainsTab', () => ({
  DomainsTab: () => <div data-testid="domains-tab" />,
}))
vi.mock('../../components/project/detail/SettingsTab', () => ({
  SettingsTab: () => <div data-testid="settings-tab" />,
}))
vi.mock('../../components/project/EnvironmentEditor', () => ({
  EnvironmentEditor: () => <div />,
}))
vi.mock('../../components/project/ProjectConsole', () => ({
  default: () => <div />,
}))
vi.mock('../../components/project/RuntimeTab', () => ({
  RuntimeTab: () => <div />,
}))
vi.mock('./DatabaseStudio', () => ({
  default: () => <div />,
}))

function createProject(overrides: Partial<Project> = {}): Project {
  return {
    id: 1,
    uid: 'proj-123',
    user_id: 1,
    name: 'Demo App',
    repository_url: 'https://github.com/example/demo',
    branch: 'main',
    php_version: '8.3',
    port: 8000,
    status: 'running',
    subdomain: 'demo',
    framework: 'Laravel',
    deployment_status: 'completed',
    created_at: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

function renderProjectDetail() {
  return render(
    <MemoryRouter initialEntries={['/projects/proj-123']}>
      <Routes>
        <Route path="/projects/:uid" element={<UserProjectDetail />} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('ProjectDetail header action confirmations', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    capturedPollCallback = null
    vi.mocked(projectsAPI.listBranches).mockResolvedValue({ data: { branches: ['main'] } } as never)
    vi.mocked(projectsAPI.getDeploymentEvents).mockResolvedValue({ data: [] } as never)
    vi.mocked(projectsAPI.stats).mockResolvedValue({ data: null } as never)
  })

  it('requires confirmation before stopping a running project and calls stop once on confirm', async () => {
    vi.mocked(projectsAPI.get).mockResolvedValue({ data: createProject({ status: 'running' }) } as never)
    vi.mocked(projectsAPI.stop).mockResolvedValue({
      status: 202,
      data: { job_id: 'job-stop-1', message: 'Stop queued' },
    } as never)

    renderProjectDetail()

    const stopBtn = await screen.findByRole('button', { name: 'projectDetail.actions.stop' })
    fireEvent.click(stopBtn)

    expect(projectsAPI.stop).not.toHaveBeenCalled()
    expect(screen.getByText('projectDetail.messages.stopConfirm')).toBeInTheDocument()

    // Cancel sends no request
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }))
    expect(projectsAPI.stop).not.toHaveBeenCalled()

    // Reopen and confirm (Stop uses destructive button styling)
    fireEvent.click(stopBtn)
    const confirmBtns = screen.getAllByRole('button', { name: 'projectDetail.actions.stop' })
    const stopConfirmBtn = confirmBtns[confirmBtns.length - 1]
    expect(stopConfirmBtn.className).toContain('text-destructive')
    fireEvent.click(stopConfirmBtn)

    await waitFor(() => {
      expect(projectsAPI.stop).toHaveBeenCalledTimes(1)
    })
    expect(projectsAPI.stop).toHaveBeenCalledWith('proj-123')
  })

  it('requires confirmation before starting a stopped project and calls start once on confirm', async () => {
    vi.mocked(projectsAPI.get).mockResolvedValue({ data: createProject({ status: 'stopped' }) } as never)
    vi.mocked(projectsAPI.start).mockResolvedValue({
      status: 202,
      data: { job_id: 'job-start-1', message: 'Start queued' },
    } as never)

    renderProjectDetail()

    const startBtn = await screen.findByRole('button', { name: 'projectDetail.actions.start' })
    fireEvent.click(startBtn)

    expect(projectsAPI.start).not.toHaveBeenCalled()
    expect(screen.getByText('projectDetail.messages.startConfirm')).toBeInTheDocument()

    const confirmBtns = screen.getAllByRole('button', { name: 'projectDetail.actions.start' })
    const startConfirmBtn = confirmBtns[confirmBtns.length - 1]
    expect(startConfirmBtn.className).not.toContain('text-destructive')
    fireEvent.click(startConfirmBtn)

    await waitFor(() => {
      expect(projectsAPI.start).toHaveBeenCalledTimes(1)
    })
    expect(projectsAPI.start).toHaveBeenCalledWith('proj-123')
  })

  it('preserves delete confirmation safeguards and calls delete once on confirm', async () => {
    vi.mocked(projectsAPI.get).mockResolvedValue({ data: createProject({ status: 'running' }) } as never)
    vi.mocked(projectsAPI.delete).mockResolvedValue({ data: { message: 'deleted' } } as never)

    renderProjectDetail()

    const deleteBtn = await screen.findByRole('button', { name: 'projectDetail.actions.delete' })
    fireEvent.click(deleteBtn)

    expect(projectsAPI.delete).not.toHaveBeenCalled()
    expect(screen.getByText('projectDetail.messages.deleteConfirm')).toBeInTheDocument()

    // Cancel sends no request
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }))
    expect(projectsAPI.delete).not.toHaveBeenCalled()

    // Reopen and confirm
    fireEvent.click(deleteBtn)
    const confirmBtns = screen.getAllByRole('button', { name: 'projectDetail.actions.delete' })
    fireEvent.click(confirmBtns[confirmBtns.length - 1])

    await waitFor(() => {
      expect(projectsAPI.delete).toHaveBeenCalledTimes(1)
    })
    expect(projectsAPI.delete).toHaveBeenCalledWith('proj-123')
    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/projects')
    })
  })

  it('closes stale Stop confirmation if project transitions to stopped while dialog is open', async () => {
    vi.mocked(projectsAPI.get)
      .mockResolvedValueOnce({ data: createProject({ status: 'running' }) } as never)
      .mockResolvedValueOnce({ data: createProject({ status: 'stopped' }) } as never)

    renderProjectDetail()

    const stopBtn = await screen.findByRole('button', { name: 'projectDetail.actions.stop' })
    fireEvent.click(stopBtn)
    expect(screen.getByText('projectDetail.messages.stopConfirm')).toBeInTheDocument()

    // Trigger background poll returning stopped status
    capturedPollCallback?.()

    await waitFor(() => {
      expect(screen.queryByText('projectDetail.messages.stopConfirm')).not.toBeInTheDocument()
    })
    expect(projectsAPI.stop).not.toHaveBeenCalled()
  })
})
