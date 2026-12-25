import { RotateCcw } from 'lucide-react'
import { toast } from 'sonner'
import useTranslation from '../../lib/useTranslation'
import { projectsAPI } from '../../services/api'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useEffect, useRef, useState } from 'react'
import { isTerminalDeploymentStatus } from './projectCreationContext'
import {
  getProjectLifecycleErrorMessage,
  getProjectLifecycleQueuedMessageKey,
} from '@/lib/projectLifecycle'
import ConfirmationModal from '../ConfirmationModal'

interface RestartButtonProps {
  projectId: string
  status: string
  deploymentStatus?: string
  onStarted?: () => void
  onQueued?: (deployment: { jobId: string }) => void
  onSuccess?: () => void
  onError?: (error: unknown) => void
  className?: string
  variant?: "default" | "destructive" | "outline" | "secondary" | "ghost" | "link"
  size?: "default" | "sm" | "lg" | "icon"
}

export function RestartButton({
  projectId,
  status,
  deploymentStatus,
  onStarted,
  onQueued,
  onSuccess,
  onError,
  className,
  variant = "outline",
  size = "default"
}: RestartButtonProps) {
  const { t } = useTranslation()
  const [isConfirmOpen, setIsConfirmOpen] = useState(false)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const isSubmittingRef = useRef(false)

  const isCurrentlyDeploying = Boolean(deploymentStatus && !isTerminalDeploymentStatus(deploymentStatus))
  const deployLocked =
    isSubmitting ||
    isCurrentlyDeploying ||
    status === 'queued' ||
    status === 'pending' ||
    status === 'building' ||
    status === 'starting' ||
    status === 'restarting'
  const restartDisabled = deployLocked || status === 'stopped'

  // Close stale confirmation if project status changes while the dialog is open.
  useEffect(() => {
    if (isConfirmOpen && restartDisabled) {
      setIsConfirmOpen(false)
    }
  }, [isConfirmOpen, restartDisabled])

  const handleRestart = async (e: React.MouseEvent) => {
    e.preventDefault()
    e.stopPropagation()
    if (!projectId || restartDisabled) return

    setIsConfirmOpen(true)
  }

  const confirmRestart = async () => {
    setIsConfirmOpen(false)
    if (!projectId || restartDisabled || isSubmittingRef.current) return

    isSubmittingRef.current = true
    setIsSubmitting(true)
    if (onStarted) onStarted()

    try {
      const restartRequest = projectsAPI.restart(projectId)
      toast.promise(restartRequest, {
        loading: t('common.loading'),
        success: t(getProjectLifecycleQueuedMessageKey('restart')),
        error: (err) => getProjectLifecycleErrorMessage(err, 'restart', t),
      })
      const response = await restartRequest
      const jobId = typeof response.data?.job_id === 'string' ? response.data.job_id : undefined
      if (jobId && onQueued) {
        onQueued({ jobId })
      }
      if (onSuccess) onSuccess()
    } catch (error: unknown) {
      if (onError) onError(error)
    } finally {
      isSubmittingRef.current = false
      setIsSubmitting(false)
    }
  }

  return (
    <>
      <Button
        variant={variant}
        size={size}
        onClick={handleRestart}
        disabled={restartDisabled}
        className={cn("gap-2", restartDisabled && "opacity-40", className)}
        title={t('projectDetail.actions.restart')}
      >
        <RotateCcw className="w-4 h-4" />
        <span className={cn(size === 'icon' && 'sr-only')}>
          {t('projectDetail.actions.restart')}
        </span>
      </Button>

      <ConfirmationModal
        isOpen={isConfirmOpen}
        onClose={() => setIsConfirmOpen(false)}
        onConfirm={confirmRestart}
        title={t('projectDetail.messages.restartConfirm')}
        message={t('projectDetail.messages.restartDesc')}
        type="warning"
        confirmText={t('projectDetail.actions.restart')}
        cancelText={t('common.cancel')}
        confirmDisabled={restartDisabled}
      />
    </>
  )
}
