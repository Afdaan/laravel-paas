import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type Dispatch,
  type FormEvent,
  type SetStateAction,
} from 'react'
import { RefreshCw } from 'lucide-react'
import { toast } from 'sonner'
import axios from 'axios'

import { BillingAlerts } from '@/components/billing/BillingAlerts'
import { BillingCreditCatalog } from '@/components/billing/BillingCreditCatalog'
import { BillingHistorySection } from '@/components/billing/BillingHistorySection'
import { BillingProfileSection } from '@/components/billing/BillingProfileSection'
import { ResourceBillingCard } from '@/components/billing/ResourceBillingCard'
import type { PendingDuePayment, PendingRenewChange, PendingTopup } from '@/components/billing/types'
import { isBillingProfileComplete } from '@/components/billing/utils'
import { useBillingFormatters } from '@/components/billing/useBillingFormatters'
import { Button } from '@/components/ui/button'
import {
  clearPersistedTopupKey,
  createTopupIdempotencyKey,
  getCustomTopupStorageKey,
  getPackageTopupStorageKey,
  hasLowCreditBalance,
  isReliableUserId,
  nextBillingRequestState,
  persistTopupKey,
  readPersistedTopupKey,
  type BillingRequestState,
} from '@/lib/billing-ui'
import { scrollIntoMain } from '@/lib/scrollIntoMain'
import { usePolling } from '@/lib/usePolling'
import { billingAPI } from '@/services/api'
import useAuthStore from '@/stores/authStore'
import { isDuitkuPastDeadline } from '@/components/billing/useTopupExpiry'
import type { BillingOverview, BillingStatus, TopupPackage, BillingProfile, TopupResponse } from '@/types'

const loadBillingDialogs = () => import('@/components/billing/BillingDialogs')
const DuePaymentConfirmationDialog = lazy(() => loadBillingDialogs().then((module) => ({ default: module.DuePaymentConfirmationDialog })))
const InvoiceDialog = lazy(() => loadBillingDialogs().then((module) => ({ default: module.InvoiceDialog })))
const PaymentDialog = lazy(() => loadBillingDialogs().then((module) => ({ default: module.PaymentDialog })))
const PaymentSuccessDialog = lazy(() => loadBillingDialogs().then((module) => ({ default: module.PaymentSuccessDialog })))
const ProfileRequiredDialog = lazy(() => loadBillingDialogs().then((module) => ({ default: module.ProfileRequiredDialog })))
const RenewConfirmationDialog = lazy(() => loadBillingDialogs().then((module) => ({ default: module.RenewConfirmationDialog })))
const TopupConfirmationDialog = lazy(() => loadBillingDialogs().then((module) => ({ default: module.TopupConfirmationDialog })))

