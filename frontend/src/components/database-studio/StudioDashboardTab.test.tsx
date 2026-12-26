import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { StudioProvider, type StudioContextType } from './StudioContext'
import { StudioDashboardTab } from './StudioDashboardTab'

vi.mock('../../services/api', () => ({
  databaseAPI: {
    rotateCredentials: vi.fn(),
    transfer: vi.fn(),
  },
  projectsAPI: {
    listOwn: vi.fn().mockResolvedValue({ data: { data: [] } }),
  },
}))

const mockT = (key: string) => key

function renderDashboard(overrides: Partial<StudioContextType> = {}) {
  const value: StudioContextType = {
    id: 'proj-1',
    dbOverview: {
      id: 1,
      uid: 'db-1',
      project_id: 1,
      engine: 'postgresql',
      version: '16',
      status: 'active',
      name: 'app_db',
      database: 'app_db',
      username: 'app_user',
      host: 'paas-postgres',
      port: 5432,
      storage_allocation: 1024,
      storage_consumption: 0,
      connection_count: 0,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
    schemaData: [],
    backups: [],
    metrics: null,
    metricsStatus: 'loading',
    isActionLoading: false,
    setIsActionLoading: vi.fn(),
    loadStudioData: vi.fn().mockResolvedValue(undefined),
    loadCredentials: vi.fn().mockResolvedValue(''),
    triggerConfirmation: vi.fn(),
    setActiveTab: vi.fn(),
    t: mockT,
    ...overrides,
  }

  return render(
    <StudioProvider value={value}>
      <StudioDashboardTab />
    </StudioProvider>,
  )
}

describe('StudioDashboardTab metrics states', () => {
  it('distinguishes initial loading state from unavailable or zero counts', () => {
    renderDashboard({ metrics: null, metricsStatus: 'loading' })

    expect(screen.getByLabelText('common.loading')).toHaveAttribute('aria-busy', 'true')
    expect(screen.queryByText('databaseStudio.dashboard.activity.unavailable')).not.toBeInTheDocument()
    expect(screen.queryByText('/ 15')).not.toBeInTheDocument()
    expect(screen.queryByTestId('connections-progress')).not.toBeInTheDocument()
  })

  it('shows unavailable without progress bar for null active_connections while preserving valid size_kb', () => {
    renderDashboard({
      metrics: { active_connections: null, size_kb: 2048 },
      metricsStatus: 'ready',
    })

    expect(screen.getByText('databaseStudio.dashboard.activity.unavailable')).toBeInTheDocument()
    expect(screen.queryByText('/ 15')).not.toBeInTheDocument()
    expect(screen.queryByTestId('connections-progress')).not.toBeInTheDocument()
    expect(screen.getByText(/2\.0 MB/)).toBeInTheDocument()
    expect(screen.getByTestId('storage-progress')).toBeInTheDocument()
  })

  it('preserves real 0 active_connections with progress bar', () => {
    renderDashboard({
      metrics: { active_connections: 0, size_kb: 512 },
      metricsStatus: 'ready',
    })

    expect(screen.queryByText('databaseStudio.dashboard.activity.unavailable')).not.toBeInTheDocument()
    expect(screen.getByText('/ 15').parentElement).toHaveTextContent('0 / 15')
    expect(screen.getByTestId('connections-progress')).toBeInTheDocument()
    expect(screen.getByText(/512 KB/)).toBeInTheDocument()
  })

  it('renders unavailable without stale counts or progress bars on failed metrics poll', () => {
    renderDashboard({ metrics: null, metricsStatus: 'error' })

    const unavailableLabels = screen.getAllByText('databaseStudio.dashboard.activity.unavailable')
    expect(unavailableLabels).toHaveLength(2)
    expect(screen.queryByText('/ 15')).not.toBeInTheDocument()
    expect(screen.queryByTestId('connections-progress')).not.toBeInTheDocument()
    expect(screen.queryByTestId('storage-progress')).not.toBeInTheDocument()
  })
})
