import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, fireEvent } from '@testing-library/react'
import { act } from 'react'
import AdminSettings from './Settings'
import { settingsAPI, billingAPI } from '@/services/api'
import useAuthStore from '@/stores/authStore'

vi.mock('@/services/api', () => ({
  settingsAPI: {
    list: vi.fn(),
    update: vi.fn(),
  },
  billingAPI: {
    updatePaymentProvider: vi.fn(),
  },
}))

const mockT = (key: string) => key

vi.mock('@/lib/useTranslation', () => ({
  default: () => ({
    t: mockT,
  }),
}))

describe('AdminSettings Payment Provider and Generic Save', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useAuthStore.setState({
      user: {
        id: 1,
        name: 'superadmin',
        email: 'superadmin@example.com',
        role: 'superadmin',
      },
    })
    vi.mocked(settingsAPI.list).mockResolvedValue({
      data: {
        map: {
          base_domain: 'example.com',
          project_domain: 'apps.example.com',
          admin_idle_timeout: 15,
          max_concurrent_builds: 3,
          default_payment_provider: 'duitku_sandbox',
        },
        payment: {
          provider: 'duitku_sandbox',
          environment: 'development',
          available: {
            duitku_sandbox: true,
            midtrans_sandbox: true,
            midtrans: false,
          },
        },
      },
    } as any)
    vi.mocked(settingsAPI.update).mockResolvedValue({ data: { message: 'success' } } as any)
    vi.mocked(billingAPI.updatePaymentProvider).mockResolvedValue({ data: { success: true } } as any)
  })

  afterEach(() => {
    vi.clearAllMocks()
  })

  it('excludes default_payment_provider, base_domain, and project_domain from generic settings save', async () => {
    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    const saveButton = await screen.findByRole('button', { name: /admin.settings.deployChanges/i })
    await act(async () => {
      fireEvent.click(saveButton)
    })

    await waitFor(() => {
      expect(settingsAPI.update).toHaveBeenCalledTimes(1)
    })

    const payload = vi.mocked(settingsAPI.update).mock.calls[0][0] as Record<string, string>
    expect(payload).not.toHaveProperty('default_payment_provider')
    expect(payload).not.toHaveProperty('base_domain')
    expect(payload).not.toHaveProperty('project_domain')
    expect(payload).toHaveProperty('admin_idle_timeout', '15')
    expect(payload).toHaveProperty('max_concurrent_builds', '3')
  })

  it('switches payment gateway and mode atomically via dedicated finance endpoint with audit reason', async () => {
    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    const gatewaySelect = screen.getByLabelText('admin.settings.payment.gatewayLabel') as HTMLSelectElement
    const modeSelect = screen.getByLabelText('admin.settings.payment.modeLabel') as HTMLSelectElement
    const applyButton = screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' })

    expect(gatewaySelect.value).toBe('duitku')
    expect(modeSelect.value).toBe('sandbox')
    expect(applyButton).toBeDisabled()

    // Select Midtrans + Sandbox (maps to midtrans_sandbox)
    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'midtrans' } })
    })
    expect(applyButton).not.toBeDisabled()

    await act(async () => {
      fireEvent.click(applyButton)
    })

    await waitFor(() => {
      expect(screen.getByText('admin.settings.payment.confirmTitle')).toBeInTheDocument()
    })

    const reasonInput = screen.getByPlaceholderText('admin.settings.payment.reasonPlaceholder')
    const confirmButton = screen.getByRole('button', { name: 'admin.settings.payment.confirmSwitch' })
    expect(confirmButton).toBeDisabled()

    await act(async () => {
      fireEvent.change(reasonInput, { target: { value: 'Testing Midtrans sandbox flow' } })
    })
    expect(confirmButton).not.toBeDisabled()

    await act(async () => {
      fireEvent.click(confirmButton)
    })

    await waitFor(() => {
      expect(billingAPI.updatePaymentProvider).toHaveBeenCalledWith({
        provider: 'midtrans_sandbox',
        reason: 'Testing Midtrans sandbox flow',
      })
    })

    // Switch to Midtrans Production (maps to midtrans) when available in production environment
    vi.mocked(settingsAPI.list).mockResolvedValueOnce({
      data: {
        map: {
          base_domain: 'example.com',
          project_domain: 'apps.example.com',
          admin_idle_timeout: 15,
          max_concurrent_builds: 3,
          default_payment_provider: 'midtrans_sandbox',
        },
        payment: {
          provider: 'midtrans_sandbox',
          environment: 'production',
          available: {
            duitku_sandbox: false,
            midtrans_sandbox: false,
            midtrans: true,
          },
        },
      },
    } as any)

    render(<AdminSettings />)
    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    const modeSelects = screen.getAllByLabelText('admin.settings.payment.modeLabel') as HTMLSelectElement
    const applyButtons = screen.getAllByRole('button', { name: 'admin.settings.payment.applyChanges' })
    await act(async () => {
      fireEvent.change(modeSelects[modeSelects.length - 1], { target: { value: 'production' } })
    })
    await act(async () => {
      fireEvent.click(applyButtons[applyButtons.length - 1])
    })
    await act(async () => {
      fireEvent.change(await screen.findByPlaceholderText('admin.settings.payment.reasonPlaceholder'), {
        target: { value: 'Go live on Midtrans' },
      })
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'admin.settings.payment.confirmSwitch' }))
    })

    await waitFor(() => {
      expect(billingAPI.updatePaymentProvider).toHaveBeenLastCalledWith({
        provider: 'midtrans',
        reason: 'Go live on Midtrans',
      })
    })
  })

  it('disables payment gateway controls for non-superadmin users', async () => {
    useAuthStore.setState({
      user: {
        id: 2,
        name: 'regularadmin',
        email: 'admin@example.com',
        role: 'admin',
      },
    })

    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    expect(screen.getByLabelText('admin.settings.payment.gatewayLabel')).toBeDisabled()
    expect(screen.getByLabelText('admin.settings.payment.modeLabel')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' })).toBeDisabled()
    expect(screen.getByText('admin.settings.payment.superadminRequired')).toBeInTheDocument()
  })

  it('explains disabled options by development and production environment with authoritative available flags', async () => {
    vi.mocked(settingsAPI.list).mockResolvedValueOnce({
      data: {
        map: {
          admin_idle_timeout: 15,
          default_payment_provider: 'duitku_sandbox',
        },
        payment: {
          provider: 'duitku_sandbox',
          environment: 'development',
          available: {
            duitku_sandbox: true,
            midtrans_sandbox: false,
            midtrans: false,
          },
        },
      },
    } as any)

    const { unmount } = render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    let gatewaySelect = screen.getByLabelText('admin.settings.payment.gatewayLabel') as HTMLSelectElement
    let modeSelect = screen.getByLabelText('admin.settings.payment.modeLabel') as HTMLSelectElement
    let applyButton = screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' })

    // Development: active sandbox gateway shows dev-only explanation
    expect(screen.getByText('admin.settings.payment.sandboxNoteAvailable')).toBeInTheDocument()

    // Development: Duitku Production explains production is disabled in development
    await act(async () => {
      fireEvent.change(modeSelect, { target: { value: 'production' } })
    })
    expect(screen.getByText('admin.settings.payment.productionDisabledInDevelopment')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()

    // Development: Midtrans Production also explains production is disabled in development
    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'midtrans' } })
    })
    expect(screen.getByText('admin.settings.payment.productionDisabledInDevelopment')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()

    // Development: unconfigured Midtrans Sandbox shows server-unavailable note
    await act(async () => {
      fireEvent.change(modeSelect, { target: { value: 'sandbox' } })
    })
    expect(screen.getByText('admin.settings.payment.sandboxNoteUnavailable')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()

    unmount()

    // Production environment: only live production allowed
    vi.mocked(settingsAPI.list).mockResolvedValueOnce({
      data: {
        map: {
          admin_idle_timeout: 15,
          default_payment_provider: 'midtrans',
        },
        payment: {
          provider: 'midtrans',
          environment: 'production',
          available: {
            duitku_sandbox: false,
            midtrans_sandbox: false,
            midtrans: false,
          },
        },
      },
    } as any)

    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    gatewaySelect = screen.getByLabelText('admin.settings.payment.gatewayLabel') as HTMLSelectElement
    modeSelect = screen.getByLabelText('admin.settings.payment.modeLabel') as HTMLSelectElement
    applyButton = screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' })

    expect(screen.getByText('admin.settings.payment.midtransProductionUnavailable')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()

    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'duitku' } })
    })
    expect(screen.getByText('admin.settings.payment.duitkuProductionUnavailable')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()

    await act(async () => {
      fireEvent.change(modeSelect, { target: { value: 'sandbox' } })
    })
    expect(screen.getByText('admin.settings.payment.sandboxDisabledInProduction')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()
  })

  it('fails closed as disabled when response.data.payment metadata is missing without falling back to map.default_payment_provider', async () => {
    vi.mocked(settingsAPI.list).mockResolvedValue({
      data: {
        map: {
          admin_idle_timeout: 15,
          default_payment_provider: 'duitku_sandbox',
        },
      },
    } as any)

    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    const gatewaySelect = screen.getByLabelText('admin.settings.payment.gatewayLabel') as HTMLSelectElement
    const modeSelect = screen.getByLabelText('admin.settings.payment.modeLabel') as HTMLSelectElement
    const applyButton = screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' })

    expect(gatewaySelect.value).toBe('disabled')
    expect(modeSelect.value).toBe('')
    expect(modeSelect).toBeDisabled()
    expect(screen.getByText('admin.settings.payment.disabledNote')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()

    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'duitku' } })
    })
    expect(modeSelect).not.toBeDisabled()
    await act(async () => {
      fireEvent.change(modeSelect, { target: { value: 'sandbox' } })
    })
    expect(screen.getByText('admin.settings.payment.sandboxNoteUnavailable')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()

    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'midtrans' } })
      fireEvent.change(modeSelect, { target: { value: 'production' } })
    })
    expect(screen.getByText('admin.settings.payment.midtransProductionUnavailable')).toBeInTheDocument()
    expect(applyButton).toBeDisabled()
  })

  it('treats empty or unrecognized payment.provider as disabled and allows enabling Duitku Sandbox', async () => {
    vi.mocked(settingsAPI.list).mockResolvedValue({
      data: {
        map: {
          admin_idle_timeout: 15,
          default_payment_provider: 'midtrans',
        },
        payment: {
          provider: 'unrecognized_provider',
          environment: 'development',
          billing_enabled: true,
          available: {
            duitku_sandbox: true,
            midtrans_sandbox: false,
            midtrans: false,
          },
        },
      },
    } as any)

    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    const gatewaySelect = screen.getByLabelText('admin.settings.payment.gatewayLabel') as HTMLSelectElement
    const modeSelect = screen.getByLabelText('admin.settings.payment.modeLabel') as HTMLSelectElement
    const applyButton = screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' })

    expect(gatewaySelect.value).toBe('disabled')
    expect(modeSelect.value).toBe('')
    expect(modeSelect).toBeDisabled()
    expect(applyButton).toBeDisabled()

    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'duitku' } })
    })
    expect(applyButton).toBeDisabled()
    await act(async () => {
      fireEvent.change(modeSelect, { target: { value: 'sandbox' } })
    })
    expect(applyButton).not.toBeDisabled()

    await act(async () => {
      fireEvent.click(applyButton)
    })
    await act(async () => {
      fireEvent.change(await screen.findByPlaceholderText('admin.settings.payment.reasonPlaceholder'), {
        target: { value: 'Initial Duitku Sandbox configuration' },
      })
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'admin.settings.payment.confirmSwitch' }))
    })

    await waitFor(() => {
      expect(billingAPI.updatePaymentProvider).toHaveBeenCalledWith({
        provider: 'duitku_sandbox',
        reason: 'Initial Duitku Sandbox configuration',
      })
    })
  })

  it('allows explicitly disabling an active gateway with audit reason and no mode required', async () => {
    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    const gatewaySelect = screen.getByLabelText('admin.settings.payment.gatewayLabel') as HTMLSelectElement
    const modeSelect = screen.getByLabelText('admin.settings.payment.modeLabel') as HTMLSelectElement
    const applyButton = screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' })

    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'disabled' } })
    })

    expect(modeSelect.value).toBe('')
    expect(modeSelect).toBeDisabled()
    expect(screen.getByText('admin.settings.payment.disabledNote')).toBeInTheDocument()
    expect(applyButton).not.toBeDisabled()

    await act(async () => {
      fireEvent.click(applyButton)
    })
    expect(await screen.findByText('admin.settings.payment.confirmDescDisabled')).toBeInTheDocument()

    await act(async () => {
      fireEvent.change(screen.getByPlaceholderText('admin.settings.payment.reasonPlaceholder'), {
        target: { value: 'Maintenance pause' },
      })
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'admin.settings.payment.confirmSwitch' }))
    })

    await waitFor(() => {
      expect(billingAPI.updatePaymentProvider).toHaveBeenCalledWith({
        provider: 'disabled',
        reason: 'Maintenance pause',
      })
    })
  })

  it('blocks activating gateways when payment.billing_enabled is false while still allowing disabling', async () => {
    vi.mocked(settingsAPI.list).mockResolvedValueOnce({
      data: {
        map: {
          admin_idle_timeout: 15,
        },
        payment: {
          provider: 'duitku_sandbox',
          environment: 'development',
          billing_enabled: false,
          available: {
            duitku_sandbox: true,
            midtrans_sandbox: true,
            midtrans: false,
          },
        },
      },
    } as any)

    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    const gatewaySelect = screen.getByLabelText('admin.settings.payment.gatewayLabel') as HTMLSelectElement
    const applyButton = screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' })

    expect(screen.getByText('admin.settings.payment.billingDisabledNote')).toBeInTheDocument()

    // Cannot switch to Midtrans Sandbox even though available
    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'midtrans' } })
    })
    expect(applyButton).toBeDisabled()

    // Still allowed to disable active gateway
    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'disabled' } })
    })
    expect(applyButton).not.toBeDisabled()

    await act(async () => {
      fireEvent.click(applyButton)
    })
    await act(async () => {
      fireEvent.change(await screen.findByPlaceholderText('admin.settings.payment.reasonPlaceholder'), {
        target: { value: 'Billing disabled' },
      })
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'admin.settings.payment.confirmSwitch' }))
    })

    await waitFor(() => {
      expect(billingAPI.updatePaymentProvider).toHaveBeenCalledWith({
        provider: 'disabled',
        reason: 'Billing disabled',
      })
    })
  })

  it('completes provider switch flow when API request resolves after re-auth challenge', async () => {
    vi.mocked(settingsAPI.list).mockResolvedValueOnce({
      data: {
        map: {
          base_domain: 'example.com',
          project_domain: 'apps.example.com',
          admin_idle_timeout: 15,
          max_concurrent_builds: 3,
          default_payment_provider: 'duitku_sandbox',
        },
        payment: {
          provider: 'duitku_sandbox',
          environment: 'development',
          available: {
            duitku_sandbox: true,
            midtrans_sandbox: true,
            midtrans: false,
          },
        },
      },
    } as any)

    let callCount = 0
    vi.mocked(billingAPI.updatePaymentProvider).mockImplementation(async () => {
      callCount++
      if (callCount === 1) {
        return new Promise((resolve) => {
          const handleReauth = () => {
            window.removeEventListener('auth:reauthenticated', handleReauth)
            resolve({ data: { success: true } } as any)
          }
          window.addEventListener('auth:reauthenticated', handleReauth)
          window.dispatchEvent(new Event('auth:recent_auth_required'))
        })
      }
      return { data: { success: true } } as any
    })

    render(<AdminSettings />)

    await waitFor(() => {
      expect(screen.queryByText('common.loading')).not.toBeInTheDocument()
    })

    const gatewaySelect = screen.getByLabelText('admin.settings.payment.gatewayLabel') as HTMLSelectElement
    const modeSelect = screen.getByLabelText('admin.settings.payment.modeLabel') as HTMLSelectElement
    await act(async () => {
      fireEvent.change(gatewaySelect, { target: { value: 'midtrans' } })
      fireEvent.change(modeSelect, { target: { value: 'sandbox' } })
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'admin.settings.payment.applyChanges' }))
    })

    const reasonInput = await screen.findByPlaceholderText('admin.settings.payment.reasonPlaceholder')
    const confirmButton = screen.getByRole('button', { name: 'admin.settings.payment.confirmSwitch' })

    await act(async () => {
      fireEvent.change(reasonInput, { target: { value: 'Failover' } })
    })
    await act(async () => {
      fireEvent.click(confirmButton)
    })

    act(() => {
      window.dispatchEvent(new Event('auth:reauthenticated'))
    })

    await waitFor(() => {
      expect(screen.queryByText('admin.settings.payment.confirmTitle')).not.toBeInTheDocument()
      expect(gatewaySelect.value).toBe('midtrans')
      expect(modeSelect.value).toBe('sandbox')
    })
  })
})
