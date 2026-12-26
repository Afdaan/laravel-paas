import { useState, useEffect, useCallback } from 'react'
import { useParams, useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import {
  Database,
  RefreshCw,
  Shield,
  ShieldAlert,
  AlertTriangle
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { LoadingState } from '@/components/ui/spinner'
import { cn } from '@/lib/utils'
import useTranslation from '@/lib/useTranslation'
import ConfirmationModal from '@/components/ConfirmationModal'
import { databaseAPI } from '../../services/api'
import { DatabaseBackup, DatabaseInstance, DatabaseMetrics } from '../../types'

// Import modular subcomponents
import { StudioProvider, ConfirmationModalOptions, SchemaTable } from '@/components/database-studio/StudioContext'
import { StudioDashboardTab } from '@/components/database-studio/StudioDashboardTab'
import { StudioTablesTab } from '@/components/database-studio/StudioTablesTab'
import { StudioStructureTab } from '@/components/database-studio/StudioStructureTab'
import { StudioQueryTab } from '@/components/database-studio/StudioQueryTab'
import { StudioBackupsTab } from '@/components/database-studio/StudioBackupsTab'

interface DatabaseStudioProps {
  projectId?: string | number | null;
  embedded?: boolean;
}

function DatabaseStudio({ projectId = null, embedded = false }: DatabaseStudioProps) {
  const params = useParams<{ id: string }>()
  const id = projectId || params.id
  const { t } = useTranslation()

  const [searchParams, setSearchParams] = useSearchParams()
  const activeTab = (searchParams.get('dbTab') as 'dashboard' | 'tables' | 'structure' | 'query' | 'backups') || 'dashboard'

  const setActiveTab = (tab: 'dashboard' | 'tables' | 'structure' | 'query' | 'backups') => {
    setSearchParams(prev => {
      prev.set('dbTab', tab)
      // Keep 'table' and 'column' parameters when switching between 'tables' and 'structure' tabs.
      // Delete them only when switching to other tabs (dashboard, backups, etc.) to keep URL clean.
      if (tab !== 'tables' && tab !== 'structure') {
        prev.delete('table')
        prev.delete('column')
      }
      return prev
    }, { replace: true })
  }

  const [isLoading, setIsLoading] = useState(true)
  const [isActionLoading, setIsActionLoading] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)

  // Data states
  const [dbOverview, setDbOverview] = useState<DatabaseInstance | null>(null)
  const [schemaData, setSchemaData] = useState<SchemaTable[]>([])
  const [backups, setBackups] = useState<DatabaseBackup[]>([])
  const [dailyRetentionDays, setDailyRetentionDays] = useState<number | null | undefined>(undefined)
  const [metrics, setMetrics] = useState<DatabaseMetrics | null>(null)
  const [metricsStatus, setMetricsStatus] = useState<'loading' | 'ready' | 'error'>('loading')

  // Confirmation Modal state
  const [confirmModal, setConfirmModal] = useState<{
    isOpen: boolean;
    title: string;
    message: string;
    type: 'danger' | 'warning' | 'info';
    confirmText?: string;
    cancelText?: string;
    onConfirm: () => void;
  }>({
    isOpen: false,
    title: '',
    message: '',
    type: 'danger',
    onConfirm: () => {}
  })

  const triggerConfirmation = (options: ConfirmationModalOptions) => {
    setConfirmModal({
      isOpen: true,
      ...options
    })
  }

  const closeConfirmation = () => {
    setConfirmModal(prev => ({ ...prev, isOpen: false }))
  }

  // Load complete studio dataset
  const loadStudioData = useCallback(async (silent = true) => {
    if (!id) return
    if (!silent) {
      setIsLoading(true)
      setMetrics(null)
      setMetricsStatus('loading')
    } else {
      setIsActionLoading(true)
    }
    try {
      setLoadError(null)
      const overviewRes = await databaseAPI.getOverview(id)
      setDbOverview(overviewRes.data)

      const schemaRes = await databaseAPI.getSchema(id)
      const tables = schemaRes.data.tables || []
      setSchemaData(tables)

      const backupsRes = await databaseAPI.listBackups(id)
      setBackups(backupsRes.data.backups || [])
      const rawRetentionDays = backupsRes.data.daily_retention_days
      if (typeof rawRetentionDays === 'number' && Number.isFinite(rawRetentionDays) && rawRetentionDays > 0) {
        setDailyRetentionDays(rawRetentionDays)
      } else if (rawRetentionDays === null || rawRetentionDays === 0) {
        setDailyRetentionDays(null)
      } else {
        setDailyRetentionDays(undefined)
      }

      try {
        const metricsRes = await databaseAPI.getMetrics(id)
        const raw = metricsRes.data as Partial<DatabaseMetrics> | null | undefined
        const activeConnections =
          typeof raw?.active_connections === 'number' && Number.isFinite(raw.active_connections)
            ? raw.active_connections
            : null
        const sizeKb =
          typeof raw?.size_kb === 'number' && Number.isFinite(raw.size_kb)
            ? raw.size_kb
            : null

        if (activeConnections === null && sizeKb === null) {
          setMetrics(null)
          setMetricsStatus('error')
        } else {
          setMetrics({
            active_connections: activeConnections,
            size_kb: sizeKb ?? 0,
          })
          setMetricsStatus('ready')
        }
      } catch {
        // Clear stale metrics when polling fails so previous counts are never shown as live.
        setMetrics(null)
        setMetricsStatus('error')
      }
    } catch (error) {
      // Never claim daily backup is ineligible when load failed and schedule status is unknown.
      setDailyRetentionDays(undefined)
      const message = t('databaseStudio.errors.connectFailed')
      setLoadError(message)
      toast.error(message)
    } finally {
      if (!silent) {
        setIsLoading(false)
      } else {
        setIsActionLoading(false)
      }
    }
  }, [id, t])

  const loadCredentials = useCallback(async () => {
    if (!id) {
      throw new Error('Project ID is required')
    }

    const response = await databaseAPI.getCredentials(id)
    const password = response.data.password || ''
    setDbOverview(current => current ? { ...current, password } : current)
    return password
  }, [id])

  useEffect(() => {
    loadStudioData(false)
  }, [loadStudioData])

  const handleToggleStatus = (suspend: boolean) => {
    if (!id) return
    triggerConfirmation({
      title: suspend ? t('databaseStudio.dashboard.actions.suspendDatabase') : t('databaseStudio.dashboard.actions.resumeDatabase'),
      message: suspend ? t('databaseStudio.dashboard.confirmSuspend') : t('databaseStudio.dashboard.confirmResume'),
      type: suspend ? 'danger' : 'info',
      confirmText: suspend ? t('databaseStudio.dashboard.actions.suspendDatabase') : t('databaseStudio.dashboard.actions.resumeDatabase'),
      onConfirm: async () => {
        setIsActionLoading(true)
        try {
          const res = await databaseAPI.updateStatus(id, suspend)
          toast.success(res.data.message)
          loadStudioData()
        } catch (error) {
          toast.error(t('databaseStudio.errors.updateStatusFailed'))
        } finally {
          setIsActionLoading(false)
        }
      }
    })
  }

  if (isLoading) {
    return (
      <LoadingState label={t('databaseStudio.dashboard.connecting')} className="min-h-[500px]" />
    )
  }

  if (!dbOverview && loadError) {
    return (
      <Card className="mx-auto flex min-h-[320px] max-w-xl flex-col items-center justify-center gap-4 p-8 text-center">
        <div className="rounded-full bg-destructive/10 p-3 text-destructive">
          <AlertTriangle className="size-6" />
        </div>
        <div className="space-y-1">
          <h1 className="font-semibold">{loadError}</h1>
          <p className="text-sm text-muted-foreground">{t('databaseStudio.dashboard.connecting')}</p>
        </div>
        <Button onClick={() => loadStudioData(false)} className="gap-2">
          <RefreshCw className="size-4" />
          {t('databaseStudio.dashboard.actions.syncState')}
        </Button>
      </Card>
    )
  }

  const instanceStatus = dbOverview?.status || 'active'
  const isSuspended = instanceStatus === 'suspended'

  const studioContextValue = {
    id: id || '',
    dbOverview,
    schemaData,
    backups,
    dailyRetentionDays,
    metrics,
    metricsStatus,
    isActionLoading,
    setIsActionLoading,
    loadStudioData,
    loadCredentials,
    triggerConfirmation,
    setActiveTab,
    t
  }

  return (
    <StudioProvider value={studioContextValue}>
      <div className="space-y-8 animate-in fade-in duration-500 pb-20">
        {/* Studio Header */}
        {!embedded && (
          <div className="flex flex-col md:flex-row items-start md:items-center justify-between gap-4 border-b border-border/40 pb-6">
            <div className="space-y-1.5">
              <div className="flex items-center gap-3">
                <div className="w-10 h-10 rounded-xl bg-primary/10 flex items-center justify-center text-primary border border-primary/20">
                  <Database className="w-5 h-5" />
                </div>
                <div>
                  <h1 className="text-3xl font-extrabold tracking-tight">
                    {t('databaseStudio.dashboard.title').split(' ')[0]} <span className="text-primary italic">{t('databaseStudio.dashboard.title').split(' ')[1]}</span>
                  </h1>
                  <p className="text-muted-foreground text-xs uppercase tracking-widest font-bold">{t('databaseStudio.dashboard.subtitle')}</p>
                </div>
              </div>
            </div>

            <div className="flex items-center gap-3 shrink-0">
              <Button
                variant="outline"
                size="sm"
                onClick={() => loadStudioData(true)}
                disabled={isActionLoading}
                className="gap-2 h-10 cursor-pointer"
                style={{ cursor: 'pointer' }}
              >
                <RefreshCw className={cn("w-4 h-4", isActionLoading && "animate-spin")} />
                {t('databaseStudio.dashboard.actions.syncState')}
              </Button>

              {isSuspended ? (
                <Button
                  variant="default"
                  size="sm"
                  onClick={() => handleToggleStatus(false)}
                  disabled={isActionLoading}
                  className="gap-2 h-10 bg-emerald-600 hover:bg-emerald-700 text-white font-bold cursor-pointer"
                  style={{ cursor: 'pointer' }}
                >
                  <Shield className="w-4 h-4" />
                  {t('databaseStudio.dashboard.actions.resumeDatabase')}
                </Button>
              ) : (
                <Button
                  variant="destructive"
                  size="sm"
                  onClick={() => handleToggleStatus(true)}
                  disabled={isActionLoading}
                  className="gap-2 h-10 font-bold cursor-pointer"
                  style={{ cursor: 'pointer' }}
                >
                  <ShieldAlert className="w-4 h-4 cursor-pointer" style={{ cursor: 'pointer' }} />
                  {t('databaseStudio.dashboard.actions.suspendDatabase')}
                </Button>
              )}
            </div>
          </div>
        )}

        {/* Tab Navigation */}
        <div className="flex border-b border-border/60 p-1 bg-muted/20 rounded-xl w-fit">
          {(['dashboard', 'tables', 'structure', 'query', 'backups'] as const).map((tab) => (
            <button
              key={tab}
              onClick={() => setActiveTab(tab)}
              className={cn(
                "px-5 py-2.5 rounded-lg text-sm font-bold capitalize transition-all duration-200 cursor-pointer",
                activeTab === tab
                  ? "bg-background text-primary shadow-sm border border-border/40"
                  : "text-muted-foreground hover:text-foreground"
              )}
              style={{ cursor: 'pointer' }}
            >
              {t(`databaseStudio.tabs.${tab}`)}
            </button>
          ))}
        </div>

        {/* Database Warning if Suspended */}
        {isSuspended && (
          <Card className="border-destructive/30 bg-destructive/5 p-5 animate-in slide-in-from-top-2 duration-300">
            <div className="flex items-start gap-4">
              <div className="p-2.5 bg-destructive/10 rounded-lg text-destructive shrink-0">
                <AlertTriangle className="w-5 h-5" />
              </div>
              <div>
                <h4 className="font-extrabold uppercase tracking-wide text-destructive text-sm">{t('databaseStudio.dashboard.suspendedTitle')}</h4>
                <p className="text-muted-foreground text-xs mt-1 leading-relaxed">
                  {t('databaseStudio.dashboard.suspendedDesc')}
                </p>
              </div>
            </div>
          </Card>
        )}

        {/* Tab Contents */}
        <div className="mt-8">
          {activeTab === 'dashboard' && <StudioDashboardTab />}
          {activeTab === 'tables' && <StudioTablesTab />}
          {activeTab === 'structure' && <StudioStructureTab />}
          {activeTab === 'query' && <StudioQueryTab />}
          {activeTab === 'backups' && <StudioBackupsTab />}
        </div>

        {/* Structured Confirmation Modal Overlay */}
        <ConfirmationModal
          isOpen={confirmModal.isOpen}
          onClose={closeConfirmation}
          onConfirm={confirmModal.onConfirm}
          title={confirmModal.title}
          message={confirmModal.message}
          type={confirmModal.type}
          confirmText={confirmModal.confirmText || t('common.confirm')}
          cancelText={confirmModal.cancelText || t('common.cancel')}
        />
      </div>
    </StudioProvider>
  )
}

export default DatabaseStudio
