export type BillingRequestState<T> =
  | { status: 'idle' }
  | { status: 'loading' }
  | { status: 'success'; data: T }
  | { status: 'error'; error: string }

export function nextBillingRequestState<TResponse, T>(
  result: PromiseSettledResult<TResponse>,
  current: BillingRequestState<T>,
  select: (value: TResponse) => T,
): BillingRequestState<T> {
  if (result.status === 'fulfilled') {
    const data = select(result.value)
    // Keep the previous object identity when a refresh returns unchanged data —
    // stops overview/packages/statuses from re-rendering their whole subtree
    // (list remounts, memo recalcs) when nothing changed.
    // ponytail: JSON.stringify equality, fine at this payload size; swap for a
    // real deep-equal if a field ever needs key-order-independent comparison.
    if (current.status === 'success' && JSON.stringify(current.data) === JSON.stringify(data)) {
      return current
    }
    return { status: 'success', data }
  }
  if (current.status === 'success') return current
  if (current.status === 'loading' || current.status === 'idle') {
    return { status: 'error', error: 'request_failed' }
  }
  return current
}

export function createAdjustmentIdempotencyKey(): string {
  return `adj-${createTopupIdempotencyKey()}`
}

export function createTopupIdempotencyKey(): string {
  const random = new Uint8Array(16)
  if (typeof crypto !== 'undefined' && crypto.getRandomValues) {
    crypto.getRandomValues(random)
  } else {
    for (let i = 0; i < random.length; i++) {
      random[i] = Math.floor(Math.random() * 256)
    }
  }
  return Array.from(random)
    .map((byte) => byte.toString(16).padStart(2, '0'))
    .join('')
}

const TOPUP_IDEMPOTENCY_STORAGE_PREFIX = 'runara:topup-idem:v1'

export function isReliableUserId(userId: unknown): userId is number {
  return typeof userId === 'number' && Number.isSafeInteger(userId) && userId > 0
}

export function getPackageTopupStorageKey(
  userId: number,
  packageID: number,
  mode: 'sandbox' | 'live',
): string {
  return `${TOPUP_IDEMPOTENCY_STORAGE_PREFIX}:u:${userId}:pkg:${packageID}:m:${mode}`
}

export function getCustomTopupStorageKey(
  userId: number,
  amount: number,
  mode: 'sandbox' | 'live',
): string {
  return `${TOPUP_IDEMPOTENCY_STORAGE_PREFIX}:u:${userId}:amt:${amount}:m:${mode}`
}

export function readPersistedTopupKey(storageKey: string | null): string | null {
  if (!storageKey || typeof window === 'undefined') return null
  try {
    const value = window.sessionStorage.getItem(storageKey)
    return value && /^[a-zA-Z0-9_-]{16,128}$/.test(value) ? value : null
  } catch {
    return null
  }
}

export function persistTopupKey(storageKey: string | null, key: string): void {
  if (!storageKey || typeof window === 'undefined') return
  try {
    window.sessionStorage.setItem(storageKey, key)
  } catch {
    // Storage may be disabled or full; fall back to in-memory key only.
  }
}

export function clearPersistedTopupKey(storageKey: string | null): void {
  if (!storageKey || typeof window === 'undefined') return
  try {
    window.sessionStorage.removeItem(storageKey)
  } catch {
    // Ignore storage cleanup errors.
  }
}

export function hasLowCreditBalance(balanceCredits: number, upcomingRequiredCredits: number): boolean {
  return upcomingRequiredCredits > 0 && balanceCredits < upcomingRequiredCredits
}

// Decimal digits in each currency's minor unit. IDR is zero-decimal, so its minor unit
// equals its major unit; USD is stored in cents.
const CURRENCY_MINOR_UNITS: Record<string, number> = { IDR: 0, USD: 2 }

export const SUPPORTED_CURRENCIES = Object.keys(CURRENCY_MINOR_UNITS)

export function currencyMinorUnitDigits(currency: string): number {
  return CURRENCY_MINOR_UNITS[currency] ?? 2
}

// Backend stores money in minor units; Intl currency formatting expects major units.
// Unknown currencies fall back to 2 decimals — the conservative guess, since assuming
// zero would display a cents amount as if it were 100x larger.
export function toMajorUnits(amountMinor: number, currency: string): number {
  return amountMinor / 10 ** currencyMinorUnitDigits(currency)
}