export default function Billing() {
  const [profile, setProfile] = useState<BillingProfile>({
    company_name: '', tax_id: '', email: '', phone: '',
    address_line1: '', address_line2: '', city: '', state_province: '',
    postal_code: '', country: 'ID'
  })
  const isProfileDirtyRef = useRef(false)
  const handleUpdateProfile = useCallback((updater: SetStateAction<BillingProfile>) => {
    isProfileDirtyRef.current = true
    setProfile(updater)
  }, [])
  const [savingProfile, setSavingProfile] = useState(false)
  const [isProfileSaved, setIsProfileSaved] = useState(false)
  const [activePaymentModal, setActivePaymentModal] = useState<TopupResponse | null>(null)
  const [paidReturnResult, setPaidReturnResult] = useState<TopupResponse | null>(null)
  const [checkingPaymentStatus, setCheckingPaymentStatus] = useState(false)

  const { t, language, formatMoney } = useBillingFormatters()
  const authUserId = useAuthStore((state) => state.user?.id)
  const reliableUserId = isReliableUserId(authUserId) ? authUserId : null

  const notifyTopupStatus = useCallback(
    (
      data: Partial<Pick<TopupResponse, 'status' | 'sandbox' | 'expires_at' | 'server_time'>>,
      options: { fallbackSandbox?: boolean; forceDuitku?: boolean; fallbackUnknown?: 'ended' | 'refreshed' } = {},
    ) => {
      const isDuitku = Boolean(options.forceDuitku || data.expires_at)
      const isSandbox = Boolean(data.sandbox || options.fallbackSandbox)
      if (data.status === 'paid') {
        toast.success(isSandbox ? t('billing.sandboxPaymentSuccess') : t('billing.paymentSuccess'))
      } else if (data.status === 'expired' && isDuitku) {
        // Local checkout expiry is not a provider failure; late payments can still settle.
        toast.info(t('billing.expiredCheckStatusHint'))
      } else if (data.status === 'failed' || data.status === 'expired') {
        toast.error(t('billing.paymentFailed'))
      } else if (data.status === 'pending') {
        toast.info(
          isDuitku && isDuitkuPastDeadline(data)
            ? t('billing.checkoutDeadlinePassed')
            : t('billing.paymentPending'),
        )
      } else if (options.fallbackUnknown === 'refreshed') {
        toast.success(t('billing.statusRefreshed'))
      } else {
        toast.info(t('billing.paymentEnded'))
      }
    },
    [t],
  )
  const [overview, setOverview] = useState<BillingRequestState<BillingOverview>>({ status: 'idle' })
  const [packages, setPackages] = useState<BillingRequestState<TopupPackage[]>>({ status: 'idle' })
  const [statuses, setStatuses] = useState<BillingRequestState<BillingStatus[]>>({ status: 'idle' })
  const [renewLoading, setRenewLoading] = useState<Record<string, boolean>>({})
  const [paymentLoading, setPaymentLoading] = useState<Record<string, boolean>>({})
  const [reconcilingTopupIDs, setReconcilingTopupIDs] = useState<Record<number, boolean>>({})
  const reconcilingTopupIDsRef = useRef<Set<number>>(new Set())
  const [pendingRenewChange, setPendingRenewChange] = useState<PendingRenewChange | null>(null)
  const [pendingDuePayment, setPendingDuePayment] = useState<PendingDuePayment | null>(null)
  const [topupPackageID, setTopupPackageID] = useState<number | null>(null)
  const [pendingTopup, setPendingTopup] = useState<PendingTopup | null>(null)
  const [customAmount, setCustomAmount] = useState('')
  const [staleWarning, setStaleWarning] = useState(false)
  const [showProfilePrompt, setShowProfilePrompt] = useState(false)
  const topupKeys = useRef<Map<string, string>>(new Map())
  const customTopupKey = useRef<{ amount: number; sandbox: boolean; key: string } | null>(null)
  const keyOwnerRef = useRef<number | null>(reliableUserId)

  const syncKeyOwner = useCallback(() => {
    if (keyOwnerRef.current !== reliableUserId) {
      // Drop in-memory idempotency keys whenever the authenticated user changes so
      // one user's retry keys are never reused for another user in the same tab.
      topupKeys.current.clear()
      customTopupKey.current = null
      keyOwnerRef.current = reliableUserId
    }
  }, [reliableUserId])

  useEffect(() => {
    syncKeyOwner()
  }, [syncKeyOwner])
  const loadInFlight = useRef(false)
  const hasLoadedProfileRef = useRef(false)

  const [selectedInvoice, setSelectedInvoice] = useState<BillingOverview['invoices'][0] | null>(null)
  const [copiedInvoiceID, setCopiedInvoiceID] = useState<number | null>(null)

  const handleCopyInvoiceNumber = useCallback((invoiceNumber: string, id: number) => {
    void navigator.clipboard.writeText(invoiceNumber)
    setCopiedInvoiceID(id)
    toast.success(t('billing.copiedInvoice'))
    setTimeout(() => setCopiedInvoiceID(null), 2000)
  }, [t])

  const scrollToBillingProfile = useCallback(() => scrollIntoMain('billing-profile-card'), [])
  const isProfileComplete = useMemo(() => isBillingProfileComplete(profile), [profile])

  const checkProfileAndPrompt = useCallback((): boolean => {
    if (!isProfileSaved && !isProfileComplete) {
      toast.error(t('billing.profile.profileRequired'))
      setShowProfilePrompt(true)
      scrollToBillingProfile()
      return false
    }
    return true
  }, [isProfileComplete, isProfileSaved, scrollToBillingProfile, t])
  const overviewRef = useRef(overview)
  const packagesRef = useRef(packages)
  const statusesRef = useRef(statuses)

  const didLoadInitial = useRef(false)

  const load = useCallback(async () => {
    if (loadInFlight.current) return
    loadInFlight.current = true

    const markLoading = <T,>(setter: Dispatch<SetStateAction<BillingRequestState<T>>>) => {
      setter((current) => (current.status === 'success' ? current : { status: 'loading' }))
    }

    markLoading(setOverview)
    markLoading(setPackages)
    markLoading(setStatuses)

    const currentOverview = overviewRef.current
    const currentPackages = packagesRef.current
    const currentStatuses = statusesRef.current

    const shouldLoadProfile = !hasLoadedProfileRef.current
    const [overviewResult, catalogResult, statusResult, profileResult] = await Promise.allSettled([
      billingAPI.overview(),
      billingAPI.catalog(),
      billingAPI.status(),
      shouldLoadProfile ? billingAPI.getProfile() : Promise.resolve(null),
    ])

    const nextOverview = nextBillingRequestState(overviewResult, currentOverview, (response) => response.data)
    const nextPackages = nextBillingRequestState(catalogResult, currentPackages, (response) => response.data.packages)
    const nextStatuses = nextBillingRequestState(statusResult, currentStatuses, (response) => response.data)
    const hasStaleData =
      (overviewResult.status === 'rejected' && nextOverview.status === 'success') ||
      (catalogResult.status === 'rejected' && nextPackages.status === 'success') ||
      (statusResult.status === 'rejected' && nextStatuses.status === 'success')

    let profileToSet: BillingProfile | null = null
    let markProfileSaved = false

    if (shouldLoadProfile && profileResult.status === 'fulfilled' && profileResult.value) {
      const resProf = profileResult.value
      // Mark loaded only after a conclusive response. Rejected requests retry on the next refresh.
      hasLoadedProfileRef.current = true
      if (resProf.data) {
        const loadedProf: BillingProfile = {
          company_name: resProf.data.company_name ?? '',
          tax_id: resProf.data.tax_id ?? '',
          email: resProf.data.email ?? '',
          phone: resProf.data.phone ?? '',
          address_line1: resProf.data.address_line1 ?? '',
          address_line2: resProf.data.address_line2 ?? '',
          city: resProf.data.city ?? '',
          state_province: resProf.data.state_province ?? '',
          postal_code: resProf.data.postal_code ?? '',
          country: resProf.data.country || 'ID',
        }
        if (!isProfileDirtyRef.current) {
          profileToSet = loadedProf
        }
        if (isBillingProfileComplete(loadedProf)) {
          markProfileSaved = true
        }
      }
    }

    // Reset in-flight ref BEFORE batching state updates so the scheduled re-render
    // evaluates loadInFlight.current === false (e.g. Refresh button is enabled).
    loadInFlight.current = false
    overviewRef.current = nextOverview
    packagesRef.current = nextPackages
    statusesRef.current = nextStatuses
    setOverview(nextOverview)
    setPackages(nextPackages)
    setStatuses(nextStatuses)
    setStaleWarning(hasStaleData)
    if (profileToSet) {
      setProfile(profileToSet)
    }
    if (markProfileSaved) {
      setIsProfileSaved(true)
    }
    // Reads current state via refs, so this stays referentially stable and the
    // polling effect no longer tears down and restarts on every render.
  }, [])

  useEffect(() => {
    if (didLoadInitial.current) return
    didLoadInitial.current = true

    const params = new URLSearchParams(window.location.search)
    const paymentReturn = params.get('payment_return')
    if (paymentReturn !== 'duitku' && paymentReturn !== 'midtrans') {
      void load()
      return
    }

    const rawTopupRef = params.get('topup_ref') ?? ''
    const rawTopupID = params.get('topup_id') ?? ''
    // Always strip gateway return params (Duitku/Midtrans) and never trust URL status —
    // reconcile once with backend instead.
    params.delete('payment_return')
    params.delete('topup_ref')
    params.delete('topup_id')
    params.delete('merchantOrderId')
    params.delete('resultCode')
    params.delete('reference')
    params.delete('statusCode')
    params.delete('status')
    params.delete('order_id')
    params.delete('status_code')
    params.delete('transaction_status')
    const remainingQuery = params.toString()
    window.history.replaceState(
      window.history.state,
      '',
      `${window.location.pathname}${remainingQuery ? `?${remainingQuery}` : ''}${window.location.hash}`,
    )

    const topupRef = rawTopupRef.trim()
    const topupID = /^\d+$/.test(rawTopupID) ? Number(rawTopupID) : 0
    if (!topupRef && (!Number.isSafeInteger(topupID) || topupID <= 0)) {
      void load()
      return
    }

    void (async () => {
      try {
        const response = topupRef
          ? await billingAPI.reconcileTopupByRef(topupRef)
          : await billingAPI.reconcileTopup(topupID)
        // Show a single compact confirmation dialog on verified paid return (no duplicate toast).
        if (response.data.status === 'paid') {
          setPaidReturnResult(response.data)
        } else {
          notifyTopupStatus(response.data, { forceDuitku: paymentReturn === 'duitku' })
        }
      } catch {
        toast.error(t('billing.paymentVerifyFailed'))
      } finally {
        await load()
      }
    })()
  }, [load, notifyTopupStatus, t])

  usePolling(() => void load(), 60_000)

  useEffect(() => {
    const preload = () => {
      void loadBillingDialogs().catch(() => undefined)
    }
    const idleWindow = window as Window & {
      requestIdleCallback?: Window['requestIdleCallback']
      cancelIdleCallback?: Window['cancelIdleCallback']
    }

    if (idleWindow.requestIdleCallback && idleWindow.cancelIdleCallback) {
      const idleCallbackID = idleWindow.requestIdleCallback(preload, { timeout: 2_000 })
      return () => idleWindow.cancelIdleCallback?.(idleCallbackID)
    }

    const timeoutID = window.setTimeout(preload, 1_000)
    return () => window.clearTimeout(timeoutID)
  }, [])

  const attentionResources = useMemo(() => {
    if (statuses.status !== 'success') return []
    const resourceNames = new Map<string, string | undefined>(
      overview.status === 'success'
        ? overview.data.resources.map((resource) => [
            `${resource.resource_type}:${resource.resource_id}`,
            resource.resource_name,
          ] as const)
        : [],
    )

    return statuses.data
      .filter(({ status }) => status === 'payment_due' || status === 'suspended')
      .map((statusItem) => {
        return {
          ...statusItem,
          resource_name: resourceNames.get(`${statusItem.resource_type}:${statusItem.resource_id}`),
        }
      })
  }, [statuses, overview])

  const isDisplayedSandboxMode =
    overview.status === 'success' && Boolean(overview.data.wallet.sandbox)
  const isTopupEnabled =
    overview.status !== 'success' || overview.data.wallet.topup_enabled !== false

  const classifyTopupCreateError = (error: unknown) => {
    const axiosErr = axios.isAxiosError(error)
      ? error
      : (error as { response?: { status?: number; data?: { code?: string } }; code?: string } | null)
    const status = axiosErr?.response?.status
    const code = (axiosErr?.response?.data as { code?: string } | undefined)?.code
    const errCode = axiosErr?.code

    if (status === 409 && code === 'TOPUP_MODE_CHANGED') {
      return 'mode_changed' as const
    }
    if (
      (status === 409 && code === 'TOPUP_RECOVERY_REQUIRED') ||
      (status !== undefined && status >= 500) ||
      !axiosErr?.response ||
      errCode === 'ECONNABORTED' ||
      errCode === 'ETIMEDOUT'
    ) {
      return 'ambiguous_recovery' as const
    }
    if (status === 429) {
      return 'rate_limited' as const
    }
    if (status === 422 || code === 'TOPUP_REJECTED') {
      return 'rejected' as const
    }
    return 'terminal' as const
  }

  const handleTopupCreateResponse = (
    data: TopupResponse,
    releaseKey: () => void,
    clearCustomAmountOnRedirect = false,
  ) => {
    if (!data.sandbox && !data.expires_at && data.payment_token && data.payment_token.startsWith('000201')) {
      releaseKey()
      setPendingTopup(null)
      setActivePaymentModal(data)
      return
    }
    if (data.status === 'pending' && isDuitkuPastDeadline(data)) {
      releaseKey()
      setPendingTopup(null)
      toast.info(t('billing.checkoutDeadlinePassed'))
      void load()
      return
    }
    if (data.payment_url) {
      releaseKey()
      if (clearCustomAmountOnRedirect) setCustomAmount('')
      setPendingTopup(null)
      window.location.assign(data.payment_url)
      return
    }
    // Pending sandbox or Duitku checkout without hosted URL: keep idempotency key, inform user, reload history.
    if ((data.sandbox || Boolean(data.expires_at)) && data.status === 'pending') {
      setPendingTopup(null)
      toast.info(t('billing.topupPendingRecovery'))
      void load()
      return
    }
    if (data.status && data.status !== 'pending') {
      releaseKey()
      setPendingTopup(null)
      notifyTopupStatus(data)
      void load()
      return
    }
    releaseKey()
    throw new Error(t('billing.paymentSessionUnavailable'))
  }

  const handleTopupCreateFailure = async (error: unknown, releaseKey: () => void) => {
    const kind = classifyTopupCreateError(error)
    if (kind === 'mode_changed') {
      releaseKey()
      setPendingTopup(null)
      toast.info(t('billing.topupModeChanged'))
      await load()
      return
    }
    if (kind === 'ambiguous_recovery') {
      // Retain idempotency key so retries target the same logical order instead of creating duplicates.
      toast.info(t('billing.topupPendingRecovery'))
      void load()
      return
    }
    if (kind === 'rate_limited') {
      // Rate limiting does not prove the prior attempt failed; keep the key in memory and sessionStorage.
      toast.error(t('billing.topupStartFailed'))
      return
    }
    releaseKey()
    if (kind === 'rejected') {
      toast.error(t('billing.topupRejected'))
      return
    }
    toast.error(t('billing.topupStartFailed'))
  }

  // Close open confirmation if background overview reload changes sandbox/live mode or disables top-up,
  // so the user cannot accidentally proceed in a different mode without re-confirming.
  useEffect(() => {
    if (!pendingTopup || overview.status !== 'success') return
    if (!isTopupEnabled || pendingTopup.expectedSandbox !== isDisplayedSandboxMode) {
      setPendingTopup(null)
      toast.info(t(isTopupEnabled ? 'billing.topupModeChanged' : 'billing.topupUnavailableNotice'))
    }
  }, [pendingTopup, overview.status, isDisplayedSandboxMode, isTopupEnabled, t])

  const startTopup = async (packageID: number, confirmedExpectedSandbox?: boolean) => {
    if (!isTopupEnabled) return
    if (!checkProfileAndPrompt()) return
    syncKeyOwner()
    const expectedSandbox = confirmedExpectedSandbox ?? isDisplayedSandboxMode
    if (expectedSandbox !== isDisplayedSandboxMode) {
      setPendingTopup(null)
      toast.info(t('billing.topupModeChanged'))
      return
    }
    const mode = expectedSandbox ? 'sandbox' : 'live'
    const keySlot = `${packageID}:${mode}`
    const storageKey = reliableUserId !== null ? getPackageTopupStorageKey(reliableUserId, packageID, mode) : null
    const releaseKey = () => {
      topupKeys.current.delete(keySlot)
      clearPersistedTopupKey(storageKey)
    }
    setTopupPackageID(packageID)
    try {
      const idempotencyKey =
        topupKeys.current.get(keySlot) ??
        readPersistedTopupKey(storageKey) ??
        createTopupIdempotencyKey()
      topupKeys.current.set(keySlot, idempotencyKey)
      persistTopupKey(storageKey, idempotencyKey)
      const response = await billingAPI.createTopup(packageID, idempotencyKey, undefined, expectedSandbox)
      handleTopupCreateResponse(response.data, releaseKey, false)
    } catch (error) {
      await handleTopupCreateFailure(error, releaseKey)
    } finally {
      setTopupPackageID(null)
    }
  }

  const baseRatePerCredit = useMemo(() => {
    if (packages.status !== 'success' || packages.data.length === 0) return 1000
    const activeIdrPackages = packages.data
      .filter((p) => (p.currency === 'IDR' || !p.currency) && p.credits > 0 && p.amount_minor > 0)
      .sort((a, b) => a.credits - b.credits)
    if (activeIdrPackages.length === 0) return 1000
    const base = activeIdrPackages[0]
    const rate = Math.floor(base.amount_minor / base.credits)
    return rate > 0 ? rate : 1000
  }, [packages])

  const customAmountNum = parseInt(customAmount.replace(/\D/g, ''), 10) || 0
  const customCredits = Math.floor(customAmountNum / baseRatePerCredit)
  const customValid =
    customAmountNum >= 10_000 &&
    customAmountNum <= 10_000_000 &&
    customAmountNum % 1000 === 0

  const handleCustomAmountChange = useCallback((e: ChangeEvent<HTMLInputElement>) => {
    const raw = e.target.value.replace(/\D/g, '')
    if (!raw) {
      customTopupKey.current = null
      setCustomAmount('')
      return
    }
    const val = parseInt(raw, 10)
    if (isNaN(val)) {
      customTopupKey.current = null
      setCustomAmount('')
      return
    }
    if (customTopupKey.current && customTopupKey.current.amount !== val) {
      customTopupKey.current = null
    }
    setCustomAmount(val.toLocaleString(language === 'id' ? 'id-ID' : 'en-US'))
  }, [language])

  const startCustomTopup = async (amountToUse?: number, confirmedExpectedSandbox?: boolean) => {
    if (!isTopupEnabled) return
    if (!checkProfileAndPrompt()) return
    const amount = amountToUse ?? customAmountNum
    if (amount <= 0) return
    syncKeyOwner()
    const expectedSandbox = confirmedExpectedSandbox ?? isDisplayedSandboxMode
    if (expectedSandbox !== isDisplayedSandboxMode) {
      setPendingTopup(null)
      toast.info(t('billing.topupModeChanged'))
      return
    }
    const mode = expectedSandbox ? 'sandbox' : 'live'
    const storageKey = reliableUserId !== null ? getCustomTopupStorageKey(reliableUserId, amount, mode) : null
    const releaseKey = () => {
      if (
        customTopupKey.current &&
        customTopupKey.current.amount === amount &&
        customTopupKey.current.sandbox === expectedSandbox
      ) {
        customTopupKey.current = null
      }
      clearPersistedTopupKey(storageKey)
    }
    setTopupPackageID(-1)
    try {
      const existing = customTopupKey.current
      const idempotencyKey =
        (existing && existing.amount === amount && existing.sandbox === expectedSandbox
          ? existing.key
          : null) ??
        readPersistedTopupKey(storageKey) ??
        createTopupIdempotencyKey()
      customTopupKey.current = { amount, sandbox: expectedSandbox, key: idempotencyKey }
      persistTopupKey(storageKey, idempotencyKey)
      const response = await billingAPI.createTopup(0, idempotencyKey, amount, expectedSandbox)
      handleTopupCreateResponse(response.data, releaseKey, true)
    } catch (error) {
      await handleTopupCreateFailure(error, releaseKey)
    } finally {
      setTopupPackageID(null)
    }
  }

  const handleInitiatePackageTopup = useCallback((pkg: TopupPackage) => {
    if (!isTopupEnabled) return
    if (!checkProfileAndPrompt()) return
    setPendingTopup({
      type: 'package',
      package: pkg,
      credits: pkg.credits,
      amountMinor: pkg.amount_minor,
      currency: pkg.currency,
      expectedSandbox: isDisplayedSandboxMode,
    })
  }, [checkProfileAndPrompt, isDisplayedSandboxMode, isTopupEnabled])

  const handleInitiateCustomTopup = useCallback(() => {
    if (!isTopupEnabled) return
    if (!checkProfileAndPrompt()) return
    if (!customValid || customAmountNum <= 0) return
    setPendingTopup({
      type: 'custom',
      customAmount: customAmountNum,
      credits: customCredits,
      amountMinor: customAmountNum,
      currency: 'IDR',
      expectedSandbox: isDisplayedSandboxMode,
    })
  }, [checkProfileAndPrompt, customAmountNum, customCredits, customValid, isDisplayedSandboxMode, isTopupEnabled])

  const handleConfirmTopup = async () => {
    if (!pendingTopup) return
    if (pendingTopup.type === 'package' && pendingTopup.package) {
      await startTopup(pendingTopup.package.id, pendingTopup.expectedSandbox)
    } else if (pendingTopup.type === 'custom' && pendingTopup.customAmount) {
      await startCustomTopup(pendingTopup.customAmount, pendingTopup.expectedSandbox)
    }
  }

  const conversionRateFormatted = useMemo(() => {
    if (!pendingTopup) return ''
    const unitAmount =
      pendingTopup.type === 'package' && pendingTopup.package && pendingTopup.credits > 0
        ? Math.floor(pendingTopup.amountMinor / pendingTopup.credits)
        : baseRatePerCredit
    return formatMoney(unitAmount, pendingTopup.currency)
  }, [pendingTopup, baseRatePerCredit, formatMoney])

  const reconcileTopup = useCallback(async (topupID: number) => {
    if (reconcilingTopupIDsRef.current.has(topupID)) return
    reconcilingTopupIDsRef.current.add(topupID)
    setReconcilingTopupIDs((current) => ({ ...current, [topupID]: true }))
    try {
      const response = await billingAPI.reconcileTopup(topupID)
      await load()
      notifyTopupStatus(response?.data ?? {}, { fallbackUnknown: 'refreshed' })
    } catch {
      toast.error(t('billing.statusRefreshFailed'))
    } finally {
      reconcilingTopupIDsRef.current.delete(topupID)
      setReconcilingTopupIDs((current) => {
        if (!current[topupID]) return current
        const next = { ...current }
        delete next[topupID]
        return next
      })
    }
  }, [load, notifyTopupStatus, t])

  const confirmRenewChange = async () => {
    if (!pendingRenewChange) return
    const { resource_id, resource_type, target_auto_renew } = pendingRenewChange
    const key = `${resource_type}-${resource_id}`
    setPendingRenewChange(null)
    setRenewLoading((current) => ({ ...current, [key]: true }))
    try {
      await billingAPI.updateAutoRenew(resource_id, resource_type, target_auto_renew)
      await load()
      toast.success(target_auto_renew ? t('billing.autoRenewEnabled') : t('billing.autoRenewDisabled'))
    } catch (error) {
      if (axios.isAxiosError(error)) {
        const status = error.response?.status
        const serverMessage = error.response?.data?.error || error.response?.data?.message
        if (status === 429) {
          toast.error(serverMessage || t('billing.autoRenewRateLimited'))
        } else if (serverMessage) {
          toast.error(serverMessage)
        } else {
          toast.error(t('billing.autoRenewFailed'))
        }
      } else {
        toast.error(t('billing.autoRenewFailed'))
      }
    } finally {
      setRenewLoading((current) => ({ ...current, [key]: false }))
    }
  }

  const confirmDuePayment = useCallback(async () => {
    if (!pendingDuePayment) return
    const { resource_id: resourceID, resource_type: resourceType, invoice_id, invoice_item_id, period_start, period_end, credits } = pendingDuePayment
    const key = `${resourceType}-${resourceID}`
    setPendingDuePayment(null)
    setPaymentLoading((current) => ({ ...current, [key]: true }))
    try {
      await billingAPI.payDueResource(resourceID, resourceType, { invoice_id, invoice_item_id, period_start, period_end, credits })
      await load()
      toast.success(t('billing.overduePaymentSuccess'))
    } catch (error) {
      if (axios.isAxiosError(error) && error.response?.data?.code === 'INSUFFICIENT_CREDITS') {
        toast.error(t('billing.overdueInsufficientCredits'))
      } else if (axios.isAxiosError(error) && error.response?.data?.code === 'DUE_PAYMENT_STALE') {
        await load()
        toast.error(t('billing.overduePaymentStale'))
      } else {
        toast.error(t('billing.overduePaymentFailed'))
      }
    } finally {
      setPaymentLoading((current) => ({ ...current, [key]: false }))
    }
  }, [load, pendingDuePayment, t])

  const handleTopupExpired = useCallback(() => {
    toast.info(t('billing.checkoutDeadlinePassed'))
    void load()
  }, [load, t])

  const handlePayPendingTopup = useCallback((topup: BillingOverview['topups'][number]) => {
    // Sandbox and Duitku pending payments use hosted checkout (never QR modal / auto-polling).
    if (topup.sandbox || Boolean(topup.expires_at)) {
      if (!topup.payment_url) {
        toast.error(t('billing.paymentSessionUnavailable'))
        return
      }
      window.location.assign(topup.payment_url)
      return
    }
    setActivePaymentModal({
      id: topup.id,
      credits: topup.credits,
      amount_minor: topup.amount_minor,
      currency: topup.currency,
      status: topup.status,
      sandbox: topup.sandbox,
      payment_token: topup.payment_token,
      payment_url: topup.payment_url,
      expires_at: topup.expires_at,
      server_time: topup.server_time,
    })
  }, [t])

  const balanceData = overview.status === 'success' ? overview.data.wallet.balance_credits : null
  const upcomingCredits = overview.status === 'success' ? overview.data.upcoming_required_credits : null
  const showLowBalance =
    balanceData !== null &&
    upcomingCredits !== null &&
    hasLowCreditBalance(balanceData, upcomingCredits) &&
    attentionResources.length === 0


  const handleSaveProfile = useCallback(async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    setSavingProfile(true)
    try {
      const res = await billingAPI.updateProfile(profile)
      isProfileDirtyRef.current = false
      hasLoadedProfileRef.current = true
      setIsProfileSaved(true)
      if (res.data) {
        setProfile({
          company_name: res.data.company_name ?? profile.company_name,
          tax_id: res.data.tax_id ?? profile.tax_id,
          email: res.data.email ?? profile.email,
          phone: res.data.phone ?? profile.phone,
          address_line1: res.data.address_line1 ?? profile.address_line1,
          address_line2: res.data.address_line2 ?? profile.address_line2,
          city: res.data.city ?? profile.city,
          state_province: res.data.state_province ?? profile.state_province,
          postal_code: res.data.postal_code ?? profile.postal_code,
          country: res.data.country || profile.country || 'ID',
        })
      } else {
        setIsProfileSaved(true)
      }
      toast.success(t('billing.profile.saved'))
    } catch {
      toast.error(t('billing.profile.saveFailed'))
    } finally {
      setSavingProfile(false)
    }
  }, [profile, t])

  // Track active top-up ID via ref to isolate concurrent/stale async responses.
  const activePaymentModalIdRef = useRef<number | null>(null)
  useEffect(() => {
    activePaymentModalIdRef.current = activePaymentModal?.id ?? null
  }, [activePaymentModal])

  // In-flight guard keyed by top-up ID.
  const inFlightTopupIdRef = useRef<number | null>(null)

  const handleCheckStatusModal = async (isManual = false) => {
    const currentModal = activePaymentModal
    if (!currentModal) return
    const topupId = currentModal.id

    if (inFlightTopupIdRef.current === topupId) return
    inFlightTopupIdRef.current = topupId
    if (isManual) setCheckingPaymentStatus(true)

    try {
      const response = await billingAPI.reconcileTopup(topupId)

      // Guard against stale response: if user closed or switched to a different top-up, ignore
      if (activePaymentModalIdRef.current !== topupId) {
        return
      }

      const status = response.data.status
      if (status === 'pending') {
        if (isManual) {
          notifyTopupStatus(response.data, { forceDuitku: Boolean(currentModal.expires_at) })
        }
        return
      }

      // Terminal status received: refresh dashboard overview/status data
      await load()

      // Re-verify modal is still active for this top-up ID before dismissing
      if (activePaymentModalIdRef.current !== topupId) {
        return
      }

      notifyTopupStatus(response.data, {
        fallbackSandbox: currentModal.sandbox,
        forceDuitku: Boolean(currentModal.expires_at),
      })
      setActivePaymentModal(null)
    } catch {
      if (activePaymentModalIdRef.current === topupId && isManual) {
        toast.error(t('billing.paymentVerifyFailed'))
      }
    } finally {
      if (inFlightTopupIdRef.current === topupId) {
        inFlightTopupIdRef.current = null
      }
      if (isManual) {
        setCheckingPaymentStatus(false)
      }
    }
  }

  // 5-second polling scoped to the currently active non-sandbox, non-Duitku payment modal.
  // Disabled entirely for sandbox and Duitku topups (use return reconciliation or manual recheck instead).
  useEffect(() => {
    if (!activePaymentModal || activePaymentModal.sandbox || activePaymentModal.expires_at) return
    const currentId = activePaymentModal.id
    const interval = setInterval(() => {
      if (activePaymentModalIdRef.current === currentId) {
        void handleCheckStatusModal(false)
      }
    }, 5_000)
    return () => clearInterval(interval)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activePaymentModal?.id, activePaymentModal?.sandbox, activePaymentModal?.expires_at])

  return (
    <div className="mx-auto max-w-6xl space-y-8 pb-12">
      <div className="flex flex-col gap-4 border-b border-border/60 pb-6 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <div className="flex items-center gap-1.5 text-xs text-muted-foreground font-medium mb-1">
            <span>{t('common.dashboard')}</span>
            <span className="text-muted-foreground/60">/</span>
            <span className="text-foreground font-semibold">{t('billing.nav')}</span>
          </div>
          <h1 className="text-2xl font-bold tracking-tight text-foreground sm:text-3xl">{t('billing.title')}</h1>
          <p className="mt-1 text-xs text-muted-foreground max-w-2xl">{t('billing.description')}</p>
        </div>
        <Button
          variant="outline"
          size="sm"
          onClick={() => void load()}
          disabled={loadInFlight.current}
          className="self-start h-8 px-3 text-xs shadow-xs transition-all hover:bg-muted sm:self-auto"
        >
          <RefreshCw className={`mr-1.5 size-3.5 ${loadInFlight.current ? 'animate-spin' : ''}`} />
          {t('billing.refresh')}
        </Button>
      </div>

      <BillingAlerts
        staleWarning={staleWarning}
        attentionResources={attentionResources}
        showLowBalance={showLowBalance}
      />
      <BillingCreditCatalog
        overview={overview}
        packages={packages}
        topupPackageID={topupPackageID}
        customAmount={customAmount}
        customAmountNum={customAmountNum}
        customCredits={customCredits}
        customValid={customValid}
        handleInitiatePackageTopup={handleInitiatePackageTopup}
        handleCustomAmountChange={handleCustomAmountChange}
        handleInitiateCustomTopup={handleInitiateCustomTopup}
      />
      <ResourceBillingCard
        overview={overview}
        statuses={statuses}
        renewLoading={renewLoading}
        paymentLoading={paymentLoading}
        setPendingDuePayment={setPendingDuePayment}
        setPendingRenewChange={setPendingRenewChange}
      />
      <BillingHistorySection
        overview={overview}
        copiedInvoiceID={copiedInvoiceID}
        handleCopyInvoiceNumber={handleCopyInvoiceNumber}
        setSelectedInvoice={setSelectedInvoice}
        reconcileTopup={reconcileTopup}
        reconcilingTopupIDs={reconcilingTopupIDs}
        onPayPendingTopup={handlePayPendingTopup}
        onTopupExpired={handleTopupExpired}
      />
      <BillingProfileSection
        profile={profile}
        setProfile={handleUpdateProfile}
        savingProfile={savingProfile}
        isProfileSaved={isProfileSaved}
        handleSaveProfile={handleSaveProfile}
      />
      <Suspense
        fallback={(
          <div className="fixed inset-0 z-50 flex items-center justify-center bg-background/70" role="status">
            <div className="rounded-lg border border-border bg-card p-3 shadow-lg">
              <RefreshCw className="size-4 animate-spin text-primary" aria-hidden="true" />
              <span className="sr-only">{t('common.loading')}</span>
            </div>
          </div>
        )}
      >
        {pendingDuePayment && (
          <DuePaymentConfirmationDialog
            pendingDuePayment={pendingDuePayment}
            setPendingDuePayment={setPendingDuePayment}
            confirmDuePayment={confirmDuePayment}
          />
        )}
        {pendingRenewChange && (
          <RenewConfirmationDialog
            pendingRenewChange={pendingRenewChange}
            setPendingRenewChange={setPendingRenewChange}
            confirmRenewChange={confirmRenewChange}
          />
        )}
        {showProfilePrompt && (
          <ProfileRequiredDialog
            showProfilePrompt={showProfilePrompt}
            setShowProfilePrompt={setShowProfilePrompt}
            scrollToBillingProfile={scrollToBillingProfile}
          />
        )}
        {pendingTopup && (
          <TopupConfirmationDialog
            pendingTopup={pendingTopup}
            setPendingTopup={setPendingTopup}
            topupPackageID={topupPackageID}
            overview={overview}
            conversionRateFormatted={conversionRateFormatted}
            handleConfirmTopup={handleConfirmTopup}
          />
        )}
        {activePaymentModal && (
          <PaymentDialog
            activePaymentModal={activePaymentModal}
            setActivePaymentModal={setActivePaymentModal}
            checkingPaymentStatus={checkingPaymentStatus}
            handleCheckStatusModal={() => handleCheckStatusModal(true)}
          />
        )}
        {paidReturnResult && (
          <PaymentSuccessDialog
            paidReturnResult={paidReturnResult}
            setPaidReturnResult={setPaidReturnResult}
          />
        )}
        {selectedInvoice && (
          <InvoiceDialog
            selectedInvoice={selectedInvoice}
            setSelectedInvoice={setSelectedInvoice}
            copiedInvoiceID={copiedInvoiceID}
            handleCopyInvoiceNumber={handleCopyInvoiceNumber}
          />
        )}
      </Suspense>
    </div>
  )
}
