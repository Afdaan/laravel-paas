import { describe, expect, it, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { StudioProvider, type StudioContextType } from './StudioContext'
import { StudioBackupsTab } from './StudioBackupsTab'
import { databaseAPI } from '../../services/api'
import { translations } from '../../lib/translations'
import type { DatabaseBackup } from '../../types'

vi.mock('../../services/api', () => ({
  databaseAPI: {
    createBackup: vi.fn(),
    restoreBackup: vi.fn(),
    deleteBackup: vi.fn(),
    downloadBackup: vi.fn(),
  },
}))

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
  },
}))

const mockT = (key: string, data?: Record<string, string | number>) => {
  if (!data) return key
  return `${key}:${Object.entries(data).map(([k, v]) => `${k}=${v}`).join(',')}`
}

function makeBackup(overrides: Partial<DatabaseBackup> = {}): DatabaseBackup {
  return {
    id: 1,
    database_instance_id: 10,
    project_id: 1,
    name: 'manual_20260401.sql.gz',
    size: '128 KB',
    status: 'completed',
    created_at: '2026-04-01T00:05:00Z',
    ...overrides,
  }
}

function renderBackupsTab(overrides: Partial<StudioContextType> = {}) {
  const triggerConfirmation = vi.fn()
  const loadStudioData = vi.fn().mockResolvedValue(undefined)
  const value: StudioContextType = {
    id: 'proj-1',
    dbOverview: {
      id: 10,
      uid: 'db-10',
      project_id: 1,
      engine: 'postgresql',
      status: 'active',
      name: 'app_db',
      username: 'app_user',
      host: 'paas-postgres',
      port: 5432,
      storage_allocation: 1024,
      storage_consumption: 10,
      connection_count: 1,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
    schemaData: [],
    backups: [],
    dailyRetentionDays: null,
    metrics: null,
    isActionLoading: false,
    setIsActionLoading: vi.fn(),
    loadStudioData,
    loadCredentials: vi.fn().mockResolvedValue(''),
    triggerConfirmation,
    setActiveTab: vi.fn(),
    t: mockT,
    ...overrides,
  }

  return {
    triggerConfirmation,
    loadStudioData,
    ...render(
      <StudioProvider value={value}>
        <StudioBackupsTab />
      </StudioProvider>,
    ),
  }
}

describe('StudioBackupsTab', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('shows ineligible daily schedule state when dailyRetentionDays is null', () => {
    renderBackupsTab({ backups: [], dailyRetentionDays: null })

    expect(screen.getByText('databaseStudio.backups.dailyScheduleUnavailable')).toBeInTheDocument()
    expect(screen.getByText('databaseStudio.backups.dailyUnavailableDesc')).toBeInTheDocument()
    expect(screen.getByText('databaseStudio.backups.emptyDesc')).toBeInTheDocument()
  })

  it('shows unknown schedule state without claiming not eligible when dailyRetentionDays is undefined', () => {
    renderBackupsTab({ backups: [], dailyRetentionDays: undefined })

    expect(screen.getByText('databaseStudio.backups.dailyScheduleUnknown')).toBeInTheDocument()
    expect(screen.getByText('databaseStudio.backups.dailyUnknownDesc')).toBeInTheDocument()
    expect(screen.queryByText('databaseStudio.backups.dailyScheduleUnavailable')).not.toBeInTheDocument()
    expect(screen.queryByText('databaseStudio.backups.dailyUnavailableDesc')).not.toBeInTheDocument()
  })

  it('shows active daily retention and counts only completed manual/safety rows toward 5 capacity', () => {
    const backups: DatabaseBackup[] = [
      makeBackup({ id: 1, name: 'daily_20260401.sql.gz', scheduled_day: '2026-04-01', status: 'completed' }),
      makeBackup({ id: 2, name: 'daily_20260402.sql.gz', scheduled_day: '2026-04-02', status: 'pending' }),
      makeBackup({ id: 3, name: 'manual_ok.sql.gz', status: 'completed' }),
      makeBackup({ id: 4, name: 'manual_pending.sql.gz', status: 'pending' }),
      makeBackup({ id: 5, name: 'manual_failed.sql.gz', status: 'failed' }),
    ]

    renderBackupsTab({ backups, dailyRetentionDays: 7 })

    expect(screen.getByText('databaseStudio.backups.dailyScheduleActive:days=7')).toBeInTheDocument()
    expect(screen.getByText('databaseStudio.backups.dailyRetentionDesc:days=7')).toBeInTheDocument()
    // Only 1 completed non-scheduled backup counted toward / 5 capacity
    expect(screen.getByText('/ 5 databaseStudio.backups.snapshotsLabel').parentElement).toHaveTextContent('1 / 5')
    expect(screen.getByText('databaseStudio.backups.dailyBadge:day=2026-04-01')).toBeInTheDocument()
    expect(screen.getByText('databaseStudio.backups.dailyBadge:day=2026-04-02')).toBeInTheDocument()
    expect(screen.getAllByText('databaseStudio.backups.manualBadge')).toHaveLength(3)
  })

  it('shows simple Failed status on failed daily/manual rows and disables download/restore unless completed', () => {
    const backups: DatabaseBackup[] = [
      makeBackup({ id: 1, name: 'ok.sql.gz', status: 'completed' }),
      makeBackup({ id: 2, name: 'running.sql.gz', scheduled_day: '2026-04-02', status: 'pending' }),
      makeBackup({ id: 3, name: 'old_daily_err.sql.gz', scheduled_day: '2026-03-01', status: 'failed' }),
      makeBackup({ id: 4, name: 'manual_err.sql.gz', status: 'failed' }),
    ]

    const { triggerConfirmation } = renderBackupsTab({ backups, dailyRetentionDays: null })

    expect(screen.getByText('databaseStudio.backups.status.completed')).toBeInTheDocument()
    expect(screen.getByText('databaseStudio.backups.status.pending')).toBeInTheDocument()
    expect(screen.getAllByText('databaseStudio.backups.status.failed')).toHaveLength(2)
    expect(screen.queryByText('databaseStudio.backups.status.failedRetrying')).not.toBeInTheDocument()

    const downloadBtns = screen.getAllByRole('button', { name: 'databaseStudio.backups.actions.download' })
    const restoreBtns = screen.getAllByRole('button', { name: 'databaseStudio.backups.actions.restore' })
    const pruneBtns = screen.getAllByRole('button', { name: 'databaseStudio.backups.actions.prune' })

    // Row 0 (completed): enabled
    expect(downloadBtns[0]).toBeEnabled()
    expect(restoreBtns[0]).toBeEnabled()

    // Rows 1-3 (pending, failed): download and restore disabled, prune still enabled
    for (const idx of [1, 2, 3]) {
      expect(downloadBtns[idx]).toBeDisabled()
      expect(restoreBtns[idx]).toBeDisabled()
      expect(pruneBtns[idx]).toBeEnabled()
    }

    // Restore on completed row still opens confirmation
    fireEvent.click(restoreBtns[0])
    expect(triggerConfirmation).toHaveBeenCalledTimes(1)
  })

  it('preserves manual snapshot capture flow', async () => {
    vi.mocked(databaseAPI.createBackup).mockResolvedValue({ data: { message: 'Backup created' } } as never)
    const { loadStudioData } = renderBackupsTab({ backups: [], dailyRetentionDays: 7 })

    fireEvent.click(screen.getByRole('button', { name: 'databaseStudio.backups.captureBtn' }))

    await waitFor(() => expect(databaseAPI.createBackup).toHaveBeenCalledWith('proj-1'))
    expect(loadStudioData).toHaveBeenCalled()
  })

  it('uses daily-specific delete confirmation copy for scheduled daily backups', () => {
    const backups: DatabaseBackup[] = [
      makeBackup({ id: 1, name: 'daily.sql.gz', scheduled_day: '2026-04-02', status: 'completed' }),
      makeBackup({ id: 2, name: 'manual.sql.gz', status: 'completed' }),
    ]
    const { triggerConfirmation } = renderBackupsTab({ backups, dailyRetentionDays: 7 })
    const pruneBtns = screen.getAllByRole('button', { name: 'databaseStudio.backups.actions.prune' })

    fireEvent.click(pruneBtns[0])
    expect(triggerConfirmation).toHaveBeenLastCalledWith(
      expect.objectContaining({ message: 'databaseStudio.backups.confirmDeleteDailyDesc' }),
    )

    fireEvent.click(pruneBtns[1])
    expect(triggerConfirmation).toHaveBeenLastCalledWith(
      expect.objectContaining({ message: 'databaseStudio.backups.confirmDeleteDesc' }),
    )
  })

  it('documents calendar-day WIB retention, same-day hourly retry, and manual deletion respect in EN and ID locales', () => {
    const enBackups = translations.en.databaseStudio.backups
    const idBackups = translations.id.databaseStudio.backups

    expect(enBackups.dailyRetentionDesc).toMatch(/calendar days including today \(WIB\)/i)
    expect(enBackups.dailyRetentionDesc).not.toMatch(/latest \{\{days\}\} daily backups/i)
    expect(enBackups.dailyRetentionDesc).toMatch(/retry hourly on the same WIB day only/i)
    expect(enBackups.dailyRetentionDesc).toMatch(/manually deleted daily backups are not recreated/i)
    expect(enBackups.confirmDeleteDailyDesc).toMatch(/not be recreated for the same WIB day/i)

    expect(idBackups.dailyRetentionDesc).toMatch(/hari kalender termasuk hari ini \(WIB\)/i)
    expect(idBackups.dailyRetentionDesc).not.toMatch(/\{\{days\}\} backup harian terbaru/i)
    expect(idBackups.dailyRetentionDesc).toMatch(/dicoba ulang tiap jam pada hari WIB yang sama/i)
    expect(idBackups.dailyRetentionDesc).toMatch(/dihapus manual tidak dibuat ulang di hari yang sama/i)
    expect(idBackups.confirmDeleteDailyDesc).toMatch(/tidak akan dibuat ulang pada hari WIB yang sama/i)
  })
})
