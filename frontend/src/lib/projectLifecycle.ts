import type { AxiosError } from 'axios'

export type ProjectLifecycleAction = 'start' | 'stop' | 'restart'

type LifecycleErrorPayload = {
  code?: string
  error?: string
  message?: string
}

const QUEUED_MESSAGE_KEYS: Record<ProjectLifecycleAction, string> = {
  start: 'projectDetail.actions.startStarted',
  stop: 'projectDetail.actions.stopStarted',
  restart: 'projectDetail.actions.restartStarted',
}

const UNAVAILABLE_MESSAGE_KEYS: Record<ProjectLifecycleAction, string> = {
  start: 'projectDetail.messages.startUnavailable',
  stop: 'projectDetail.messages.stopUnavailable',
  restart: 'projectDetail.messages.restartUnavailable',
}

export function getProjectLifecycleQueuedMessageKey(action: ProjectLifecycleAction): string {
  return QUEUED_MESSAGE_KEYS[action]
}

export function isProjectLifecycleBusyError(error: unknown): boolean {
  const axiosError = error as AxiosError<LifecycleErrorPayload> | undefined
  return axiosError?.response?.status === 409
}

export function getProjectLifecycleErrorMessage(
  error: unknown,
  action: ProjectLifecycleAction,
  t: (key: string) => string,
): string {
  const axiosError = error as AxiosError<LifecycleErrorPayload> | undefined
  const status = axiosError?.response?.status
  const code = axiosError?.response?.data?.code

  if (status === 402 || code === 'BILLING_PAYMENT_DUE') {
    return t('projectDetail.messages.billingPaymentDue')
  }

  if (code === 'BILLING_GATE_UNAVAILABLE') {
    return t('projectDetail.messages.billingUnavailable')
  }

  if (status === 409) {
    return t('projectDetail.messages.actionBusy')
  }

  if (status === 503) {
    return t('projectDetail.messages.actionPublishFailed')
  }

  if (status === 404) {
    return t(UNAVAILABLE_MESSAGE_KEYS[action])
  }

  return t('common.error')
}
