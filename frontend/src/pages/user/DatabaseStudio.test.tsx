import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import DatabaseStudio from './DatabaseStudio'
import { databaseAPI } from '../../services/api'
import { useStudio } from '@/components/database-studio/StudioContext'

const mockT = (key: string) => key

vi.mock('@/lib/useTranslation', () => ({
  default: () => ({ t: mockT }),
}))

vi.mock('../../services/api', () => ({
  databaseAPI: {
    getOverview: vi.fn(),
    getCredentials: vi.fn(),
    getSchema: vi.fn(),
    listBackups: vi.fn(),
    getMetrics: vi.fn(),
    updateStatus: vi.fn(),
  },
}))

vi.mock('@/components/database-studio/StudioDashboardTab', () => ({
  StudioDashboardTab: () => {
    const { metrics, metricsStatus } = useStudio()
    return (
      <div>
        <div>Dashboard loaded</div>
        <div data-testid="metrics-status">{metricsStatus}</div>
        <div data-testid="metrics-connections">
          {metrics ? String(metrics.active_connections) : 'none'}
        </div>
        <div data-testid="metrics-size">
          {metrics ? String(metrics.size_kb) : 'none'}
        </div>
      </div>
    )
  },
}))

vi.mock('@/components/database-studio/StudioTablesTab', () => ({
  StudioTablesTab: () => <div>Tables loaded</div>,
}))

vi.mock('@/components/database-studio/StudioStructureTab', () => ({
  StudioStructureTab: () => <div>Structure loaded</div>,
}))

vi.mock('@/components/database-studio/StudioQueryTab', () => ({
  StudioQueryTab: () => <div>Query loaded</div>,
}))

vi.mock('@/components/database-studio/StudioBackupsTab', () => ({
  StudioBackupsTab: () => <div>Backups loaded</div>,
}))

describe('DatabaseStudio', () => {
  afterEach(() => {
    vi.clearAllMocks()
  })

  it('loads managed database metadata without revealing credentials', async () => {
    vi.mocked(databaseAPI.getOverview).mockResolvedValue({
      data: {
        engine: 'mysql',
        status: 'active',
        database: 'app_db',
        username: 'app_user',
        host: 'paas-mysql',
        port: 3306,
      },
    })
    vi.mocked(databaseAPI.getSchema).mockResolvedValue({ data: { tables: [] } })
    vi.mocked(databaseAPI.listBackups).mockResolvedValue({ data: { backups: [] } })
    vi.mocked(databaseAPI.getMetrics).mockResolvedValue({ data: {} })

    render(
      <MemoryRouter initialEntries={['/projects/project-1/database']}>
        <Routes>
          <Route path="/projects/:id/database" element={<DatabaseStudio />} />
        </Routes>
      </MemoryRouter>,
    )

    await waitFor(() => expect(screen.getByText('Dashboard loaded')).toBeInTheDocument())

    expect(databaseAPI.getOverview).toHaveBeenCalledWith('project-1')
    expect(databaseAPI.getCredentials).not.toHaveBeenCalled()
  })

  it('shows a retry state instead of blank fallback credentials after loading fails', async () => {
    vi.mocked(databaseAPI.getOverview).mockRejectedValue(new Error('offline'))

    render(
      <MemoryRouter initialEntries={['/projects/project-1/database']}>
        <Routes>
          <Route path="/projects/:id/database" element={<DatabaseStudio />} />
        </Routes>
      </MemoryRouter>,
    )

    await waitFor(() => expect(screen.getByText('databaseStudio.errors.connectFailed')).toBeInTheDocument())
    expect(screen.queryByText('Dashboard loaded')).not.toBeInTheDocument()
  })

  it('clears stale metrics on failed poll, handles partial null response, and recovers to real 0 on next successful poll', async () => {
    vi.mocked(databaseAPI.getOverview).mockResolvedValue({
      data: {
        engine: 'postgresql',
        status: 'active',
        database: 'app_db',
        username: 'app_user',
        host: 'paas-postgres',
        port: 5432,
      },
    } as never)
    vi.mocked(databaseAPI.getSchema).mockResolvedValue({ data: { tables: [] } } as never)
    vi.mocked(databaseAPI.listBackups).mockResolvedValue({ data: { backups: [] } } as never)

    vi.mocked(databaseAPI.getMetrics)
      .mockResolvedValueOnce({ data: { active_connections: 4, size_kb: 512 } } as never)
      .mockRejectedValueOnce(new Error('metrics endpoint 500'))
      .mockResolvedValueOnce({ data: { active_connections: null, size_kb: 2048 } } as never)
      .mockResolvedValueOnce({ data: { active_connections: 0, size_kb: 1024 } } as never)

    render(
      <MemoryRouter initialEntries={['/projects/project-1/database']}>
        <Routes>
          <Route path="/projects/:id/database" element={<DatabaseStudio />} />
        </Routes>
      </MemoryRouter>,
    )

    // Poll 1: valid metrics
    await waitFor(() => expect(screen.getByTestId('metrics-status')).toHaveTextContent('ready'))
    expect(screen.getByTestId('metrics-connections')).toHaveTextContent('4')
    expect(screen.getByTestId('metrics-size')).toHaveTextContent('512')

    const syncBtn = screen.getByRole('button', { name: 'databaseStudio.dashboard.actions.syncState' })

    // Poll 2: HTTP error clears stale metrics without crashing studio
    fireEvent.click(syncBtn)
    await waitFor(() => expect(screen.getByTestId('metrics-status')).toHaveTextContent('error'))
    expect(screen.getByTestId('metrics-connections')).toHaveTextContent('none')
    expect(screen.getByTestId('metrics-size')).toHaveTextContent('none')

    // Poll 3: partial HTTP 200 (active_connections: null, valid size_kb)
    fireEvent.click(syncBtn)
    await waitFor(() => expect(screen.getByTestId('metrics-status')).toHaveTextContent('ready'))
    expect(screen.getByTestId('metrics-connections')).toHaveTextContent('null')
    expect(screen.getByTestId('metrics-size')).toHaveTextContent('2048')

    // Poll 4: recovers to real 0 active_connections
    fireEvent.click(syncBtn)
    await waitFor(() => expect(screen.getByTestId('metrics-connections')).toHaveTextContent('0'))
    expect(screen.getByTestId('metrics-status')).toHaveTextContent('ready')
    expect(screen.getByTestId('metrics-size')).toHaveTextContent('1024')
  })
})
