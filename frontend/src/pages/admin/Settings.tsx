import { useState, useEffect, useCallback } from 'react'
import { toast } from 'sonner'
import { settingsAPI, billingAPI } from '@/services/api'
import useAuthStore from '@/stores/authStore'
import useTranslation from '@/lib/useTranslation'
import {
  Globe,
  Shield,
  Save,
  AlertCircle,
  Server,
  Network,
  Zap,
  Loader2,
  RefreshCw
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Card, CardHeader, CardTitle, CardContent } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { NumberStepper } from '@/components/ui/number-stepper'
import { LoadingState } from '@/components/ui/spinner'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog'

type PaymentGatewayChoice = 'disabled' | 'duitku' | 'midtrans'
type PaymentModeChoice = '' | 'sandbox' | 'production'
type PaymentEnvironment = '' | 'development' | 'production'
type SavedPaymentProvider = 'disabled' | 'duitku_sandbox' | 'midtrans_sandbox' | 'midtrans'

interface PaymentAvailability {
  duitku_sandbox: boolean;
  midtrans_sandbox: boolean;
  midtrans: boolean;
}

interface PaymentSettingsStatus {
  provider?: string;
  environment?: string;
  billing_enabled?: boolean;
  available?: Partial<PaymentAvailability>;
}

const DEFAULT_AVAILABILITY: PaymentAvailability = {
  duitku_sandbox: false,
  midtrans_sandbox: false,
  midtrans: false,
}

function parsePaymentEnvironment(raw?: string): PaymentEnvironment {
  const normalized = (raw || '').trim().toLowerCase()
  if (normalized === 'development' || normalized === 'production') {
    return normalized
  }
  return ''
}

function parseSavedProvider(raw?: string): SavedPaymentProvider {
  const normalized = (raw || '').trim().toLowerCase()
  if (
    normalized === 'disabled' ||
    normalized === 'duitku_sandbox' ||
    normalized === 'midtrans_sandbox' ||
    normalized === 'midtrans'
  ) {
    return normalized
  }
  return 'disabled'
}

function providerToSelection(provider: SavedPaymentProvider): {
  gateway: PaymentGatewayChoice
  mode: PaymentModeChoice
} {
  if (provider === 'duitku_sandbox') return { gateway: 'duitku', mode: 'sandbox' }
  if (provider === 'midtrans_sandbox') return { gateway: 'midtrans', mode: 'sandbox' }
  if (provider === 'midtrans') return { gateway: 'midtrans', mode: 'production' }
  return { gateway: 'disabled', mode: '' }
}

function selectionToProvider(
  gateway: PaymentGatewayChoice,
  mode: PaymentModeChoice,
): '' | SavedPaymentProvider {
  if (gateway === 'disabled') return 'disabled'
  if (gateway === 'duitku' && mode === 'sandbox') return 'duitku_sandbox'
  if (gateway === 'midtrans' && mode === 'sandbox') return 'midtrans_sandbox'
  if (gateway === 'midtrans' && mode === 'production') return 'midtrans'
  return ''
}

interface PlatformSettings {
  default_payment_provider?: string;
  base_domain?: string;
  project_domain?: string;
  cpu_limit_percent?: number;
  memory_limit_mb?: number;
  admin_idle_timeout?: number;
  max_concurrent_builds?: number;
  max_domains_per_project?: number;
  max_image_retention?: number;
}

