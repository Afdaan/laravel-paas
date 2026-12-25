import { ChevronDown, RefreshCw } from 'lucide-react'
import { toast } from 'sonner'
import useTranslation from '../../lib/useTranslation'
import { projectsAPI } from '../../services/api'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useEffect, useRef, useState } from 'react'
import { isTerminalDeploymentStatus } from './projectCreationContext'
import ConfirmationModal from '../ConfirmationModal'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"

interface RedeployButtonProps {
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
  showOptions?: boolean
}

export function RedeployButton({
  projectId,
  status,
  deploymentStatus,
  onStarted,
  onQueued,
  onSuccess,
  onError,
  className,
  variant = "outline",
  size = "default",
  showOptions = true
}: RedeployButtonProps) {
  const { t } = useTranslation()
  const [isConfirmOpen, setIsConfirmOpen] = useState(false)
  const [isClean, setIsClean] = useState(false)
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

  // Close stale confirmation if deployment lock engages while the dialog is open.
  useEffect(() => {
    if (isConfirmOpen && deployLocked) {
      setIsConfirmOpen(false)
    }
  }, [isConfirmOpen, deployLocked])

  const handleRedeploy = async (e: React.MouseEvent, clean: boolean = false) => {
    e.preventDefault()
    e.stopPropagation()
    if (!projectId) return

    if (deployLocked) {
      toast.message(t('projectDetail.messages.buildTitle'), {
        description: `${t('projectDetail.actions.redeploy')} (${t(`status.${status}`)})`,
      })
      return
    }

    setIsClean(clean)
    setIsConfirmOpen(true)
  }

  const confirmRedeploy = async () => {
    setIsConfirmOpen(false)
    if (!projectId || deployLocked || isSubmittingRef.current) return

    isSubmittingRef.current = true
    setIsSubmitting(true)
    if (onStarted) onStarted()

    try {
      const redeployRequest = projectsAPI.redeploy(projectId, isClean)
      toast.promise(redeployRequest, {
        loading: t('common.loading'),
        success: isClean ? t('projectDetail.actions.redeployCleanStarted') : t('projectDetail.actions.redeployStarted'),
        error: t('common.error'),
      })
      const response = await redeployRequest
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

  if (!showOptions) {
    return (
      <>
        <Button
          variant={variant}
          size={size}
          onClick={(e) => handleRedeploy(e, false)}
          disabled={deployLocked}
          className={cn("gap-2", deployLocked && "opacity-40", className)}
          title={
            deployLocked
              ? `${t('projectDetail.actions.redeploy')} (${t(`status.${status}`)})`
              : t('projectDetail.actions.redeploy')
          }
        >
          <RefreshCw className={cn("w-4 h-4", (isSubmitting || status === 'building') && "animate-spin")} />
          <span className={cn(size === 'icon' && 'sr-only')}>
            {t('projectDetail.actions.redeploy')}
          </span>
        </Button>

        <ConfirmationModal
          isOpen={isConfirmOpen}
          onClose={() => setIsConfirmOpen(false)}
          onConfirm={confirmRedeploy}
          title={isClean ? t('projectDetail.messages.redeployCleanConfirm') : t('projectDetail.messages.redeployConfirm')}
          message={isClean ? t('projectDetail.messages.redeployCleanDesc') : t('projectDetail.messages.redeployDesc')}
          type="warning"
          confirmText={isClean ? t('projectDetail.actions.redeployClean') : t('projectDetail.actions.redeploy')}
          cancelText={t('common.cancel')}
          confirmDisabled={deployLocked}
        />
      </>
    )
  }

  return (
    <>
      <div className={cn(
        "inline-flex items-center rounded-lg bg-background/95 shadow-sm shadow-black/5 ring-1 ring-border/80 transition-colors dark:bg-input/20 dark:ring-white/10",
        variant === "ghost" && "ring-transparent shadow-none",
        className
      )}>
        <Button
          variant="ghost"
          size={size}
          onClick={(e) => handleRedeploy(e, false)}
          disabled={deployLocked}
          className={cn(
            "h-8 rounded-none rounded-l-lg border-r border-border/80 px-3 gap-2 hover:bg-muted/80 focus-visible:ring-0 focus-visible:ring-offset-0 dark:border-white/10",
            deployLocked && "opacity-40"
          )}
          title={
            deployLocked
              ? `${t('projectDetail.actions.redeploy')} (${t(`status.${status}`)})`
              : t('projectDetail.actions.redeploy')
          }
        >
          <RefreshCw className={cn("w-4 h-4", (isSubmitting || status === 'building') && "animate-spin")} />
          <span className={cn(size === 'icon' && 'sr-only')}>
            {t('projectDetail.actions.redeploy')}
          </span>
        </Button>

        <DropdownMenu>
          <DropdownMenuTrigger
            disabled={deployLocked}
            className={cn(
              buttonVariants({ variant: "ghost", size: "icon" }),
              "h-8 w-8 rounded-none rounded-r-lg px-0 cursor-pointer hover:bg-muted/80 focus-visible:ring-0 focus-visible:ring-offset-0 data-[popup-open]:bg-muted/80",
              deployLocked && "opacity-40"
            )}
            aria-label={t('projectDetail.actions.redeployOptions')}
          >
            <ChevronDown className="h-4 w-4 opacity-70 transition-transform duration-200 group-data-[popup-open]/button:rotate-180" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" sideOffset={6} className="w-56">
            <DropdownMenuItem
              onClick={(e) => {
                const mouseEvent = e as unknown as React.MouseEvent;
                handleRedeploy(mouseEvent, false);
              }}
              className="justify-between gap-4 px-2 py-1.5"
            >
              <span className="font-medium">{t('projectDetail.actions.redeployFast')}</span>
              <span className="text-xs text-muted-foreground">{t('projectDetail.actions.redeployFastDesc')}</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={(e) => {
                const mouseEvent = e as unknown as React.MouseEvent;
                handleRedeploy(mouseEvent, true);
              }}
              className="justify-between gap-4 px-2 py-1.5"
            >
              <span className="font-medium">{t('projectDetail.actions.redeployClean')}</span>
              <span className="text-xs text-muted-foreground">{t('projectDetail.actions.redeployCleanDesc')}</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      <ConfirmationModal
        isOpen={isConfirmOpen}
        onClose={() => setIsConfirmOpen(false)}
        onConfirm={confirmRedeploy}
        title={isClean ? t('projectDetail.messages.redeployCleanConfirm') : t('projectDetail.messages.redeployConfirm')}
        message={isClean ? t('projectDetail.messages.redeployCleanDesc') : t('projectDetail.messages.redeployDesc')}
        type="warning"
        confirmText={isClean ? t('projectDetail.actions.redeployClean') : t('projectDetail.actions.redeploy')}
        cancelText={t('common.cancel')}
        confirmDisabled={deployLocked}
      />
    </>
  )
}
