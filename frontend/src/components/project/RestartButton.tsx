import { RotateCcw } from 'lucide-react'
import { toast } from 'sonner'
import useTranslation from '../../lib/useTranslation'
import { projectsAPI } from '../../services/api'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useState } from 'react'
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

  const isCurrentlyDeploying = Boolean(deploymentStatus && !isTerminalDeploymentStatus(deploymentStatus))
  const deployLocked =
    isSubmitting ||
    isCurrentlyDeploying ||
    status === 'queued' ||
    status === 'pending' ||
    status === 'building' ||
    status === 'starting' ||
    status === 'restarting'

  const handleRestart = async (e: React.MouseEvent) => {
    e.preventDefault()
    e.stopPropagation()
    if (!projectId) return

    if (deployLocked) {
      return // Can't restart while another deployment or lifecycle job is active
    }

    setIsConfirmOpen(true)
  }

  const confirmRestart = async () => {
    setIsConfirmOpen(false)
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
      setIsSubmitting(false)
    }
  }

  return (
    <>
      <Button
        variant={variant}
        size={size}
        onClick={handleRestart}
        disabled={deployLocked || status === 'stopped'}
        className={cn("gap-2", (deployLocked || status === 'stopped') && "opacity-40", className)}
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
      />
    </>
  )
}
