export function normalizeCustomDomain(value: string): string {
  return value.trim().toLowerCase()
}

export function isValidCustomDomain(value: string): boolean {
  const domain = normalizeCustomDomain(value)
  if (!domain || domain.length > 253 || !domain.includes('.')) return false

  const labels = domain.split('.')
  if (labels.some(label => (
    !label
    || label.length > 63
    || label.startsWith('-')
    || label.endsWith('-')
    || !/^[a-z0-9-]+$/.test(label)
  ))) return false

  return !/^\d+$/.test(labels[labels.length - 1])
}
