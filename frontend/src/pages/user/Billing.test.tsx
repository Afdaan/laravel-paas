import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, fireEvent, cleanup } from '@testing-library/react'
import { act } from 'react'
import { toast } from 'sonner'
import Billing from './Billing'
import { isValidPhoneNumber } from '@/components/billing/utils'
import { usePolling } from '@/lib/usePolling'
import { billingAPI } from '@/services/api'
import useAuthStore from '@/stores/authStore'
import { translations } from '@/lib/translations'

vi.mock('@/lib/usePolling', () => ({ usePolling: vi.fn() }))

vi.mock('@/services/api', () => ({
  billingAPI: {
    overview: vi.fn(),
    catalog: vi.fn(),
    status: vi.fn(),
    createTopup: vi.fn(),
    reconcileTopup: vi.fn(),
    reconcileTopupByRef: vi.fn(),
    updateAutoRenew: vi.fn(),
    payDueResource: vi.fn(),
    getProfile: vi.fn(),
    updateProfile: vi.fn(),
    invoices: vi.fn(),
    topups: vi.fn(),
    ledger: vi.fn(),
  },
}))

vi.mock('@/lib/useTranslation', () => ({
  default: () => ({
    t: (key: string, data?: Record<string, unknown>) => {
      const map: Record<string, string> = {
        'billing.profileUnavailableAtIssuance': 'Profile not recorded at issuance',
        'billing.profileUnavailableHint': 'This invoice was generated without a recorded profile snapshot.',
        'billing.nav': 'Billing',
        'billing.title': 'Billing',
        'billing.description': 'Description',
        'billing.balance': 'Balance',
        'billing.credits': 'credits',
        'billing.unavailable': 'Unavailable',
        'billing.balanceDescription': 'Description',
        'billing.addCredits': 'Add Credits',
        'billing.addCreditsDescription': 'Add credits',
        'billing.openingCheckout': 'Opening',
        'billing.choosePackage': 'Choose',
        'billing.noPackages': 'No packages',
        'billing.catalogLoadFailed': 'Catalog load failed',
        'billing.customTopupLabel': 'Enter amount (IDR)',
        'billing.customTopupButton': 'Top up',
        'billing.customTopupHint': 'Min Rp 10,000',
        'billing.refresh': 'Refresh',
        'billing.paymentRequired': 'Payment required',
        'billing.paymentRequiredDescription': 'desc',
        'billing.dueOn': 'Due on {{date}}',
        'billing.lowBalance': 'Low balance',
        'billing.lowBalanceDescription': 'Low balance description',
        'billing.staleData': 'Showing previously loaded data. Refresh to update.',
        'billing.resourceTypes.project': 'Project',
        'billing.resourceTypes.database': 'Database',
        'billing.resource': 'Resource',
        'billing.plan': 'Plan',
        'billing.resourceActions': translations.en.billing.resourceActions,
        'billing.unnamedService': '{{type}} Service',
        'billing.resourceBilling': 'Resource billing',
        'billing.resourceBillingDescription': translations.en.billing.resourceBillingDescription,
        'billing.noBillableResources': 'No active billable resources.',
        'billing.renewsOn': 'Renews on {{date}}',
        'billing.periodEndsOn': translations.en.billing.periodEndsOn,
        'billing.renewalPaymentDue': translations.en.billing.renewalPaymentDue,
        'billing.month': 'month',
        'billing.currentPeriod': 'Current period: {{start}} to {{end}}',
        'billing.unpaidPeriod': translations.en.billing.unpaidPeriod,
        'billing.resourceAutoRenewHint': translations.en.billing.resourceAutoRenewHint,
        'billing.payDueNow': 'Pay now',
        'billing.confirmDuePaymentTitle': translations.en.billing.confirmDuePaymentTitle,
        'billing.confirmDuePaymentDescription': translations.en.billing.confirmDuePaymentDescription,
        'billing.confirmDuePaymentPeriod': translations.en.billing.confirmDuePaymentPeriod,
        'billing.confirmDuePaymentAmount': translations.en.billing.confirmDuePaymentAmount,
        'billing.confirmDuePaymentAmountUnavailable': translations.en.billing.confirmDuePaymentAmountUnavailable,
        'billing.confirmDuePaymentAction': translations.en.billing.confirmDuePaymentAction,
        'billing.cancel': 'Cancel',
        'billing.overduePaymentSuccess': 'Payment complete',
        'billing.overdueInsufficientCredits': 'Insufficient credits',
        'billing.overduePaymentStale': 'Payment details changed',
        'billing.overduePaymentFailed': 'Payment failed',
        'billing.autoRenew': 'Auto-renew',
        'billing.autoRenewEnabled': 'Auto-renew enabled',
        'billing.autoRenewRateLimited': 'Too many auto-renew toggle requests. Please wait a moment before trying again.',
        'billing.confirmChange': 'Confirm',
        'billing.confirmTopupTitle': 'Confirm Credit Purchase',
        'billing.confirmTopupDescription': 'Please review your top-up details before proceeding to the payment gateway.',
        'billing.fixedPackage': 'Fixed Package',
        'billing.customPackage': 'Custom Amount',
        'billing.creditsToAdd': 'Credits to Add',
        'billing.packagePrice': 'Credit Price',
        'billing.balanceProgression': 'Wallet Balance',
        'billing.conversionRate': 'Conversion rate',
        'billing.conversionRateValue': '1 Credit = {{rate}}',
        'billing.checkoutNotice': 'Payment method & provider fees (if applicable) are finalized at checkout.',
        'billing.proceedToPayment': 'Proceed to Payment',
        'billing.cancelTopup': 'Cancel',
        'billing.paymentSecurityNote': 'Payment security note',
        'billing.paymentSuccess': 'Payment confirmed! Your wallet has been credited.',
        'billing.paymentConfirmedTitle': 'Top-up successful',
        'billing.paymentConfirmedSandboxDesc': 'Simulated credits are for development only.',
        'billing.paymentConfirmedLiveDesc': 'Credits have been added to your balance.',
        'billing.creditsAdded': 'Credits added',
        'billing.done': 'Done',
        'billing.paymentPending': 'Payment is still being processed.',
        'billing.paymentVerifyFailed': 'Failed to verify payment',
        'billing.paymentFailed': 'Payment failed or expired.',
        'billing.paymentEnded': 'Payment session ended.',
        'billing.copyInvoiceNumber': 'Copy invoice number',
        'billing.viewInvoice': 'View Invoice',
        'billing.printInvoice': 'Print',
        'billing.invoiceStatementTitle': 'Credit Usage Statement',
        'billing.statementDisclaimer': 'Internal credit statement.',
        'billing.payNow': 'Pay',
        'billing.completePayment': 'Pay Now',
        'billing.profile.companyName': 'Full Name / Company Name',
        'billing.profile.email': 'Billing Email',
        'billing.profile.phone': 'Phone Number',
        'billing.paymentDialogTitle': 'Top-up Payment',
        'billing.paymentDialogDescription': 'Complete the payment to credit your wallet.',
        'billing.scanQris': 'Scan QRIS via Mobile Banking / E-Wallet',
        'billing.paymentCode': 'Payment Code',
        'billing.totalBill': 'Total Amount',
        'billing.openPaymentLink': 'Open Payment Link',
        'billing.checkingStatus': 'Checking...',
        'billing.checkStatus': 'Check Status',
        'billing.checkPaymentStatus': 'Check Payment Status',
        'billing.sandboxBadge': 'Sandbox',
        'billing.sandboxCreditsLabel': 'simulated credits',
        'billing.sandboxCreditsToAdd': 'Simulated credits to add',
        'billing.sandboxCheckoutBanner': 'Sandbox mode active: payments are simulated and credits can pay for development purchases and deployments only.',
        'billing.sandboxConfirmDescription': 'Review this sandbox checkout. Payments are simulated and credits can pay for development purchases and deployments only.',
        'billing.sandboxCheckoutNotice': 'This is a sandbox checkout. Simulated payments add credits that can pay for development purchases and deployments only.',
        'billing.topupUnavailableNotice': 'Top-up checkout is currently disabled for this account.',
        'billing.sandboxPaymentSuccess': 'Sandbox payment confirmed. Simulated credits added to your wallet for development use only.',
        'billing.topupModeChanged': 'Payment mode changed. Billing details have been refreshed. Please review and confirm again.',
        'billing.topupPendingRecovery': 'Your checkout is still being verified. Check your top-up history or retry with the same amount.',
        'billing.topupRejected': 'Payment gateway rejected this checkout request. Please try again.',
        'billing.expiresIn': 'Expires in {{countdown}}',
        'billing.deadlineWib': 'Deadline: {{deadline}}',
        'billing.checkoutDeadlinePassed': 'Checkout deadline passed. If you already paid, check status to confirm.',
        'billing.expiredCheckoutNotice': 'Checkout expired.',
        'billing.expiredCheckStatusHint': 'Checkout expired. If you already paid, check status to confirm.',
        'billing.historyDescription': 'Complete transaction ledger.',
        'billing.transactionType': 'Transaction Type',
        'billing.amount': 'Amount',
        'billing.balanceAfterHeader': 'Balance After',
        'billing.date': 'Date',
        'billing.orderId': 'Order ID',
        'billing.creditsPurchased': 'Credits Purchased',
        'billing.amountPaid': 'Amount Paid',
        'billing.status': 'Status',
        'billing.loadingWalletHistory': 'Loading wallet history...',
        'billing.loadingInvoices': 'Loading invoices...',
        'billing.loadingTopups': 'Loading top-ups...',
        'billing.invoices': 'Invoices',
        'billing.topups': 'Top-ups',
        'billing.walletActivity': 'Wallet activity',
        'billing.viewReceipt': 'View Receipt',
        'billing.noInvoices': 'No invoices yet.',
        'billing.totalInvoiced': 'Total invoiced',
        'billing.activeSubscriptions': 'Active subscriptions',
        'billing.upcomingCharges': 'Upcoming charges',
        'billing.searchInvoices': 'Search invoices...',
        'billing.allStatuses': 'All statuses',
        'billing.invoiceNumber': 'Invoice No.',
        'billing.servicePeriod': 'Billing period',
        'billing.totalCharged': 'Total charged',
        'billing.invoiceStatus': 'Invoice status',
        'billing.periodLabel': 'Period',
        'billing.failedToLoadInvoices': 'Failed to load invoices',
        'billing.failedToLoadTopups': 'Failed to load top-ups',
        'billing.failedToLoadLedger': 'Failed to load wallet activity',
        'billing.retry': 'Retry',
        'billing.paidOn': 'Paid {{date}}',
        'common.dashboard': 'Dashboard',
        'common.actions': 'Actions',
        'common.rowsPerPage': 'Rows per page',
        'common.first': 'First',
        'common.previous': 'Previous',
        'common.next': 'Next',
        'common.last': 'Last',
      }
      const base = map[key] ?? key
      if (!data) return base
      return Object.entries(data).reduce((s, [k, v]) => s.replace(`{{${k}}}`, String(v)), base)
    },
    language: 'en',
  }),
}))

const mockCatalog = {
  specs: [],
  packages: [
    { id: 1, credits: 100, amount_minor: 100000, currency: 'IDR', sort_order: 1 },
    { id: 2, credits: 250, amount_minor: 225000, currency: 'IDR', sort_order: 2 },
  ],
}

const mockOverview = {
  wallet: { balance_credits: 500, ledger_entries: [] },
  invoices: [],
  topups: [],
  resources: [],
  upcoming_required_credits: 1000,
}

const mockProfile = {
  company_name: 'PT Acme Corp',
  tax_id: '01.234.567.8-901.000',
  email: 'billing@acme.com',
  phone: '+628123456789',
  address_line1: 'Jalan Sudirman 1',
  city: 'Jakarta',
  postal_code: '12190',
  country: 'ID',
}