const AdminSettings = () => {
  const { t } = useTranslation()
  const isSuperAdmin = useAuthStore(state => state.user?.role === 'superadmin')
  const [settings, setSettings] = useState<PlatformSettings>({})
  const [isLoading, setIsLoading] = useState(true)
  const [isSaving, setIsSaving] = useState(false)

  // Payment provider state (two independent inspection controls + single atomic save)
  const [savedProvider, setSavedProvider] = useState<SavedPaymentProvider>('disabled')
  const [selectedGateway, setSelectedGateway] = useState<PaymentGatewayChoice>('disabled')
  const [selectedMode, setSelectedMode] = useState<PaymentModeChoice>('')
  const [paymentEnvironment, setPaymentEnvironment] = useState<PaymentEnvironment>('')
  const [isBillingEnabled, setIsBillingEnabled] = useState(true)
  const [paymentAvailable, setPaymentAvailable] = useState<PaymentAvailability>(DEFAULT_AVAILABILITY)
  const [providerReason, setProviderReason] = useState('')
  const [isProviderModalOpen, setIsProviderModalOpen] = useState(false)
  const [isChangingProvider, setIsChangingProvider] = useState(false)

  const fetchSettings = useCallback(async () => {
    setIsLoading(true)
    try {
      const response = await settingsAPI.list()
      const map = response.data.map || {}
      const paymentInfo = response.data.payment as PaymentSettingsStatus | undefined
      setSettings(map)
      // Never fall back to env/default_payment_provider; empty or unrecognized means disabled.
      const provider = parseSavedProvider(paymentInfo?.provider)
      const selection = providerToSelection(provider)
      setSavedProvider(provider)
      setSelectedGateway(selection.gateway)
      setSelectedMode(selection.mode)
      setPaymentEnvironment(parsePaymentEnvironment(paymentInfo?.environment))
      setIsBillingEnabled(paymentInfo?.billing_enabled !== false)
      if (paymentInfo?.available) {
        setPaymentAvailable({
          duitku_sandbox: Boolean(paymentInfo.available.duitku_sandbox),
          midtrans_sandbox: Boolean(paymentInfo.available.midtrans_sandbox),
          midtrans: Boolean(paymentInfo.available.midtrans),
        })
      } else {
        setPaymentAvailable(DEFAULT_AVAILABILITY)
      }
    } catch (error) {
      toast.error(t('admin.settings.loading'))
    } finally {
      setIsLoading(false)
    }
  }, [t])

  useEffect(() => {
    fetchSettings()
  }, [fetchSettings])

  const handleChange = (key: keyof PlatformSettings, value: string | number | boolean) => {
    setSettings(prev => ({ ...prev, [key]: value }))
  }

  const targetProvider = selectionToProvider(selectedGateway, selectedMode)
  const isDisabling = targetProvider === 'disabled'
  const isTargetAvailable = isDisabling
    ? true
    : targetProvider !== '' && paymentAvailable[targetProvider]
  const isBlockedByBillingDisabled = !isDisabling && targetProvider !== '' && !isBillingEnabled
  const hasProviderChanges = targetProvider !== '' && targetProvider !== savedProvider
  const canApplyPaymentChange =
    isSuperAdmin &&
    !isChangingProvider &&
    isTargetAvailable &&
    !isBlockedByBillingDisabled &&
    hasProviderChanges

  const handleOpenProviderSwitch = () => {
    if (!canApplyPaymentChange) return
    setProviderReason('')
    setIsProviderModalOpen(true)
  }

  const handleConfirmProviderSwitch = async () => {
    if (!providerReason.trim() || !canApplyPaymentChange || !targetProvider) return
    setIsChangingProvider(true)
    try {
      await billingAPI.updatePaymentProvider({
        provider: targetProvider,
        reason: providerReason.trim(),
      })
      setSavedProvider(targetProvider)
      setSettings(prev => ({ ...prev, default_payment_provider: targetProvider }))
      setIsProviderModalOpen(false)
      setProviderReason('')
      toast.success(t('admin.settings.payment.updated'))
    } catch (error: any) {
      toast.error(error?.response?.data?.message || t('admin.settings.payment.updateFailed'))
    } finally {
      setIsChangingProvider(false)
    }
  }

  const handleSave = async () => {
    setIsSaving(true)
    try {
      // Exclude base_domain, project_domain, and default_payment_provider (which has a dedicated finance endpoint)
      const payload: Record<string, string> = {}
      Object.entries(settings).forEach(([key, value]) => {
        if (
          key !== 'base_domain' &&
          key !== 'project_domain' &&
          key !== 'default_payment_provider' &&
          value !== undefined &&
          value !== null
        ) {
          payload[key] = String(value)
        }
      })

      await settingsAPI.update(payload)
      toast.success(t('admin.settings.success'))
    } catch (error) {
      toast.error(t('admin.settings.failed'))
    } finally {
      setIsSaving(false)
    }
  }

  if (isLoading) {
    return (
      <LoadingState label={t('common.loading')} className="h-80" />
    )
  }

  return (
    <div className="space-y-8 animate-in fade-in duration-500 pb-20">
      <div className="flex flex-col xl:flex-row xl:items-end justify-between gap-6 pb-4 border-b">
        <div>
          <h1 className="text-3xl font-bold tracking-tight mb-2">{t('admin.settings.title')}</h1>
          <p className="text-muted-foreground">{t('admin.settings.desc')}</p>
        </div>

        <Button
          onClick={handleSave}
          disabled={isSaving}
          size="lg"
          className="w-full xl:w-auto"
        >
          {isSaving ? <Loader2 className="w-4 h-4 mr-2 animate-spin" /> : <Save className="w-4 h-4 mr-2" />}
          {isSaving ? t('admin.settings.syncing') : t('admin.settings.deployChanges')}
        </Button>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-8">
        {/* Domain Infrastructure */}
        <Card className="overflow-hidden relative group border-indigo-500/20 bg-gradient-to-br from-background to-indigo-500/5">
          <CardHeader className="flex flex-row items-center gap-4 pb-2">
            <div className="w-12 h-12 bg-indigo-500/10 rounded-xl flex items-center justify-center text-indigo-500">
              <Globe className="w-6 h-6" />
            </div>
            <div>
              <CardTitle className="text-xl">{t('admin.settings.domainTopology')}</CardTitle>
              <p className="text-xs text-muted-foreground font-semibold uppercase tracking-wider mt-1">{t('admin.settings.networkRouting')}</p>
            </div>
          </CardHeader>
          <CardContent className="space-y-6 pt-6">
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <Label className="flex items-center gap-2 text-xs uppercase tracking-wider text-muted-foreground font-semibold">
                  <Server size={14} className="text-indigo-500" />
                  {t('admin.settings.coreFqdn')}
                </Label>
                <span className="text-[10px] font-bold text-indigo-500 bg-indigo-500/10 px-2 py-0.5 rounded border border-indigo-500/20 uppercase tracking-widest">{t('admin.settings.globalUrl')}</span>
              </div>
              <Input
                value={settings.base_domain || ''}
                readOnly
                aria-readonly="true"
                placeholder={t('admin.settings.coreFqdnPlaceholder')}
              />
              <p className="text-xs text-muted-foreground flex items-center gap-2">
                <AlertCircle size={14} /> {t('admin.settings.coreFqdnDesc')}
              </p>
            </div>

            <div className="space-y-3">
              <Label className="flex items-center gap-2 text-xs uppercase tracking-wider text-muted-foreground font-semibold">
                <Network size={14} className="text-purple-500" />
                {t('admin.settings.deploymentPool')}
              </Label>
              <Input
                value={settings.project_domain || ''}
                readOnly
                aria-readonly="true"
                placeholder={t('admin.settings.projectPoolPlaceholder')}
              />
              <div className="p-3 rounded-lg bg-purple-500/5 border border-purple-500/10 flex items-center gap-3">
                <div className="text-xs font-bold text-purple-600 dark:text-purple-400 uppercase tracking-widest">{t('admin.settings.wildcardResolve')}:</div>
                <div className="flex-1 text-sm font-mono text-muted-foreground truncate">
                  *.{settings.project_domain || 'example.com'}
                </div>
              </div>
            </div>
          </CardContent>
        </Card>

        {/* Operational Limits */}
        <Card className="overflow-hidden relative group border-emerald-500/20 bg-gradient-to-br from-background to-emerald-500/5">
          <CardHeader className="flex flex-row items-center gap-4 pb-2">
            <div className="w-12 h-12 bg-emerald-500/10 rounded-xl flex items-center justify-center text-emerald-500">
              <Shield className="w-6 h-6" />
            </div>
            <div>
              <CardTitle className="text-xl">{t('admin.settings.securityLimits')}</CardTitle>
              <p className="text-xs text-muted-foreground font-semibold uppercase tracking-wider mt-1">{t('admin.settings.resourceQuota')}</p>
            </div>
          </CardHeader>
          <CardContent className="space-y-6 pt-6">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-6 max-w-2xl">
              <div className="flex flex-col justify-between p-5 rounded-xl bg-background/50 border border-emerald-500/10 hover:border-emerald-500/30 transition-colors min-h-[120px]">
                <Label className="flex items-start gap-2 text-[10px] uppercase font-bold tracking-widest text-muted-foreground leading-tight">
                  <Shield size={14} className="text-rose-500 shrink-0 mt-0.5" />
                  <span>{t('admin.settings.inactivityTimeout')}</span>
                </Label>
                <div className="mt-4">
                  <NumberStepper
                    min={1}
                    value={settings.admin_idle_timeout || 15}
                    onChange={(val) => handleChange('admin_idle_timeout', val)}
                    unit={t('admin.settings.mins')}
                  />
                </div>
              </div>

              <div className="flex flex-col justify-between p-5 rounded-xl bg-background/50 border border-emerald-500/10 hover:border-emerald-500/30 transition-colors min-h-[120px]">
                <Label className="flex items-start gap-2 text-[10px] uppercase font-bold tracking-widest text-muted-foreground leading-tight">
                  <RefreshCw size={14} className="text-blue-500 shrink-0 mt-0.5" />
                  <span>{t('admin.settings.concurrentBuilds')}</span>
                </Label>
                <div className="mt-4">
                  <NumberStepper
                    min={1}
                    max={8}
                    value={settings.max_concurrent_builds || 3}
                    onChange={(val) => handleChange('max_concurrent_builds', val)}
                    unit={t('admin.settings.workers')}
                  />
                </div>
              </div>
            </div>
          </CardContent>
        </Card>

        {/* Payment Gateway Provider & Mode Selector */}
        <Card className="lg:col-span-2 overflow-hidden relative group border-emerald-500/20 bg-gradient-to-br from-background to-emerald-500/5">
          <CardHeader className="flex flex-row items-center gap-4 pb-2">
            <div className="w-12 h-12 bg-emerald-500/10 rounded-xl flex items-center justify-center text-emerald-500">
              <Zap className="w-6 h-6" />
            </div>
            <div>
              <CardTitle className="text-xl">{t('admin.settings.payment.title')}</CardTitle>
              <p className="text-xs text-muted-foreground font-semibold uppercase tracking-wider mt-1">{t('admin.settings.payment.subtitle')}</p>
            </div>
          </CardHeader>
          <CardContent className="pt-4">
            <div className="space-y-4 max-w-2xl">
              <div className="flex items-center justify-between">
                <span className="text-xs uppercase tracking-wider text-muted-foreground font-semibold">
                  {t('admin.settings.payment.subtitle')}
                </span>
                {!isSuperAdmin && (
                  <span className="text-[10px] font-bold text-amber-500 bg-amber-500/10 px-2 py-0.5 rounded border border-amber-500/20 uppercase tracking-widest">
                    {t('admin.settings.payment.superadminRequired')}
                  </span>
                )}
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1.5">
                  <Label htmlFor="payment-gateway-select" className="text-xs uppercase tracking-wider text-muted-foreground font-semibold">
                    {t('admin.settings.payment.gatewayLabel')}
                  </Label>
                  <select
                    id="payment-gateway-select"
                    aria-label={t('admin.settings.payment.gatewayLabel')}
                    className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm ring-offset-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-50"
                    value={selectedGateway}
                    disabled={!isSuperAdmin || isChangingProvider}
                    onChange={(e) => {
                      const nextGateway = e.target.value as PaymentGatewayChoice
                      setSelectedGateway(nextGateway)
                      if (nextGateway === 'disabled') {
                        setSelectedMode('')
                      }
                    }}
                  >
                    <option value="disabled">{t('admin.settings.payment.gatewayDisabled')}</option>
                    <option value="duitku">{t('admin.settings.payment.gatewayDuitku')}</option>
                    <option value="midtrans">{t('admin.settings.payment.gatewayMidtrans')}</option>
                  </select>
                </div>

                <div className={`space-y-1.5 ${selectedGateway === 'disabled' ? 'opacity-50' : ''}`}>
                  <Label htmlFor="payment-mode-select" className="text-xs uppercase tracking-wider text-muted-foreground font-semibold">
                    {t('admin.settings.payment.modeLabel')}
                  </Label>
                  <select
                    id="payment-mode-select"
                    aria-label={t('admin.settings.payment.modeLabel')}
                    className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm ring-offset-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-50"
                    value={selectedMode}
                    disabled={!isSuperAdmin || isChangingProvider || selectedGateway === 'disabled'}
                    onChange={(e) => setSelectedMode(e.target.value as PaymentModeChoice)}
                  >
                    {!selectedMode && <option value="" disabled>{t('admin.settings.payment.selectModePlaceholder')}</option>}
                    <option value="sandbox">{t('admin.settings.payment.modeSandbox')}</option>
                    <option value="production">{t('admin.settings.payment.modeProduction')}</option>
                  </select>
                </div>
              </div>

              {!isBillingEnabled && (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300">
                  {t('admin.settings.payment.billingDisabledNote')}
                </div>
              )}

              {selectedGateway === 'disabled' ? (
                <p className="text-xs text-muted-foreground">
                  {t('admin.settings.payment.disabledNote')}
                </p>
              ) : selectedMode === 'production' && !isTargetAvailable && paymentEnvironment === 'development' ? (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300">
                  {t('admin.settings.payment.productionDisabledInDevelopment')}
                </div>
              ) : selectedGateway === 'duitku' && selectedMode === 'production' ? (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300">
                  {t('admin.settings.payment.duitkuProductionUnavailable')}
                </div>
              ) : selectedGateway === 'midtrans' && selectedMode === 'production' && !paymentAvailable.midtrans ? (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300">
                  {t('admin.settings.payment.midtransProductionUnavailable')}
                </div>
              ) : selectedMode === 'sandbox' && !isTargetAvailable && paymentEnvironment === 'production' ? (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300">
                  {t('admin.settings.payment.sandboxDisabledInProduction')}
                </div>
              ) : selectedMode === 'sandbox' && !isTargetAvailable ? (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300">
                  {t('admin.settings.payment.sandboxNoteUnavailable')}
                </div>
              ) : selectedMode === 'sandbox' ? (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300">
                  {t('admin.settings.payment.sandboxNoteAvailable')}
                </div>
              ) : selectedGateway === 'midtrans' && selectedMode === 'production' ? (
                <p className="text-xs text-muted-foreground">
                  {t('admin.settings.payment.productionNoteAvailable')}
                </p>
              ) : (
                <p className="text-xs text-muted-foreground">
                  {t('admin.settings.payment.selectCompleteNote')}
                </p>
              )}

              <div className="flex items-center gap-3">
                <Button
                  type="button"
                  size="sm"
                  disabled={!canApplyPaymentChange}
                  onClick={handleOpenProviderSwitch}
                >
                  {t('admin.settings.payment.applyChanges')}
                </Button>
              </div>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Payment Provider Change Confirmation Modal */}
      <Dialog open={isProviderModalOpen} onOpenChange={(open) => {
        if (!open) {
          setIsProviderModalOpen(false)
          setProviderReason('')
        }
      }}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('admin.settings.payment.confirmTitle')}</DialogTitle>
            <DialogDescription>
              {selectedGateway === 'disabled'
                ? t('admin.settings.payment.confirmDescDisabled')
                : selectedMode === 'sandbox'
                  ? t('admin.settings.payment.confirmDescSandbox', {
                      gateway: selectedGateway === 'duitku'
                        ? t('admin.settings.payment.gatewayDuitku')
                        : t('admin.settings.payment.gatewayMidtrans'),
                    })
                  : t('admin.settings.payment.confirmDescProduction', {
                      gateway: t('admin.settings.payment.gatewayMidtrans'),
                    })}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 py-2">
            <Label htmlFor="provider-switch-reason" className="text-xs uppercase tracking-wider font-semibold text-muted-foreground">
              {t('admin.settings.payment.reasonLabel')} <span className="text-rose-500">*</span>
            </Label>
            <Input
              id="provider-switch-reason"
              placeholder={t('admin.settings.payment.reasonPlaceholder')}
              value={providerReason}
              onChange={(e) => setProviderReason(e.target.value)}
              disabled={isChangingProvider}
            />
          </div>
          <DialogFooter className="gap-2 sm:gap-0">
            <Button
              variant="outline"
              disabled={isChangingProvider}
              onClick={() => {
                setIsProviderModalOpen(false)
                setProviderReason('')
              }}
            >
              {t('common.cancel')}
            </Button>
            <Button
              disabled={!providerReason.trim() || !canApplyPaymentChange}
              onClick={handleConfirmProviderSwitch}
            >
              {isChangingProvider ? <Loader2 className="w-4 h-4 mr-2 animate-spin" /> : null}
              {t('admin.settings.payment.confirmSwitch')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

export default AdminSettings
