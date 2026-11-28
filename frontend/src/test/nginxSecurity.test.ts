import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const nginxConfig = readFileSync(resolve(process.cwd(), 'nginx.conf'), 'utf8')
const cspHeader = nginxConfig
  .split('\n')
  .find((line) => line.includes('add_header Content-Security-Policy "'))

const directive = (name: string) => {
  const match = cspHeader?.match(new RegExp(`${name} ([^;\"]+)`))
  return match?.[1]?.trim() ?? ''
}

describe('frontend Nginx security headers', () => {
  it('enforces CSP on SPA document responses', () => {
    expect(cspHeader).toBeDefined()
    expect(cspHeader).toContain(' always;')
    expect(nginxConfig).not.toContain('Content-Security-Policy-Report-Only')
  })

  it('restricts JavaScript to Runara and the Cloudflare analytics beacon', () => {
    expect(directive('script-src')).toBe(
      "'self' https://static.cloudflareinsights.com/beacon.min.js https://static.cloudflareinsights.com/beacon.min.js/",
    )
  })

  it('allows only the external image host used by GitHub avatars', () => {
    expect(directive('img-src')).toBe("'self' data: blob: https://avatars.githubusercontent.com")
  })

  it('blocks unsafe document capabilities', () => {
    expect(directive('object-src')).toBe("'none'")
    expect(directive('frame-ancestors')).toBe("'none'")
    expect(directive('base-uri')).toBe("'self'")
    expect(directive('form-action')).toBe("'self'")
  })
})