describe('Billing page', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    window.history.replaceState({}, '', '/billing')
    ;(billingAPI.getProfile as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockProfile })
    ;(billingAPI.invoices as ReturnType<typeof vi.fn>).mockResolvedValue({ data: { data: [], total: 0 } })
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({ data: { data: [], total: 0 } })
    ;(billingAPI.ledger as ReturnType<typeof vi.fn>).mockResolvedValue({ data: { data: [], total: 0 } })
  })

  afterEach(() => {
    cleanup()
    vi.useRealTimers()
    vi.clearAllMocks()
    window.sessionStorage.clear()
    useAuthStore.setState({ user: null })
    window.history.replaceState({}, '', '/billing')
  })

  it('keeps independent fetch states and shows stale warning on polling failure', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>)
      .mockResolvedValueOnce({ data: mockOverview })
      .mockResolvedValueOnce({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>)
      .mockResolvedValueOnce({ data: mockCatalog })
      .mockRejectedValueOnce(new Error('offline'))
    ;(billingAPI.status as ReturnType<typeof vi.fn>)
      .mockResolvedValueOnce({ data: [] })
      .mockResolvedValueOnce({ data: [] })

    render(<Billing />)

    await waitFor(() => expect(billingAPI.overview).toHaveBeenCalledTimes(1))
    const balanceElements = await screen.findAllByText(/500/, { exact: false })
    expect(balanceElements[0]).toBeInTheDocument()

    const refreshButton = screen.getByRole('button', { name: /Refresh/i })
    await act(async () => fireEvent.click(refreshButton))
    await waitFor(() => expect(screen.getByText(/Showing previously loaded data/i)).toBeInTheDocument())
  })

  it('does not trigger a request loop', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    await waitFor(() => expect(billingAPI.overview).toHaveBeenCalledTimes(1))

    await act(async () => {
      vi.advanceTimersByTime(500)
    })

    expect(billingAPI.overview).toHaveBeenCalledTimes(1)
  })

  it('starts the billing profile request without waiting for the overview', async () => {
    let resolveOverview!: (value: { data: typeof mockOverview }) => void
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockReturnValue(
      new Promise((resolve) => {
        resolveOverview = resolve
      }),
    )
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    await waitFor(() => expect(billingAPI.getProfile).toHaveBeenCalledTimes(1))

    await act(async () => {
      resolveOverview({ data: mockOverview })
    })
    expect(await screen.findByDisplayValue(mockProfile.company_name)).toBeInTheDocument()
  })

  it('reconciles a Duitku return once using topup_ref, strips Duitku params, and ignores URL resultCode', async () => {
    const infoSpy = vi.spyOn(toast, 'info')
    const successSpy = vi.spyOn(toast, 'success')
    window.history.replaceState(
      {},
      '',
      '/billing?payment_return=duitku&topup_ref=topup-duitku-123&merchantOrderId=ORD-1&resultCode=00&reference=REF-9&keep=1',
    )
    ;(billingAPI.reconcileTopupByRef as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 55, status: 'pending', sandbox: true },
    })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    await waitFor(() => expect(billingAPI.reconcileTopupByRef).toHaveBeenCalledTimes(1))
    expect(billingAPI.reconcileTopupByRef).toHaveBeenCalledWith('topup-duitku-123')
    await waitFor(() => expect(billingAPI.overview).toHaveBeenCalledTimes(1))
    // Duitku params stripped while unrelated query params remain intact
    expect(window.location.search).toBe('?keep=1')
    // Backend returned pending despite URL resultCode=00 — never trust URL status or open success popup
    expect(infoSpy).toHaveBeenCalled()
    expect(successSpy).not.toHaveBeenCalled()
    expect(screen.queryByText('Top-up successful')).not.toBeInTheDocument()
    infoSpy.mockRestore()
    successSpy.mockRestore()
  })

  it('shows server-time-adjusted Duitku countdown and WIB deadline, hides Pay at expiry (including after inactive tab), keeps Check Status for pending/expired, and allows late paid', async () => {
    const assignMock = vi.fn()
    const originalLocation = window.location
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, assign: assignMock },
    })

    // Client clock is 10 minutes ahead of server clock; countdown must use server_time offset.
    const serverBaseMs = Date.parse('2026-12-30T15:00:00Z')
    const clientBaseMs = serverBaseMs + 10 * 60 * 1000
    vi.setSystemTime(clientBaseMs)

    const duitkuPending = {
      id: 301,
      credits: 100,
      amount_minor: 100000,
      currency: 'IDR',
      status: 'pending',
      sandbox: true,
      payment_url: 'https://sandbox.duitku.com/pay/301',
      expires_at: new Date(serverBaseMs + 5 * 1000).toISOString(),
      server_time: new Date(serverBaseMs).toISOString(),
      created_at: new Date(serverBaseMs - 60 * 1000).toISOString(),
    }
    const duitkuExpired = {
      id: 302,
      credits: 100,
      amount_minor: 100000,
      currency: 'IDR',
      status: 'expired',
      sandbox: true,
      expires_at: new Date(serverBaseMs - 60 * 1000).toISOString(),
      server_time: new Date(serverBaseMs).toISOString(),
      created_at: new Date(serverBaseMs - 3600 * 1000).toISOString(),
    }
    const nonDuitkuExpired = {
      id: 303,
      credits: 100,
      amount_minor: 100000,
      currency: 'IDR',
      status: 'expired',
      sandbox: false,
      created_at: new Date(serverBaseMs - 7200 * 1000).toISOString(),
    }

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        wallet: { ...mockOverview.wallet, sandbox: true },
        topups: [duitkuPending, duitkuExpired, nonDuitkuExpired],
      },
    })
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: [duitkuPending, duitkuExpired, nonDuitkuExpired], total: 3 },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 301, status: 'paid', sandbox: true },
    })

    const successSpy = vi.spyOn(toast, 'success')
    try {
      render(<Billing />)

      fireEvent.click(await screen.findByRole('tab', { name: /Top-ups/i }))
      const pendingRow = (await screen.findByText('#topup-301')).closest('tr') as HTMLElement
      const expiredDuitkuRow = screen.getByText('#topup-302').closest('tr') as HTMLElement
      const expiredOtherRow = screen.getByText('#topup-303').closest('tr') as HTMLElement

      // Countdown renders inside Status cell (col 3), deadline inside Date cell (col 4), Pay/Check Status in Actions cell (col 5)
      const pendingCells = pendingRow.querySelectorAll('td')
      expect(pendingCells).toHaveLength(6)
      expect(pendingCells[3]).toHaveTextContent('Expires in 00:05')
      expect(pendingCells[4]).toHaveTextContent(/Deadline:.*WIB/)
      expect(pendingCells[4].querySelector('button')).not.toBeInTheDocument()
      expect(pendingCells[5].querySelectorAll('button')).toHaveLength(2)
      expect(screen.getByRole('columnheader', { name: 'Actions' })).toBeInTheDocument()

      // Expired Duitku row hides Pay and Check Status while preserving Expired badge and compact WIB deadline
      expect(expiredDuitkuRow).toHaveTextContent(/expired/i)
      expect(expiredDuitkuRow).toHaveTextContent(/Deadline:.*WIB/)
      expect(expiredDuitkuRow.querySelector('button')).not.toBeInTheDocument()

      // Non-Duitku expired row stays unchanged (no WIB deadline, no Check Status)
      expect(expiredOtherRow).not.toHaveTextContent(/WIB/)
      expect(expiredOtherRow.querySelector('button[title^="Check Status"]')).not.toBeInTheDocument()

      // Advance 2s and verify countdown ticks down instead of freezing on rerender
      await act(async () => {
        vi.advanceTimersByTime(2000)
      })
      expect(pendingRow).toHaveTextContent('Expires in 00:03')

      // Simulate inactive tab jump past deadline and tab becoming visible again
      vi.setSystemTime(clientBaseMs + 10_000)
      await act(async () => {
        document.dispatchEvent(new Event('visibilitychange'))
      })

      expect(pendingRow).not.toHaveTextContent('Expires in')
      expect(pendingRow.querySelectorAll('button')).toHaveLength(1)
      const checkBtn = pendingRow.querySelector('button[title^="Check Status"]') as HTMLButtonElement
      expect(checkBtn).toBeInTheDocument()
      expect(checkBtn).toHaveAttribute(
        'title',
        'Check Status. Checkout deadline passed. If you already paid, check status to confirm.',
      )
      expect(assignMock).not.toHaveBeenCalled()

      // Late paid reconciliation works via Check Status
      await act(async () => fireEvent.click(checkBtn))
      await waitFor(() => expect(billingAPI.reconcileTopup).toHaveBeenCalledWith(301))
      expect(successSpy).toHaveBeenCalledWith(
        'Sandbox payment confirmed. Simulated credits added to your wallet for development use only.',
      )
    } finally {
      successSpy.mockRestore()
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: originalLocation,
      })
    }
  })

  it('persists ambiguous checkout idempotency key in sessionStorage across reload scoped by user, package/amount, and mode, and clears on definite outcome', async () => {
    useAuthStore.setState({
      user: { id: 42, name: 'Buyer', email: 'buyer@example.com', role: 'user' },
    })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, wallet: { ...mockOverview.wallet, sandbox: true } },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>)
      .mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 502, data: {} },
      })
      .mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 422, data: { code: 'TOPUP_REJECTED' } },
      })
      .mockResolvedValueOnce({
        data: { id: 401, status: 'pending', sandbox: true, payment_url: 'https://sandbox.duitku.com/pay/401' },
      })

    const assignMock = vi.fn()
    const originalLocation = window.location
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, assign: assignMock },
    })

    try {
      const firstMount = render(<Billing />)
      fireEvent.click(await screen.findByRole('button', { name: /100/i }))
      const proceed1 = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(proceed1)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(1))

      const persistedKey = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[0][1] as string
      const storageKey = 'runara:topup-idem:v1:u:42:pkg:1:m:sandbox'
      expect(window.sessionStorage.getItem(storageKey)).toBe(persistedKey)
      // Only opaque key stored — no secrets or PII
      expect(window.sessionStorage.length).toBe(1)

      // Simulate full reload (unmount + remount) with same user
      firstMount.unmount()
      const secondMount = render(<Billing />)
      fireEvent.click(await screen.findByRole('button', { name: /100/i }))
      const proceed2 = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(proceed2)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(2))

      // Reused persisted key across reload; definite 422 clears sessionStorage
      expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[1][1]).toBe(persistedKey)
      expect(window.sessionStorage.getItem(storageKey)).toBeNull()

      // Different user must NOT reuse user 42 key, and missing user id writes nothing to sessionStorage
      ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 503, data: {} },
      })
      secondMount.unmount()
      useAuthStore.setState({ user: null })
      const noUserMount = render(<Billing />)
      fireEvent.click(await screen.findByRole('button', { name: /100/i }))
      const proceed3 = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(proceed3)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(3))
      expect(window.sessionStorage.length).toBe(0)
      noUserMount.unmount()

      // Scoped key check for custom amount across user switch
      useAuthStore.setState({
        user: { id: 99, name: 'Other', email: 'other@example.com', role: 'user' },
      })
      ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 409, data: { code: 'TOPUP_RECOVERY_REQUIRED' } },
      })
      render(<Billing />)
      const customInput = await screen.findByLabelText(/Enter amount \(IDR\)/i)
      await act(async () => {
        fireEvent.change(customInput, { target: { value: '50000' } })
      })
      await act(async () => {
        fireEvent.click(screen.getByRole('button', { name: 'Top up' }))
      })
      const proceed4 = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(proceed4)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(4))
      expect(window.sessionStorage.getItem('runara:topup-idem:v1:u:99:amt:50000:m:sandbox')).toBeTruthy()
      expect(window.sessionStorage.getItem('runara:topup-idem:v1:u:42:amt:50000:m:sandbox')).toBeNull()
    } finally {
      ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockReset()
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: originalLocation,
      })
    }
  })

  it('prevents redirect when clicking Pay right after Duitku deadline passes before the next countdown tick', async () => {
    const assignMock = vi.fn()
    const originalLocation = window.location
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, assign: assignMock },
    })

    const serverBaseMs = Date.parse('2026-12-30T15:00:00Z')
    vi.setSystemTime(serverBaseMs)

    const duitkuPending = {
      id: 304,
      credits: 100,
      amount_minor: 100000,
      currency: 'IDR',
      status: 'pending',
      sandbox: true,
      payment_url: 'https://sandbox.duitku.com/pay/304',
      expires_at: new Date(serverBaseMs + 2000).toISOString(),
      server_time: new Date(serverBaseMs).toISOString(),
      created_at: new Date(serverBaseMs - 60 * 1000).toISOString(),
    }

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        wallet: { ...mockOverview.wallet, sandbox: true },
        topups: [duitkuPending],
      },
    })
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: [duitkuPending], total: 1 },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    const infoSpy = vi.spyOn(toast, 'info')
    try {
      render(<Billing />)
      fireEvent.click(await screen.findByRole('tab', { name: /Top-ups/i }))
      const payBtn = await screen.findByRole('button', { name: /^Pay$/i })

      // Move system time past deadline without firing interval tick yet
      vi.setSystemTime(serverBaseMs + 5000)
      await act(async () => fireEvent.click(payBtn))

      expect(assignMock).not.toHaveBeenCalled()
      expect(infoSpy).toHaveBeenCalledWith(
        'Checkout deadline passed. If you already paid, check status to confirm.',
      )
    } finally {
      infoSpy.mockRestore()
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: originalLocation,
      })
    }
  })

  it('shows info (not failure) toast for Duitku expired and pending-past-deadline across return, create, and manual reconcile', async () => {
    const infoSpy = vi.spyOn(toast, 'info')
    const errorSpy = vi.spyOn(toast, 'error')
    const serverBaseMs = Date.parse('2026-12-30T15:00:00Z')
    vi.setSystemTime(serverBaseMs)

    try {
      // 1. Return URL payment_return=duitku with status=expired
      window.history.replaceState({}, '', '/billing?payment_return=duitku&topup_ref=topup-exp-1')
      ;(billingAPI.reconcileTopupByRef as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
        data: { id: 601, status: 'expired', sandbox: true },
      })
      ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
        data: {
          ...mockOverview,
          wallet: { ...mockOverview.wallet, sandbox: true },
          topups: [{
            id: 602,
            credits: 100,
            amount_minor: 100000,
            currency: 'IDR',
            status: 'pending',
            sandbox: true,
            expires_at: new Date(serverBaseMs - 5000).toISOString(),
            server_time: new Date(serverBaseMs).toISOString(),
            created_at: new Date(serverBaseMs - 60_000).toISOString(),
          }],
        },
      })
      ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({
        data: {
          data: [{
            id: 602,
            credits: 100,
            amount_minor: 100000,
            currency: 'IDR',
            status: 'pending',
            sandbox: true,
            expires_at: new Date(serverBaseMs - 5000).toISOString(),
            server_time: new Date(serverBaseMs).toISOString(),
            created_at: new Date(serverBaseMs - 60_000).toISOString(),
          }],
          total: 1,
        },
      })
      ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
      ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

      render(<Billing />)

      await waitFor(() => expect(billingAPI.reconcileTopupByRef).toHaveBeenCalledWith('topup-exp-1'))
      expect(infoSpy).toHaveBeenCalledWith('Checkout expired.')
      expect(errorSpy).not.toHaveBeenCalledWith('Payment failed or expired.')

      // 2. Manual reconcile returning pending past deadline -> info checkoutDeadlinePassed
      ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
        data: {
          id: 602,
          status: 'pending',
          sandbox: true,
          expires_at: new Date(serverBaseMs - 5000).toISOString(),
          server_time: new Date(serverBaseMs).toISOString(),
        },
      })
      fireEvent.click(await screen.findByRole('tab', { name: /Top-ups/i }))
      const checkBtn = await screen.findByRole('button', { name: /Check Status/i })
      await act(async () => {
        fireEvent.click(checkBtn)
      })
      await waitFor(() => expect(billingAPI.reconcileTopup).toHaveBeenCalledWith(602))
      expect(infoSpy).toHaveBeenCalledWith('Checkout deadline passed. If you already paid, check status to confirm.')

      // 3. Manual reconcile returning Duitku expired -> info expiredCheckoutNotice (not error, no removed Check Status instruction)
      ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
        data: {
          id: 602,
          status: 'expired',
          sandbox: true,
          expires_at: new Date(serverBaseMs - 5000).toISOString(),
          server_time: new Date(serverBaseMs).toISOString(),
        },
      })
      infoSpy.mockClear()
      await act(async () => {
        fireEvent.click(checkBtn)
      })
      await waitFor(() => expect(billingAPI.reconcileTopup).toHaveBeenCalledTimes(2))
      expect(infoSpy).toHaveBeenCalledWith('Checkout expired.')
      expect(errorSpy).not.toHaveBeenCalledWith('Payment failed or expired.')

      // 4. createTopup returning Duitku expired -> info expiredCheckoutNotice (not error, no removed Check Status instruction)
      ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
        data: {
          id: 603,
          status: 'expired',
          sandbox: true,
          expires_at: new Date(serverBaseMs - 5000).toISOString(),
          server_time: new Date(serverBaseMs).toISOString(),
        },
      })
      infoSpy.mockClear()
      fireEvent.click(await screen.findByRole('button', { name: /100/i }))
      const proceedBtn = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(proceedBtn)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(1))
      expect(infoSpy).toHaveBeenCalledWith('Checkout expired.')
      expect(errorSpy).not.toHaveBeenCalledWith('Payment failed or expired.')
    } finally {
      infoSpy.mockRestore()
      errorSpy.mockRestore()
      ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockReset()
      ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockReset()
      ;(billingAPI.reconcileTopupByRef as ReturnType<typeof vi.fn>).mockReset()
    }
  })

  it('clears in-memory idempotency keys when authenticated user changes without reload', async () => {
    useAuthStore.setState({
      user: { id: 10, name: 'User A', email: 'a@example.com', role: 'user' },
    })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, wallet: { ...mockOverview.wallet, sandbox: true } },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>)
      .mockRejectedValueOnce({ isAxiosError: true, response: { status: 502, data: {} } })
      .mockRejectedValueOnce({ isAxiosError: true, response: { status: 502, data: {} } })

    try {
      render(<Billing />)

      // User A gets ambiguous 502 -> retains keyA in memory and sessionStorage
      fireEvent.click(await screen.findByRole('button', { name: /100/i }))
      const proceedA = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(proceedA)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(1))
      const keyA = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[0][1] as string

      // Switch authenticated user to User B in the same mounted component
      await act(async () => {
        useAuthStore.setState({
          user: { id: 20, name: 'User B', email: 'b@example.com', role: 'user' },
        })
      })
      await act(async () => {
        fireEvent.click(proceedA)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(2))
      const keyB = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[1][1] as string

      expect(keyB).not.toBe(keyA)
      expect(window.sessionStorage.getItem('runara:topup-idem:v1:u:10:pkg:1:m:sandbox')).toBe(keyA)
      expect(window.sessionStorage.getItem('runara:topup-idem:v1:u:20:pkg:1:m:sandbox')).toBe(keyB)
    } finally {
      ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockReset()
    }
  })

  it('retains idempotency key in memory and sessionStorage on HTTP 429 after timeout across remount for package and custom topups', async () => {
    const errorSpy = vi.spyOn(toast, 'error')
    useAuthStore.setState({
      user: { id: 77, name: 'Retry User', email: 'retry@example.com', role: 'user' },
    })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, wallet: { ...mockOverview.wallet, sandbox: true } },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>)
      // Package flow: timeout -> 429 -> remount retry succeeds with same key
      .mockRejectedValueOnce({ isAxiosError: true, code: 'ECONNABORTED' })
      .mockRejectedValueOnce({ isAxiosError: true, response: { status: 429, data: {} } })
      .mockResolvedValueOnce({
        data: { id: 701, status: 'pending', sandbox: true, payment_url: 'https://sandbox.duitku.com/pay/701' },
      })
      // Custom flow: timeout -> 429 -> remount retry succeeds with same key
      .mockRejectedValueOnce({ isAxiosError: true, code: 'ETIMEDOUT' })
      .mockRejectedValueOnce({ isAxiosError: true, response: { status: 429, data: {} } })
      .mockResolvedValueOnce({
        data: { id: 702, status: 'pending', sandbox: true, payment_url: 'https://sandbox.duitku.com/pay/702' },
      })

    const assignMock = vi.fn()
    const originalLocation = window.location
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, assign: assignMock },
    })

    try {
      // Package checkout
      const pkgMount1 = render(<Billing />)
      fireEvent.click(await screen.findByRole('button', { name: /100/i }))
      const pkgProceed = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(pkgProceed)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(1))
      const pkgKey = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[0][1] as string
      const pkgStorageKey = 'runara:topup-idem:v1:u:77:pkg:1:m:sandbox'
      expect(window.sessionStorage.getItem(pkgStorageKey)).toBe(pkgKey)

      // Retry hits HTTP 429 -> same key kept in memory and sessionStorage, existing error toast shown
      await act(async () => {
        fireEvent.click(pkgProceed)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(2))
      expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[1][1]).toBe(pkgKey)
      expect(window.sessionStorage.getItem(pkgStorageKey)).toBe(pkgKey)
      expect(errorSpy).toHaveBeenCalledWith('billing.topupStartFailed')

      // Remount (reload) and retry -> reuses same package key, clears storage after redirect
      pkgMount1.unmount()
      const pkgMount2 = render(<Billing />)
      fireEvent.click(await screen.findByRole('button', { name: /100/i }))
      const pkgProceed2 = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(pkgProceed2)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(3))
      expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[2][1]).toBe(pkgKey)
      expect(window.sessionStorage.getItem(pkgStorageKey)).toBeNull()
      pkgMount2.unmount()

      // Custom amount checkout
      const customMount1 = render(<Billing />)
      const customInput1 = await screen.findByLabelText(/Enter amount \(IDR\)/i)
      await act(async () => {
        fireEvent.change(customInput1, { target: { value: '50000' } })
      })
      await act(async () => {
        fireEvent.click(screen.getByRole('button', { name: 'Top up' }))
      })
      const customProceed1 = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(customProceed1)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(4))
      const customKey = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[3][1] as string
      const customStorageKey = 'runara:topup-idem:v1:u:77:amt:50000:m:sandbox'
      expect(window.sessionStorage.getItem(customStorageKey)).toBe(customKey)

      // Retry hits HTTP 429 -> same key kept in memory and sessionStorage
      await act(async () => {
        fireEvent.click(customProceed1)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(5))
      expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[4][1]).toBe(customKey)
      expect(window.sessionStorage.getItem(customStorageKey)).toBe(customKey)

      // Remount (reload) and retry -> reuses same custom key, clears storage after redirect
      customMount1.unmount()
      render(<Billing />)
      const customInput2 = await screen.findByLabelText(/Enter amount \(IDR\)/i)
      await act(async () => {
        fireEvent.change(customInput2, { target: { value: '50000' } })
      })
      await act(async () => {
        fireEvent.click(screen.getByRole('button', { name: 'Top up' }))
      })
      const customProceed2 = await screen.findByRole('button', { name: /Proceed to Payment/i })
      await act(async () => {
        fireEvent.click(customProceed2)
      })
      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(6))
      expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[5][1]).toBe(customKey)
      expect(window.sessionStorage.getItem(customStorageKey)).toBeNull()
    } finally {
      errorSpy.mockRestore()
      ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockReset()
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: originalLocation,
      })
    }
  })

  it('omits top-up Actions column when displayed rows are only paid or expired', async () => {
    const paidTopup = {
      id: 305,
      credits: 100,
      amount_minor: 100000,
      currency: 'IDR',
      status: 'paid',
      sandbox: true,
      paid_at: '2026-12-30T15:05:00Z',
      created_at: '2026-12-30T15:00:00Z',
    }
    const expiredDuitkuTopup = {
      id: 306,
      credits: 10,
      amount_minor: 10000,
      currency: 'IDR',
      status: 'expired',
      sandbox: true,
      expires_at: '2026-12-31T06:18:00Z',
      server_time: '2026-12-31T06:20:00Z',
      created_at: '2026-12-31T05:18:00Z',
    }
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        wallet: { ...mockOverview.wallet, sandbox: true },
        topups: [paidTopup, expiredDuitkuTopup],
      },
    })
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: [paidTopup, expiredDuitkuTopup], total: 2 },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)
    fireEvent.click(await screen.findByRole('tab', { name: /Top-ups/i }))
    const paidRow = (await screen.findByText('#topup-305')).closest('tr') as HTMLElement
    const expiredRow = screen.getByText('#topup-306').closest('tr') as HTMLElement
    expect(paidRow.querySelectorAll('td')).toHaveLength(5)
    expect(expiredRow.querySelectorAll('td')).toHaveLength(5)
    expect(expiredRow).toHaveTextContent(/expired/i)
    expect(expiredRow).toHaveTextContent(/Deadline:.*WIB/)
    expect(expiredRow.querySelector('button')).not.toBeInTheDocument()
    expect(screen.queryByRole('columnheader', { name: 'Actions' })).not.toBeInTheDocument()
  })

  it('uses unified spendable wallet balance in development sandbox mode without separate sandbox balance card', async () => {
    const sandboxTopup = {
      id: 77,
      credits: 50,
      amount_minor: 50000,
      currency: 'IDR',
      status: 'pending',
      sandbox: true,
      payment_url: 'https://sandbox.duitku.com/topup/77',
      created_at: '2026-08-01T00:00:00Z',
    }
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        wallet: {
          ...mockOverview.wallet,
          balance_credits: 250,
          sandbox: true,
        },
        topups: [sandboxTopup],
      },
    })
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: [sandboxTopup], total: 1 },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 77, status: 'pending', sandbox: true },
    })

    render(<Billing />)

    expect(await screen.findByText(/Sandbox mode active: payments are simulated/i)).toBeInTheDocument()
    expect(screen.queryByText('Sandbox Balance')).not.toBeInTheDocument()
    expect(screen.getByTitle('250 Credits')).toBeInTheDocument()

    // Open checkout confirmation before redirecting — must explain development-only usage and progress unified wallet balance
    fireEvent.click(screen.getByRole('button', { name: /100/i }))
    expect(await screen.findByText(/Review this sandbox checkout/i)).toBeInTheDocument()
    expect(screen.getByText(/Simulated credits to add/i)).toBeInTheDocument()
    expect(screen.getByText(/This is a sandbox checkout/i)).toBeInTheDocument()
    expect(screen.getByText('Wallet Balance')).toBeInTheDocument()
    expect(screen.getByText('350 credits')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Cancel/i }))

    // Switch to Top-ups tab to inspect sandbox topup badge & trigger manual pending recheck
    fireEvent.click(screen.getByRole('tab', { name: /Top-ups/i }))
    expect(await screen.findByText('Sandbox')).toBeInTheDocument()
    expect(screen.getByText(/\+50 simulated credits/i)).toBeInTheDocument()
    const recheckBtn = screen.getByRole('button', { name: /Check Status/i })
    await act(async () => fireEvent.click(recheckBtn))
    await waitFor(() => expect(billingAPI.reconcileTopup).toHaveBeenCalledTimes(1))
    expect(billingAPI.reconcileTopup).toHaveBeenCalledWith(77)
  }, 15_000)

  it('opens hosted checkout for pending sandbox payment_url without QR modal or 5s polling', async () => {
    const assignMock = vi.fn()
    const originalLocation = window.location
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, assign: assignMock },
    })

    const sandboxTopup = {
      id: 88,
      credits: 100,
      amount_minor: 100000,
      currency: 'IDR',
      status: 'pending',
      sandbox: true,
      payment_token: '00020101021226680016ID.CO.SHOPEE.WWW',
      payment_url: 'https://sandbox.duitku.com/topup/88',
      created_at: '2026-08-01T00:00:00Z',
    }
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        wallet: { ...mockOverview.wallet, sandbox: true },
        topups: [sandboxTopup],
      },
    })
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: [sandboxTopup], total: 1 },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    try {
      render(<Billing />)

      fireEvent.click(await screen.findByRole('tab', { name: /Top-ups/i }))
      const payBtn = await screen.findByRole('button', { name: /^Pay$/i })
      fireEvent.click(payBtn)

      expect(assignMock).toHaveBeenCalledWith('https://sandbox.duitku.com/topup/88')
      expect(screen.queryByText('Top-up Payment')).not.toBeInTheDocument()
      expect(screen.queryByText('Scan QRIS via Mobile Banking / E-Wallet')).not.toBeInTheDocument()

      // Advance well past 5s modal polling interval — zero automatic reconcileTopup calls should occur
      await act(async () => {
        vi.advanceTimersByTime(15_000)
      })
      expect(billingAPI.reconcileTopup).not.toHaveBeenCalled()
    } finally {
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: originalLocation,
      })
    }
  })

  it('redirects sandbox createTopup via payment_url even if payment_token starts with 000201 without opening QR modal', async () => {
    const assignMock = vi.fn()
    const originalLocation = window.location
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, assign: assignMock },
    })

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        wallet: { ...mockOverview.wallet, sandbox: true },
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        id: 89,
        credits: 100,
        amount_minor: 100000,
        currency: 'IDR',
        status: 'pending',
        sandbox: true,
        payment_token: '00020101021226680016ID.CO.SHOPEE.WWW',
        payment_url: 'https://sandbox.duitku.com/pay/89',
      },
    })

    try {
      render(<Billing />)

      fireEvent.click(await screen.findByRole('button', { name: /100/i }))
      fireEvent.click(await screen.findByRole('button', { name: /Proceed to Payment/i }))

      await waitFor(() => expect(assignMock).toHaveBeenCalledWith('https://sandbox.duitku.com/pay/89'))
      expect(billingAPI.createTopup).toHaveBeenCalledWith(1, expect.any(String), undefined, true)
      expect(screen.queryByText('Top-up Payment')).not.toBeInTheDocument()
      expect(screen.queryByText('Scan QRIS via Mobile Banking / E-Wallet')).not.toBeInTheDocument()

      await act(async () => {
        vi.advanceTimersByTime(15_000)
      })
      expect(billingAPI.reconcileTopup).not.toHaveBeenCalled()
    } finally {
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: originalLocation,
      })
    }
  })

  it('reloads billing and releases key on 409 TOPUP_MODE_CHANGED before next confirmation', async () => {
    const infoSpy = vi.spyOn(toast, 'info')
    ;(billingAPI.overview as ReturnType<typeof vi.fn>)
      .mockResolvedValueOnce({
        data: { ...mockOverview, wallet: { ...mockOverview.wallet, sandbox: true } },
      })
      .mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>)
      .mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 409, data: { code: 'TOPUP_MODE_CHANGED' } },
      })
      .mockResolvedValueOnce({
        data: { id: 91, status: 'pending', payment_url: 'https://app.midtrans.com/pay/91' },
      })

    render(<Billing />)

    fireEvent.click(await screen.findByRole('button', { name: /100/i }))
    fireEvent.click(await screen.findByRole('button', { name: /Proceed to Payment/i }))

    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(1))
    expect(billingAPI.createTopup).toHaveBeenCalledWith(1, expect.any(String), undefined, true)
    await waitFor(() => expect(billingAPI.overview).toHaveBeenCalledTimes(2))
    expect(screen.queryByText('Confirm Credit Purchase')).not.toBeInTheDocument()
    expect(infoSpy).toHaveBeenCalledWith(
      'Payment mode changed. Billing details have been refreshed. Please review and confirm again.',
    )

    // Reopen confirmation after reload — must pass expectedSandbox=false and a fresh key
    const firstKey = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[0][1]
    const assignMock = vi.fn()
    const originalLocation = window.location
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, assign: assignMock },
    })
    try {
      fireEvent.click(screen.getByRole('button', { name: /100/i }))
      fireEvent.click(await screen.findByRole('button', { name: /Proceed to Payment/i }))

      await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(2))
      const secondCall = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[1]
      expect(secondCall[1]).not.toBe(firstKey)
      expect(secondCall[3]).toBe(false)
    } finally {
      Object.defineProperty(window, 'location', { configurable: true, value: originalLocation })
      infoSpy.mockRestore()
    }
  })

  it('retains key on 409 TOPUP_RECOVERY_REQUIRED and all 5xx (500/502/504), releases on 422 TOPUP_REJECTED, and prevents stale custom amount key reuse', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, wallet: { ...mockOverview.wallet, sandbox: true } },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>)
      .mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 409, data: { code: 'TOPUP_RECOVERY_REQUIRED' } },
      })
      .mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 500, data: {} },
      })
      .mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 504, data: {} },
      })
      .mockRejectedValueOnce({
        isAxiosError: true,
        response: { status: 422, data: { code: 'TOPUP_REJECTED' } },
      })
      .mockResolvedValueOnce({
        data: { id: 92, status: 'pending', sandbox: true },
      })

    render(<Billing />)

    const customInput = await screen.findByLabelText(/Enter amount \(IDR\)/i)
    await act(async () => {
      fireEvent.change(customInput, { target: { value: '50000' } })
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Top up' }))
    })

    const proceedBtn = await screen.findByRole('button', { name: /Proceed to Payment/i })
    // 1st attempt: 409 TOPUP_RECOVERY_REQUIRED -> retain key & reload history
    await act(async () => fireEvent.click(proceedBtn))
    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(1))
    const key1 = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[0][1]
    expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[0]).toEqual([0, key1, 50000, true])

    // 2nd attempt same amount: 500 -> retains key1
    await act(async () => fireEvent.click(proceedBtn))
    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(2))
    expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[1][1]).toBe(key1)

    // 3rd attempt same amount: 504 -> retains key1
    await act(async () => fireEvent.click(proceedBtn))
    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(3))
    expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[2][1]).toBe(key1)

    // 4th attempt same amount: 422 TOPUP_REJECTED -> uses key1, then releases key
    await act(async () => fireEvent.click(proceedBtn))
    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(4))
    expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[3][1]).toBe(key1)

    // 5th attempt same amount after definite rejection -> gets fresh key2; pending sandbox without URL keeps key2 & closes modal
    await act(async () => fireEvent.click(proceedBtn))
    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(5))
    const key2 = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[4][1]
    expect(key2).not.toBe(key1)
    await waitFor(() => expect(screen.queryByText('Confirm Credit Purchase')).not.toBeInTheDocument())

    // Changing custom amount to 60000 must NOT reuse key2
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
      data: { id: 93, status: 'pending', sandbox: true },
    })
    await act(async () => {
      fireEvent.change(customInput, { target: { value: '60000' } })
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Top up' }))
    })
    await act(async () => {
      fireEvent.click(await screen.findByRole('button', { name: /Proceed to Payment/i }))
    })

    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(6))
    const key3 = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[5][1]
    expect(key3).not.toBe(key2)
    expect((billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[5]).toEqual([0, key3, 60000, true])
  })

  it('closes open sandbox confirmation when overview reload switches to live mode so user must re-confirm', async () => {
    const infoSpy = vi.spyOn(toast, 'info')
    ;(billingAPI.overview as ReturnType<typeof vi.fn>)
      .mockResolvedValueOnce({
        data: { ...mockOverview, wallet: { ...mockOverview.wallet, sandbox: true } },
      })
      .mockResolvedValueOnce({
        data: { ...mockOverview, wallet: { ...mockOverview.wallet } },
      })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    // Open confirmation dialog in sandbox mode
    const pkgButton = await screen.findByRole('button', { name: /100/i })
    fireEvent.click(pkgButton)
    expect(await screen.findByText(/Review this sandbox checkout/i)).toBeInTheDocument()

    // Simulate background overview reload (via usePolling) transitioning account from sandbox to live
    const pollCalls = (usePolling as ReturnType<typeof vi.fn>).mock.calls
    const latestPollCallback = pollCalls[pollCalls.length - 1]?.[0] as (() => void) | undefined
    expect(latestPollCallback).toBeTypeOf('function')
    await act(async () => {
      latestPollCallback?.()
    })

    await waitFor(() => {
      expect(screen.queryByText('Confirm Credit Purchase')).not.toBeInTheDocument()
    })
    expect(billingAPI.createTopup).not.toHaveBeenCalled()
    expect(infoSpy).toHaveBeenCalledWith(
      'Payment mode changed. Billing details have been refreshed. Please review and confirm again.',
    )
    infoSpy.mockRestore()
  })

  it('disables checkout and explains when wallet.topup_enabled is false, and supports Midtrans sandbox hosted redirect & return', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        wallet: {
          ...mockOverview.wallet,
          topup_enabled: false,
        },
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    const { unmount } = render(<Billing />)

    expect(await screen.findByText('Top-up checkout is currently disabled for this account.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /100/i })).toBeDisabled()
    expect(screen.getByLabelText(/Enter amount \(IDR\)/i)).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Top up' })).toBeDisabled()
    unmount()

    // Midtrans sandbox return cleans Midtrans params and reconciles once without trusting URL transaction_status
    const infoSpy = vi.spyOn(toast, 'info')
    const successSpy = vi.spyOn(toast, 'success')
    window.history.replaceState(
      {},
      '',
      '/billing?payment_return=midtrans&topup_ref=topup-midtrans-sb-1&order_id=ORD-9&status_code=200&transaction_status=settlement',
    )
    ;(billingAPI.reconcileTopupByRef as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 95, status: 'pending', sandbox: true, payment_url: 'https://app.sandbox.midtrans.com/snap/v4/redirection/tok' },
    })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, wallet: { ...mockOverview.wallet, sandbox: true, topup_enabled: true } },
    })

    render(<Billing />)

    await waitFor(() => expect(billingAPI.reconcileTopupByRef).toHaveBeenCalledWith('topup-midtrans-sb-1'))
    expect(billingAPI.reconcileTopupByRef).toHaveBeenCalledTimes(1)
    expect(window.location.search).toBe('')
    expect(infoSpy).toHaveBeenCalled()
    expect(successSpy).not.toHaveBeenCalled()
    infoSpy.mockRestore()
    successSpy.mockRestore()
  })

  it('reconciles a Duitku top-up after payment redirect using topup_ref and shows a single dismissible success dialog without duplicate toast', async () => {
    const successSpy = vi.spyOn(toast, 'success')
    window.history.replaceState({}, '', '/billing?payment_return=duitku&topup_ref=topup-abcdef0123456789abcdef0123456789')
    ;(billingAPI.reconcileTopupByRef as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        id: 42,
        status: 'paid',
        sandbox: true,
        credits: 100,
        amount_minor: 100000,
        currency: 'IDR',
      },
    })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    const { unmount } = render(<Billing />)

    await waitFor(() =>
      expect(billingAPI.reconcileTopupByRef).toHaveBeenCalledWith('topup-abcdef0123456789abcdef0123456789'),
    )
    expect(billingAPI.reconcileTopupByRef).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(billingAPI.overview).toHaveBeenCalledTimes(1))
    expect(window.location.search).toBe('')

    expect(await screen.findByText('Top-up successful')).toBeInTheDocument()
    const dialog = screen.getByRole('dialog')
    expect(dialog).toHaveTextContent('Sandbox')
    expect(dialog).toHaveTextContent('Simulated credits are for development only.')
    expect(dialog).toHaveTextContent('+100 simulated credits')
    expect(dialog).toHaveTextContent(/IDR\s*100[,.]000/)
    expect(dialog.querySelector('[data-slot="dialog-close"]')).not.toBeInTheDocument()
    expect(successSpy).not.toHaveBeenCalled()

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Done' }))
    })
    await waitFor(() => expect(screen.queryByText('Top-up successful')).not.toBeInTheDocument())

    // Simulated refresh after URL params were stripped must not re-reconcile or reopen dialog
    unmount()
    render(<Billing />)
    await waitFor(() => expect(billingAPI.overview).toHaveBeenCalledTimes(2))
    expect(billingAPI.reconcileTopupByRef).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('Top-up successful')).not.toBeInTheDocument()

    successSpy.mockRestore()
  })

  it('reconciles a Duitku top-up return with topup_id fallback once', async () => {
    window.history.replaceState({}, '', '/billing?payment_return=duitku&topup_id=42')
    ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 42, status: 'paid', sandbox: true },
    })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    await waitFor(() => expect(billingAPI.reconcileTopup).toHaveBeenCalledWith(42))
    expect(billingAPI.reconcileTopup).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(billingAPI.overview).toHaveBeenCalledTimes(1))
    expect(window.location.search).toBe('')
  })

  it('shows the period end instead of promising renewal when auto-renew is disabled', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        resources: [
          {
            resource_id: 7,
            resource_type: 'project',
            resource_name: 'Storefront',
            spec_name: 'Starter',
            monthly_credits: 75,
            status: 'active',
           current_period_start: '2026-08-01T00:00:00Z',
           next_invoice_at: '2026-09-01T00:00:00Z',
            auto_renew: false,
          },
        ],
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

   expect(await screen.findByText('Storefront')).toBeInTheDocument()
   expect(screen.getByText('Current period: Aug 1, 2026 to Sep 1, 2026')).toBeInTheDocument()
   expect(screen.getByText('Service period ends on Sep 1, 2026')).toBeInTheDocument()
   expect(screen.queryByText('Renews on Sep 1, 2026')).not.toBeInTheDocument()
    expect(screen.getByRole('switch')).toBeInTheDocument()
    expect(screen.getByRole('switch')).not.toBeChecked()
    expect(screen.getByRole('columnheader', { name: 'Auto-renew' })).toBeVisible()
    expect(screen.getByRole('switch')).toHaveAccessibleDescription(translations.en.billing.resourceAutoRenewHint)
    expect(screen.queryByRole('button', { name: 'Pay now' })).not.toBeInTheDocument()
  })

  it('paginates billing resources to keep the page compact', async () => {
    const resources = Array.from({ length: 12 }, (_, index) => ({
      resource_id: index + 1,
      resource_type: 'project' as const,
      resource_name: `Project ${index + 1}`,
      spec_name: 'Starter',
      monthly_credits: 75,
      status: 'active',
      current_period_start: '2026-09-01T00:00:00Z',
      next_invoice_at: '2026-10-01T00:00:00Z',
      auto_renew: true,
    }))

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, resources },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    expect(await screen.findByText('Project 1')).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Actions' })).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Auto-renew' })).toBeInTheDocument()
    expect(screen.getAllByText(translations.en.billing.resourceAutoRenewHint)).toHaveLength(1)
    expect(screen.getByText(translations.en.billing.resourceAutoRenewHint).closest('table')).toBeNull()
    expect(screen.getByText('Project 10')).toBeInTheDocument()
    expect(screen.queryByText('Project 11')).not.toBeInTheDocument()

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Next' })))

    expect(await screen.findByText('Project 11')).toBeInTheDocument()
    expect(screen.getByText('Project 12')).toBeInTheDocument()
    expect(screen.queryByText('Project 1')).not.toBeInTheDocument()
  })

  it('reuses the idempotency key when an ambiguous checkout attempt fails', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockRejectedValue(new Error('offline'))

    render(<Billing />)

    await waitFor(() => screen.getByText(/^100$/))

    const packageButton = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(packageButton))

    const proceedButton = await screen.findByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceedButton))

    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(1))

    const firstKey = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[0][1]
    expect(firstKey).toMatch(/^[0-9a-f]{32}$/)

    // Attempting again in the confirmation modal
    await act(async () => fireEvent.click(proceedButton))

    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledTimes(2))

    const secondKey = (billingAPI.createTopup as ReturnType<typeof vi.fn>).mock.calls[1][1]
    expect(secondKey).toBe(firstKey)
  })

  it('toggles auto-renew and refreshes the overview', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>)
      .mockResolvedValueOnce({
        data: {
          ...mockOverview,
          resources: [
            {
              resource_id: 7,
              resource_type: 'project',
              resource_name: 'Storefront',
              spec_name: 'Starter',
              monthly_credits: 75,
              status: 'active',
              current_period_start: '2026-08-01T00:00:00Z',
              next_invoice_at: '2026-09-01T00:00:00Z',
              auto_renew: false,
            },
          ],
        },
      })
      .mockResolvedValueOnce({
        data: {
          ...mockOverview,
          resources: [
            {
              resource_id: 7,
              resource_type: 'project',
              resource_name: 'Storefront',
              spec_name: 'Starter',
              monthly_credits: 75,
              status: 'active',
              current_period_start: '2026-08-01T00:00:00Z',
              next_invoice_at: '2026-09-01T00:00:00Z',
              auto_renew: true,
            },
          ],
        },
      })
    ;(billingAPI.updateAutoRenew as ReturnType<typeof vi.fn>).mockResolvedValue({})
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

   const toggle = await screen.findByRole('switch')
   expect(toggle).not.toBeChecked()

   await act(async () => fireEvent.click(toggle))
    const confirmButton = await screen.findByRole('button', { name: 'Confirm' })
    await act(async () => fireEvent.click(confirmButton))

   await waitFor(() => expect(billingAPI.updateAutoRenew).toHaveBeenCalledWith(7, 'project', true))
   await waitFor(() => expect(toggle).toBeChecked())
 })

  it('blocks topup when billing profile is incomplete', async () => {
    ;(billingAPI.getProfile as ReturnType<typeof vi.fn>).mockResolvedValue({ data: { company_name: '', email: '' } })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    await waitFor(() => screen.getByText(/^100$/))

    const packageButton = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(packageButton))

    expect(billingAPI.createTopup).not.toHaveBeenCalled()
  })

  it('scrolls the main container, not the shell, when a top-up is blocked', async () => {
    ;(billingAPI.getProfile as ReturnType<typeof vi.fn>).mockResolvedValue({ data: { company_name: '', email: '' } })
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    // The dashboard shell wraps <main> in overflow-hidden boxes. scrollIntoView
    // would scroll those too and drag the sidebar/header out of view.
    const scrollIntoView = vi.fn()
    Element.prototype.scrollIntoView = scrollIntoView
    const main = document.createElement('main')
    main.id = 'main-content'
    const scrollTo = vi.fn()
    main.scrollTo = scrollTo as unknown as typeof main.scrollTo
    document.body.appendChild(main)

    render(<Billing />)
    await waitFor(() => screen.getByText(/^100$/))

    const packageButton = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(packageButton))

    expect(scrollTo).toHaveBeenCalled()
    expect(scrollIntoView).not.toHaveBeenCalled()
    main.remove()
  })

  it('validates phone numbers correctly for Indonesian and international formats', () => {
    expect(isValidPhoneNumber('081234567890', 'ID')).toBe(true)
    expect(isValidPhoneNumber('+6281234567890', 'ID')).toBe(true)
    expect(isValidPhoneNumber('6281234567890', 'ID')).toBe(true)
    expect(isValidPhoneNumber('81234567890', 'ID')).toBe(true)
    expect(isValidPhoneNumber('123', 'ID')).toBe(false)
  })

  it('renders valid user project name containing hash without masking and falls back to localized unnamed service when empty', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        resources: [
          {
            resource_id: 42,
            resource_type: 'project',
            resource_name: 'Project #42',
            spec_name: 'Starter',
            monthly_credits: 75,
            status: 'active',
            current_period_start: '2026-08-01T00:00:00Z',
            next_invoice_at: '2026-09-01T00:00:00Z',
            auto_renew: false,
          },
          {
            resource_id: 99,
            resource_type: 'database',
            resource_name: '',
            spec_name: 'Starter DB',
            monthly_credits: 100,
            status: 'active',
            current_period_start: '2026-08-01T00:00:00Z',
            next_invoice_at: '2026-09-01T00:00:00Z',
            auto_renew: false,
          },
        ],
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    // Explicit name with hash must be displayed intact
    expect(await screen.findByText('Project #42')).toBeInTheDocument()
    // Empty resource name must fall back to localized unnamed service
    expect(await screen.findByText('Database Service')).toBeInTheDocument()
  })

  it('opens top-up confirmation modal when a package is clicked and allows cancelling', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    await waitFor(() => screen.getByText(/^100$/))

    const packageButton = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(packageButton))

    expect(await screen.findByText('Confirm Credit Purchase')).toBeInTheDocument()
    expect(screen.getByText('+100')).toBeInTheDocument()
    expect(screen.getByText('Fixed Package')).toBeInTheDocument()

    const cancelButton = screen.getByRole('button', { name: 'Cancel' })
    await act(async () => fireEvent.click(cancelButton))

    expect(billingAPI.createTopup).not.toHaveBeenCalled()
  })

  it('opens top-up confirmation modal for custom amount input and proceeds with topup', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 99, payment_url: 'https://sandbox.duitku.com/pay/test' },
    })

    render(<Billing />)

    const input = await screen.findByLabelText(/Enter amount \(IDR\)/i)
    await act(async () => {
      fireEvent.change(input, { target: { value: '50000' } })
    })

    const topupButton = screen.getByRole('button', { name: 'Top up' })
    await act(async () => fireEvent.click(topupButton))

    expect(await screen.findByText('Confirm Credit Purchase')).toBeInTheDocument()
    expect(screen.getByText('+50')).toBeInTheDocument()
    expect(screen.getByText('Custom Amount')).toBeInTheDocument()

    const proceedButton = screen.getByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceedButton))

    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledWith(0, expect.any(String), 50000, false))
  })

  it('derives custom credit conversion accurately when active package rate is not Rp 1,000', async () => {
    const customRateCatalog = {
      specs: [],
      packages: [
        { id: 10, credits: 50, amount_minor: 100000, currency: 'IDR', sort_order: 1 }, // Rp 2,000 per credit
      ],
    }
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: customRateCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 101, payment_url: 'https://sandbox.duitku.com/pay/test' },
    })

    render(<Billing />)

    const input = await screen.findByLabelText(/Enter amount \(IDR\)/i)
    await act(async () => {
      fireEvent.change(input, { target: { value: '50000' } }) // 50,000 / 2,000 = 25 credits
    })

    const topupButton = screen.getByRole('button', { name: 'Top up' })
    await act(async () => fireEvent.click(topupButton))

    expect(await screen.findByText('Confirm Credit Purchase')).toBeInTheDocument()
    // At Rp 2,000/credit, Rp 50,000 gives 25 credits
    expect(screen.getByText('+25')).toBeInTheDocument()
    expect(screen.getByText('Custom Amount')).toBeInTheDocument()
    // Wallet progression: 500 + 25 = 525
    expect(screen.getByText('525 credits')).toBeInTheDocument()

    const proceedButton = screen.getByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceedButton))

    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledWith(0, expect.any(String), 50000, false))
  })

  it('enables Rp 10,000 and confirms 6 credits with active Rp 1,500 rate, and keeps Rp 10,500 disabled', async () => {
    const rate1500Catalog = {
      specs: [],
      packages: [
        { id: 11, credits: 10, amount_minor: 15000, currency: 'IDR', sort_order: 1 }, // 15,000 / 10 = Rp 1,500 per credit
      ],
    }
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: rate1500Catalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 103, payment_url: 'https://sandbox.duitku.com/pay/test' },
    })

    render(<Billing />)

    const input = await screen.findByLabelText(/Enter amount \(IDR\)/i)
    const topupButton = screen.getByRole('button', { name: 'Top up' })

    // 10,500 is not a multiple of 1,000 -> Top up button must be disabled
    await act(async () => {
      fireEvent.change(input, { target: { value: '10500' } })
    })
    expect(topupButton).toBeDisabled()

    // 10,000 is a multiple of 1,000 -> Top up button must be enabled
    await act(async () => {
      fireEvent.change(input, { target: { value: '10000' } })
    })
    expect(topupButton).not.toBeDisabled()

    await act(async () => fireEvent.click(topupButton))

    expect(await screen.findByText('Confirm Credit Purchase')).toBeInTheDocument()
    // 10,000 / 1,500 = floor(6.666...) = 6 credits
    expect(screen.getByText('+6')).toBeInTheDocument()
    expect(screen.getByText('Custom Amount')).toBeInTheDocument()
    // Wallet balance: 500 + 6 = 506 credits
    expect(screen.getByText('506 credits')).toBeInTheDocument()

    const proceedButton = screen.getByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceedButton))

    await waitFor(() => expect(billingAPI.createTopup).toHaveBeenCalledWith(0, expect.any(String), 10000, false))
  })

  it('confirms top-up without making unsupported zero-fee guarantees before checkout', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        id: 102,
        credits: 100,
        amount_minor: 100000,
        currency: 'IDR',
        payment_token: '00020101021226590014ID.LINKAJA.WWW0118936009180000000000020300051450001083100012345678905204581253033605802ID5911LARAVELPAAS6007JAKARTA61051219062070703A016304ABCD',
        status: 'pending',
      },
    })

    render(<Billing />)

    await waitFor(() => screen.getByText(/^100$/))

    const packageButton = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(packageButton))

    // Ensure pre-checkout confirmation does NOT promise Rp 0 fee or exact total
    expect(screen.queryByText(/Rp 0 \(Free\)/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/Total Payment/i)).not.toBeInTheDocument()
    expect(screen.getByText(/Credit Price/i)).toBeInTheDocument()
    expect(screen.getByText(/Payment method & provider fees/i)).toBeInTheDocument()

    const proceedButton = screen.getByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceedButton))

    // QRIS Payment Modal should open
    expect(await screen.findByText('Top-up Payment')).toBeInTheDocument()
  })

  it('shows oldest_due_at for suspended resource and never shows future next_invoice_at as overdue', async () => {
    // Suspended since Aug 19; next_invoice_at is Sep 19 (future) — must NOT appear as overdue
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        resources: [
          {
            resource_id: 5,
            resource_type: 'project',
            resource_name: 'SuspendedApp',
            spec_name: 'Starter',
            monthly_credits: 75,
            status: 'suspended',
            current_period_start: '2026-08-01T00:00:00Z',
            next_invoice_at: '2026-09-19T00:00:00Z', // future date — must NOT appear as due date
            payment_due_period_start: '2026-08-19T00:00:00Z',
            payment_due_period_end: '2026-09-19T00:00:00Z',
            payment_due_credits: 75,
            payment_due_invoice_id: 41,
            payment_due_item_id: 42,
            auto_renew: true,
          },
        ],
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: [
        {
          resource_id: 5,
          resource_type: 'project',
          status: 'suspended',
          oldest_due_at: '2026-08-19T00:00:00Z', // this is the real overdue date
          payment_due_days: 6,
        },
      ],
    })

    render(<Billing />)

    await screen.findByText('SuspendedApp')
    // oldest_due_at (Aug 19) should appear as the overdue date
    expect(screen.getByText('Unpaid since Aug 19, 2026')).toBeInTheDocument()
    expect(screen.getByText('For service: Aug 19, 2026 – Sep 19, 2026')).toBeInTheDocument()
    expect(screen.getByText('Payment is due at the start of each service period. The period end date is not the payment deadline.')).toBeVisible()
    expect(screen.getByRole('switch')).toHaveAccessibleDescription(translations.en.billing.resourceAutoRenewHint)
    expect(screen.getByRole('switch').closest('td')).not.toBe(screen.getByRole('button', { name: 'Pay now' }).closest('td'))
    expect(screen.queryByText('Current period: Aug 1, 2026 to Sep 19, 2026')).not.toBeInTheDocument()
    // future next_invoice_at (Sep 19) must NOT appear as the overdue/payment-due date label
    // (it can still appear in the currentPeriod row as the period end, which is fine)
    expect(screen.queryByText('Unpaid since Sep 19, 2026')).not.toBeInTheDocument()
    expect(screen.queryByText('Renews on Sep 19, 2026')).not.toBeInTheDocument()

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Pay now' })))
    expect(billingAPI.payDueResource).not.toHaveBeenCalled()
    expect(await screen.findByRole('dialog', { name: 'Confirm payment?' })).toBeInTheDocument()
    expect(screen.getByText('Service period: Aug 19, 2026 – Sep 19, 2026')).toBeInTheDocument()
    expect(screen.getByText('75 credits')).toBeInTheDocument()
    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Cancel' })))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Confirm payment?' })).not.toBeInTheDocument())
    expect(billingAPI.payDueResource).not.toHaveBeenCalled()

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Pay now' })))
    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Pay bill' })))
    await waitFor(() => expect(billingAPI.payDueResource).toHaveBeenCalledWith(5, 'project', {
      invoice_id: 41,
      invoice_item_id: 42,
      period_start: '2026-08-19T00:00:00Z',
      period_end: '2026-09-19T00:00:00Z',
      credits: 75,
    }))
  })

  it('shows a zero-credit reversal amount without disabling confirmation', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        resources: [{
          resource_id: 8,
          resource_type: 'project',
          resource_name: 'ReversalApp',
          spec_name: 'Starter',
          monthly_credits: 75,
          status: 'payment_due',
          current_period_start: '2026-08-01T00:00:00Z',
          next_invoice_at: '2026-09-01T00:00:00Z',
          payment_due_period_start: '2026-08-01T00:00:00Z',
          payment_due_period_end: '2026-09-01T00:00:00Z',
          payment_due_credits: 0,
          payment_due_invoice_id: 51,
          payment_due_item_id: 52,
          auto_renew: true,
        }],
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: [{ resource_id: 8, resource_type: 'project', status: 'payment_due', payment_due_days: 1 }],
    })

    render(<Billing />)

    await screen.findByText('ReversalApp')
    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Pay now' })))
    expect(screen.getByText('0 credits')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Pay bill' })).toBeEnabled()
    expect(billingAPI.payDueResource).not.toHaveBeenCalled()
  })

  it('shows neutral payment required copy when oldest_due_at is absent for suspended resource', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        resources: [
          {
            resource_id: 6,
            resource_type: 'database',
            resource_name: 'MainDB',
            spec_name: 'Starter DB',
            monthly_credits: 50,
            status: 'payment_due',
            current_period_start: '2026-08-01T00:00:00Z',
            next_invoice_at: '2026-09-01T00:00:00Z',
            auto_renew: false,
          },
        ],
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    // Status entry has no oldest_due_at
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: [
        {
          resource_id: 6,
          resource_type: 'database',
          status: 'payment_due',
          payment_due_days: 0,
        },
      ],
    })

    render(<Billing />)

    await screen.findByText('MainDB')
    // Should show neutral copy, not a fabricated date
    const paymentRequiredElements = screen.getAllByText('Payment required')
    expect(paymentRequiredElements.length).toBeGreaterThan(0)
    // Must not show the future next_invoice_at as a due-date label
    expect(screen.queryByText('Renews on Sep 1, 2026')).not.toBeInTheDocument()
    expect(screen.queryByText(/Unpaid since Sep 1, 2026/)).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Pay now' })).toBeInTheDocument()
  })

  it('does not render any credits*1000 IDR equivalent in invoice receipt dialog', async () => {
    const invoiceWithItems = {
      ...mockOverview,
      invoices: [
        {
          id: 1,
          period_start: '2026-07-01T00:00:00Z',
          period_end: '2026-08-01T00:00:00Z',
          total_credits: 250,
          status: 'paid',
          paid_at: '2026-08-01T00:00:00Z',
          created_at: '2026-07-01T00:00:00Z',
          items: [
            {
              id: 1,
              billable_resource_id: 1,
              resource_type: 'project' as const,
              resource_name: 'StorefrontInvoiceItem',
              spec_id: 1,
              spec_name: 'Starter',
              description: 'Monthly billing',
              credits: 250,
            },
          ],
        },
      ],
    }
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: invoiceWithItems })
    ;(billingAPI.invoices as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: invoiceWithItems.invoices, total: invoiceWithItems.invoices.length },
    })
    // Use a non-Rp1000 rate catalog to ensure IDR is not computed from credits
    const nonStandardCatalog = {
      specs: [],
      packages: [{ id: 5, credits: 10, amount_minor: 15000, currency: 'IDR', sort_order: 1 }],
    }
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: nonStandardCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    // Wait for the page to finish loading (balance should show)
    await waitFor(() => screen.getByText(/500/))

    // Navigate to Invoices tab to expose the table
    const invoicesTab = screen.getByRole('tab', { name: /Invoices/i })
    await act(async () => fireEvent.click(invoicesTab))

    // Click View Receipt button for the invoice
    const viewReceiptBtn = await screen.findByRole('button', { name: /View Invoice/i })
    await act(async () => fireEvent.click(viewReceiptBtn))

    // The invoice dialog must not show any Rp IDR value derived from credits
    // 250 * 1000 = 250,000; 250 * 1500 = 375,000 — neither should appear
    expect(screen.queryByText(/Rp 250,000/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/Rp 375,000/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/≈ Rp/)).not.toBeInTheDocument()
  })

  it('polls reconcile every 5 seconds when payment modal is open and cleans up on close', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        id: 55,
        credits: 100,
        amount_minor: 100000,
        currency: 'IDR',
        status: 'pending',
        payment_token: '00020101021226590014ID.LINKAJA.WWW0118936009180000000000020300051450001083100012345678905204581253033605802ID5911LARAVELPAAS6007JAKARTA61051219062070703A016304ABCD',
      },
    })
    // reconcileTopup returns pending each time (modal should stay open)
    ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 55, status: 'pending' },
    })
    // overview called after reconcile still returns pending top-up
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        topups: [{ id: 55, credits: 100, amount_minor: 100000, currency: 'IDR', status: 'pending', created_at: '2026-08-25T00:00:00Z' }],
      },
    })

    render(<Billing />)

    // Open payment modal via QRIS top-up
    await waitFor(() => screen.getByText(/^100$/))
    const packageButton = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(packageButton))
    const proceedButton = await screen.findByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceedButton))

    // Modal should be open
    expect(await screen.findByText('Top-up Payment')).toBeInTheDocument()

    const reconcileCallsBefore = (billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length

    // Advance 5 seconds → first poll tick
    await act(async () => { vi.advanceTimersByTime(5_000) })
    await waitFor(() =>
      expect((billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length).toBeGreaterThan(reconcileCallsBefore),
    )

    // Advance another 5 seconds → second poll tick
    const callsAfterFirst = (billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length
    await act(async () => { vi.advanceTimersByTime(5_000) })
    await waitFor(() =>
      expect((billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length).toBeGreaterThan(callsAfterFirst),
    )

    // Close modal — polling must stop. Dialog close button has aria-label="Close" from Radix.
    const closeBtns = screen.getAllByRole('button')
    const closeBtn = closeBtns.find((b) => /close/i.test(b.getAttribute('aria-label') ?? ''))
    if (closeBtn) {
      await act(async () => fireEvent.click(closeBtn))
      const callsAfterClose = (billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length
      await act(async () => { vi.advanceTimersByTime(10_000) })
      expect((billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length).toBe(callsAfterClose)
    }
  })

  it('retries billing profile load when first attempt fails with 5xx', async () => {
    // First call: network error (5xx simulation)
    ;(billingAPI.getProfile as ReturnType<typeof vi.fn>)
      .mockRejectedValueOnce(new Error('Server error'))
      .mockResolvedValueOnce({ data: mockProfile })

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)
    // First load: getProfile fails — profile should stay empty
    await waitFor(() => expect(billingAPI.getProfile).toHaveBeenCalledTimes(1))
    const refreshButton = screen.getByRole('button', { name: /Refresh/i })
    await waitFor(() => expect(refreshButton).not.toBeDisabled())
    expect(screen.queryByDisplayValue('PT Acme Corp')).not.toBeInTheDocument()

    const pollingCall = vi.mocked(usePolling).mock.calls.find(([, delay]) => delay === 60_000)
    expect(pollingCall).toBeDefined()

    // hasLoadedProfileRef.current stays false after the first error, so the
    // page-owned background poll retries the profile request automatically.
    await act(async () => pollingCall?.[0]())

    await waitFor(() => expect(billingAPI.getProfile).toHaveBeenCalledTimes(2))
    // After successful retry, the profile should populate
    expect(await screen.findByDisplayValue('PT Acme Corp')).toBeInTheDocument()
  })

  it('stops modal polling immediately on terminal failure status like failed or expired', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        id: 88,
        credits: 100,
        amount_minor: 100000,
        currency: 'IDR',
        status: 'pending',
        payment_token: '00020101021226590014ID.LINKAJA.WWW0118936009180000000000020300051450001083100012345678905204581253033605802ID5911LARAVELPAAS6007JAKARTA61051219062070703A016304ABCD',
      },
    })
    // First poll returns failed status (terminal)
    ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 88, status: 'failed' },
    })

    render(<Billing />)
    await waitFor(() => screen.getByText(/^100$/))
    const packageButton = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(packageButton))
    const proceedButton = await screen.findByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceedButton))

    expect(await screen.findByText('Top-up Payment')).toBeInTheDocument()

    // Advance timer 5 seconds to trigger poll tick
    await act(async () => { vi.advanceTimersByTime(5_000) })

    // Modal should close upon terminal failure
    await waitFor(() => expect(screen.queryByText('Top-up Payment')).not.toBeInTheDocument())

    const callsAfterTerminal = (billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length

    // Further timer advancement must NOT trigger any more reconcile requests
    await act(async () => { vi.advanceTimersByTime(15_000) })
    expect((billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length).toBe(callsAfterTerminal)
  })

  it('stops modal polling immediately on terminal status refunded or chargeback', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        id: 89,
        credits: 100,
        amount_minor: 100000,
        currency: 'IDR',
        status: 'pending',
        payment_token: '00020101021226590014ID.LINKAJA.WWW0118936009180000000000020300051450001083100012345678905204581253033605802ID5911LARAVELPAAS6007JAKARTA61051219062070703A016304ABCD',
      },
    })
    ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { id: 89, status: 'refunded' },
    })

    render(<Billing />)
    await waitFor(() => screen.getByText(/^100$/))
    const packageButton = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(packageButton))
    const proceedButton = await screen.findByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceedButton))

    expect(await screen.findByText('Top-up Payment')).toBeInTheDocument()

    await act(async () => { vi.advanceTimersByTime(5_000) })
    await waitFor(() => expect(screen.queryByText('Top-up Payment')).not.toBeInTheDocument())

    const callsAfterTerminal = (billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length
    await act(async () => { vi.advanceTimersByTime(15_000) })
    expect((billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mock.calls.length).toBe(callsAfterTerminal)
  })

  it('isolates stale async response so an earlier top-up response does not close a newer modal', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    // Top-up A (id=101) deferred promise
    let resolveReconcileA: ((value: any) => void) | null = null
    const reconcileAPromise = new Promise((resolve) => {
      resolveReconcileA = resolve
    })

    ;(billingAPI.createTopup as ReturnType<typeof vi.fn>)
      .mockResolvedValueOnce({
        data: {
          id: 101,
          credits: 100,
          amount_minor: 100000,
          currency: 'IDR',
          status: 'pending',
          payment_token: '00020101021226590014ID.LINKAJA.WWW0118936009180000000000020300051450001083100012345678905204581253033605802ID5911LARAVELPAAS6007JAKARTA61051219062070703A016304ABCD',
        },
      })
      .mockResolvedValueOnce({
        data: {
          id: 102,
          credits: 250,
          amount_minor: 225000,
          currency: 'IDR',
          status: 'pending',
          payment_token: '00020101021226590014ID.LINKAJA.WWW0118936009180000000000020300051450001083100012345678905204581253033605802ID5911LARAVELPAAS6007JAKARTA61051219062070703A016304ABCD',
        },
      })

    ;(billingAPI.reconcileTopup as ReturnType<typeof vi.fn>).mockImplementation((id: number) => {
      if (id === 101) return reconcileAPromise
      return Promise.resolve({ data: { id: 102, status: 'pending' } })
    })

    render(<Billing />)

    // Open Top-up A
    await waitFor(() => screen.getByText(/^100$/))
    const package100 = screen.getByText(/^100$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(package100))
    const proceed1 = await screen.findByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceed1))

    expect(await screen.findByText('Top-up Payment')).toBeInTheDocument()

    // Trigger poll for A (reconcile for 101 is now in-flight)
    await act(async () => { vi.advanceTimersByTime(5_000) })
    expect(billingAPI.reconcileTopup).toHaveBeenCalledWith(101)

    // Close modal A by clicking close button (which has text 'Close')
    const closeBtn = screen.getByRole('button', { name: /close/i })
    await act(async () => fireEvent.click(closeBtn))
    await waitFor(() => expect(screen.queryByText('Top-up Payment')).not.toBeInTheDocument())

    // Now open Top-up B (id=102)
    const package250 = screen.getByText(/^250$/).closest('button') as HTMLButtonElement
    await act(async () => fireEvent.click(package250))
    const proceed2 = await screen.findByRole('button', { name: /Proceed to Payment/i })
    await act(async () => fireEvent.click(proceed2))

    expect(await screen.findByText('Top-up Payment')).toBeInTheDocument()

    // Now resolve Top-up A's deferred promise with 'paid'
    await act(async () => {
      resolveReconcileA!({ data: { id: 101, status: 'paid' } })
    })

    // Modal B (id=102) must still remain open! It should NOT be closed by stale response A
    expect(screen.getByText('Top-up Payment')).toBeInTheDocument()
  })

  it('preserves user dirty profile form inputs across background retries when initial fetch fails', async () => {
    // Initial fetch fails with 5xx
    ;(billingAPI.getProfile as ReturnType<typeof vi.fn>)
      .mockRejectedValueOnce(new Error('500 Internal Server Error'))
      .mockResolvedValue({
        data: {
          company_name: 'Server Side Corp',
          tax_id: '99.999.999.9-999.000',
          email: 'server@corp.com',
          phone: '+628999999999',
          address_line1: 'Server Address 123',
          city: 'Bandung',
          postal_code: '40111',
          country: 'ID',
        },
      })

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockOverview })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    await waitFor(() => expect(billingAPI.getProfile).toHaveBeenCalledTimes(1))
    const refreshBtn = screen.getByRole('button', { name: /Refresh/i })
    await waitFor(() => expect(refreshBtn).not.toBeDisabled())

    // User types into the company name field (marking form dirty)
    const nameInput = screen.getByLabelText(/Full Name \/ Company Name/i)
    await act(async () => {
      fireEvent.change(nameInput, { target: { value: 'My In-Progress Edit' } })
    })
    expect(nameInput).toHaveValue('My In-Progress Edit')

    // Simulate background retry via Refresh button
    await act(async () => fireEvent.click(refreshBtn))
    await waitFor(() => expect(billingAPI.getProfile).toHaveBeenCalledTimes(2))

    // Form input MUST NOT be overwritten by the server's 'Server Side Corp' response
    expect(nameInput).toHaveValue('My In-Progress Edit')
    expect(screen.queryByDisplayValue('Server Side Corp')).not.toBeInTheDocument()
  })

  it('displays authoritative suspended status from billing status even when overview status is stale active', async () => {
    // Overview has stale status 'active'
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        resources: [
          {
            resource_id: 10,
            resource_type: 'project',
            resource_name: 'StaleActiveApp',
            spec_name: 'Starter',
            monthly_credits: 75,
            status: 'active', // stale overview snapshot
            current_period_start: '2026-08-01T00:00:00Z',
            next_invoice_at: '2026-09-19T00:00:00Z',
            auto_renew: true,
          },
        ],
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    // Status endpoint has fresh authoritative status 'suspended'
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: [
        {
          resource_id: 10,
          resource_type: 'project',
          status: 'suspended',
          oldest_due_at: '2026-08-19T00:00:00Z',
          payment_due_days: 6,
        },
      ],
    })

    render(<Billing />)

    await screen.findByText('StaleActiveApp')

    // The card must show effective suspended status and overdue date from /billing/status
    expect(screen.getByText('Unpaid since Aug 19, 2026')).toBeInTheDocument()
    expect(screen.queryByText('Renews on Sep 19, 2026')).not.toBeInTheDocument()
  })

  it('allows user to resume and pay for a pending top-up directly from top-up history table', async () => {
    const overviewWithPendingTopup = {
      ...mockOverview,
      topups: [
        {
          id: 52,
          credits: 10,
          amount_minor: 10000,
          currency: 'IDR',
          status: 'pending',
          payment_token: '00020101021226590014ID.LINKAJA.WWW0118936009180000000000020300051450001083100012345678905204581253033605802ID5911LARAVELPAAS6007JAKARTA61051219062070703A016304ABCD',
          payment_url: 'https://sandbox.duitku.com/pay/52',
          created_at: '2026-08-25T00:00:00Z',
        },
      ],
    }

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: overviewWithPendingTopup })
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: overviewWithPendingTopup.topups, total: overviewWithPendingTopup.topups.length },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })

    render(<Billing />)

    // Switch to Top-ups tab
    const topupsTab = await screen.findByRole('tab', { name: /Top-ups/i })
    await act(async () => fireEvent.click(topupsTab))

    // #topup-52 should be listed
    expect(await screen.findByText('#topup-52')).toBeInTheDocument()

    // Pay button should be visible for pending topup with payment token/URL
    const payButton = screen.getByRole('button', { name: /^Pay$/i })
    expect(payButton).toBeInTheDocument()

    // Clicking Pay should open the PaymentDialog modal
    await act(async () => fireEvent.click(payButton))

    expect(await screen.findByText('Top-up Payment')).toBeInTheDocument()
  })

  it('renders snapshot billing profile when present and explicit unavailable message when empty or malformed', async () => {
    const overviewWithSnapshotInvoices = {
      ...mockOverview,
      invoices: [
        {
          id: 10,
          period_start: '2026-07-01T00:00:00Z',
          period_end: '2026-08-01T00:00:00Z',
          total_credits: 100,
          status: 'paid',
          paid_at: '2026-08-01T00:00:00Z',
          created_at: '2026-07-01T00:00:00Z',
          billing_profile_snapshot: JSON.stringify({
            company_name: 'Historical PT Example',
            tax_id: '01.234.567.8-999.000',
            email: 'historical@example.com',
            address_line1: 'Jl. Sejarah No. 1',
            city: 'Jakarta',
            postal_code: '10110',
            country: 'ID',
          }),
          items: [],
        },
        {
          id: 11,
          period_start: '2026-06-01T00:00:00Z',
          period_end: '2026-07-01T00:00:00Z',
          total_credits: 100,
          status: 'paid',
          paid_at: '2026-07-01T00:00:00Z',
          created_at: '2026-06-01T00:00:00Z',
          billing_profile_snapshot: '',
          items: [],
        },
      ],
    }

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({ data: overviewWithSnapshotInvoices })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.invoices as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: overviewWithSnapshotInvoices.invoices, total: 2 },
    })

    render(<Billing />)

    // Switch to Invoices tab
    const invoicesTab = await screen.findByRole('tab', { name: /Invoices/i })
    await act(async () => fireEvent.click(invoicesTab))

    // Open first invoice dialog (with snapshot)
    const viewButtons = await screen.findAllByRole('button', { name: /View Invoice/i })
    await act(async () => fireEvent.click(viewButtons[0]))

    // Historical profile should be rendered
    expect(await screen.findByText('Historical PT Example')).toBeInTheDocument()
    expect(screen.getByText('01.234.567.8-999.000')).toBeInTheDocument()

    // Close modal
    const closeBtn = screen.getByRole('button', { name: 'Close' })
    await act(async () => fireEvent.click(closeBtn))

    // Open second invoice dialog (empty snapshot)
    const viewButtonsSecond = await screen.findAllByRole('button', { name: /View Invoice/i })
    await act(async () => fireEvent.click(viewButtonsSecond[1]))

    // Empty snapshot should render explicit unavailable copy, not current live profile
    expect(await screen.findByText('Profile not recorded at issuance')).toBeInTheDocument()
    expect(screen.queryByText('Historical PT Example')).not.toBeInTheDocument()
  }, 10_000)

  it('renders Pay button when server topups endpoint resolves with pending payment evidence', async () => {
    const paginatedTopups = [
      {
        id: 77,
        credits: 25,
        amount_minor: 25000,
        currency: 'IDR',
        status: 'pending',
        payment_token: '00020101021226590014ID.LINKAJA.WWW0118936009180000000000020300051450001083100012345678905204581253033605802ID5911LARAVELPAAS6007JAKARTA61051219062070703A016304ABCD',
        payment_url: 'https://sandbox.duitku.com/pay/77',
        created_at: '2026-08-28T00:00:00Z',
      },
      {
        id: 76,
        credits: 50,
        amount_minor: 50000,
        currency: 'IDR',
        status: 'paid',
        paid_at: '2026-08-27T00:00:00Z',
        created_at: '2026-08-27T00:00:00Z',
      },
    ]

    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, topups: [] },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: paginatedTopups, total: 2 },
    })

    render(<Billing />)

    // Switch to Top-ups tab
    const topupsTab = await screen.findByRole('tab', { name: /Top-ups/i })
    await act(async () => fireEvent.click(topupsTab))

    // #topup-77 should be displayed
    expect(await screen.findByText('#topup-77')).toBeInTheDocument()

    // Pay button must be visible for #topup-77 (pending with payment_url)
    const payBtn = screen.getByRole('button', { name: /^Pay$/i })
    expect(payBtn).toBeInTheDocument()

    // Clicking Pay opens the payment dialog
    await act(async () => fireEvent.click(payBtn))
    expect(await screen.findByText('Top-up Payment')).toBeInTheDocument()
  })

  it('renders error alert and retry button on invoice pagination failure, then recovers upon retry', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, invoices: [] },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.invoices as ReturnType<typeof vi.fn>).mockRejectedValueOnce(new Error('Network error'))

    render(<Billing />)

    // Switch to Invoices tab
    const invoicesTab = await screen.findByRole('tab', { name: /Invoices/i })
    await act(async () => fireEvent.click(invoicesTab))

    // Error banner must be visible
    expect(await screen.findByText('Failed to load invoices')).toBeInTheDocument()
    const retryBtn = screen.getByRole('button', { name: /Retry/i })
    expect(retryBtn).toBeInTheDocument()

    // Mock successful recovery on retry
    ;(billingAPI.invoices as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
      data: {
        data: [
          {
            id: 99,
            invoice_number: 'INV-202608-0099',
            period_start: '2026-08-01T00:00:00Z',
            period_end: '2026-09-01T00:00:00Z',
            total_credits: 50,
            status: 'paid',
            created_at: '2026-08-01T00:00:00Z',
          },
        ],
        total: 1,
      },
    })

    // Click Retry
    await act(async () => fireEvent.click(retryBtn))

    // Error banner should disappear and invoice should appear
    expect(screen.queryByText('Failed to load invoices')).not.toBeInTheDocument()
    expect(await screen.findByText('INV-202608-0099')).toBeInTheDocument()
  })

  it('debounces rapid typing and passes search/status filters to invoices endpoint with AbortSignal', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { ...mockOverview, invoices: [] },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.invoices as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: [], total: 0 },
    })

    render(<Billing />)

    // Switch to Invoices tab
    const invoicesTab = await screen.findByRole('tab', { name: /Invoices/i })
    await act(async () => fireEvent.click(invoicesTab))

    // Initial load call
    const searchInput = await screen.findByPlaceholderText('Search invoices...')
    expect(billingAPI.invoices).toHaveBeenCalledTimes(1)

    // Enable fake timers specifically for the typing debounce assertion
    vi.useFakeTimers()

    // Rapid typing in search input
    await act(async () => {
      fireEvent.change(searchInput, { target: { value: 'INV' } })
    })
    await act(async () => {
      fireEvent.change(searchInput, { target: { value: 'INV-202609' } })
    })
    await act(async () => {
      fireEvent.change(searchInput, { target: { value: 'INV-202609-8888' } })
    })

    // Before timer advances: no new API call
    expect(billingAPI.invoices).toHaveBeenCalledTimes(1)

    // Advance timer past debounce threshold
    await act(async () => {
      vi.advanceTimersByTime(350)
    })

    // Now exactly 1 additional call was made with full search term and an AbortSignal
    expect(billingAPI.invoices).toHaveBeenCalledTimes(2)
    expect(billingAPI.invoices).toHaveBeenLastCalledWith(
      expect.objectContaining({
        page: 1,
        search: 'INV-202609-8888',
      }),
      expect.objectContaining({
        signal: expect.any(AbortSignal),
      }),
    )

    // Filter by Paid status (immediate, no debounce delay)
    const paidFilterBtn = screen.getByRole('button', { name: /^Paid$/i })
    await act(async () => fireEvent.click(paidFilterBtn))

    expect(billingAPI.invoices).toHaveBeenLastCalledWith(
      expect.objectContaining({
        page: 1,
        search: 'INV-202609-8888',
        status: 'paid',
      }),
      expect.objectContaining({
        signal: expect.any(AbortSignal),
      }),
    )

    vi.useRealTimers()
  })

  it('handles topups and ledger pagination error and retry parity', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: mockOverview,
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.ledger as ReturnType<typeof vi.fn>).mockRejectedValueOnce(new Error('Network error'))

    render(<Billing />)

    // 1. Wallet Activity tab is active on mount, ledger error banner should appear
    expect(await screen.findByText('Failed to load wallet activity')).toBeInTheDocument()
    const retryLedgerBtn = screen.getByRole('button', { name: /Retry/i })

    // Mock successful ledger retry
    ;(billingAPI.ledger as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
      data: {
        data: [
          {
            id: 99,
            wallet_id: 1,
            type: 'topup',
            amount_credits: 50,
            balance_after: 50,
            created_at: '2026-08-01T00:00:00Z',
          },
        ],
        total: 1,
      },
    })
    await act(async () => fireEvent.click(retryLedgerBtn))
    expect(screen.queryByText('Failed to load wallet activity')).not.toBeInTheDocument()

    // 2. Switch to Top-ups tab and mock failure
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockRejectedValueOnce(new Error('Network error'))
    const topupsTab = await screen.findByRole('tab', { name: /Top-ups/i })
    await act(async () => fireEvent.click(topupsTab))

    // Topup error banner should appear
    expect(await screen.findByText('Failed to load top-ups')).toBeInTheDocument()
    const retryTopupBtn = screen.getByRole('button', { name: /Retry/i })

    // Mock successful topup retry
    ;(billingAPI.topups as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
      data: {
        data: [
          {
            id: 99,
            user_id: 1,
            amount: 50000,
            amount_minor: 50000,
            currency: 'IDR',
            credits: 50,
            status: 'paid',
            provider: 'duitku_sandbox',
            provider_order_id: 'topup-99',
            created_at: '2026-08-01T00:00:00Z',
          },
        ],
        total: 1,
      },
    })
    await act(async () => fireEvent.click(retryTopupBtn))
    expect(screen.queryByText('Failed to load top-ups')).not.toBeInTheDocument()
  })

  it('renders backend lifetime total_invoiced_credits aggregate rather than truncated array sum', async () => {
    ;(billingAPI.overview as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: {
        ...mockOverview,
        total_invoiced_credits: 4500,
        invoices: [
          {
            id: 1,
            period_start: '2026-08-01T00:00:00Z',
            period_end: '2026-09-01T00:00:00Z',
            total_credits: 50,
            status: 'paid',
            created_at: '2026-08-01T00:00:00Z',
          },
        ],
      },
    })
    ;(billingAPI.catalog as ReturnType<typeof vi.fn>).mockResolvedValue({ data: mockCatalog })
    ;(billingAPI.status as ReturnType<typeof vi.fn>).mockResolvedValue({ data: [] })
    ;(billingAPI.invoices as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: { data: [], total: 0 },
    })

    render(<Billing />)

    // Switch to Invoices tab
    const invoicesTab = await screen.findByRole('tab', { name: /Invoices/i })
    await act(async () => fireEvent.click(invoicesTab))

    // Quick metric for Total Invoiced should show 4,500, not 50
    expect(await screen.findByText('4,500')).toBeInTheDocument()
  })
})
