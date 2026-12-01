import { describe, expect, it } from 'vitest'
import { isValidCustomDomain, normalizeCustomDomain } from './customDomain'

describe('custom domain helpers', () => {
  it('normalizes accepted hostnames', () => {
    expect(normalizeCustomDomain('  WWW.Example.COM  ')).toBe('www.example.com')
    expect(isValidCustomDomain('example.co.id')).toBe(true)
    expect(isValidCustomDomain('shop.xn--p1ai')).toBe(true)
    expect(isValidCustomDomain('app.example.test')).toBe(true) // Syntax only; production ownership is enforced by the backend.
  })

  it.each([
    '',
    'numart',
    'https://example.com',
    'example.com/path',
    'example.com:443',
    '*.example.com',
    'example..com',
    '-example.com',
    'example-.com',
    'example.123',
    '127.0.0.1',
    'münchen.example',
    `${'a'.repeat(64)}.com`,
    `${'a.'.repeat(126)}example.com`,
  ])('rejects invalid hostname %s', value => {
    expect(isValidCustomDomain(value)).toBe(false)
  })
})
