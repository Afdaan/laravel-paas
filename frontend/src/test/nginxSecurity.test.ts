import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const nginxConfig = readFileSync(resolve(process.cwd(), 'nginx.conf'), 'utf8')
const cspHeader = nginxConfig
  .split('\n')
  .find((line) => line.includes('add_header Content-Security-Policy "'))
const spaRouteLocation = nginxConfig
  .split('\n')
  .find((line) => line.trimStart().startsWith('location ~ ^/(?:login'))
const spaRoutePattern = spaRouteLocation?.trim().match(/^location ~ (.+) \{$/)?.[1]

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

describe('frontend Nginx SPA routing', () => {
  it('serves every registered React route as a valid SPA document', () => {
    expect(spaRoutePattern).toBeDefined()
    const isValidSpaRoute = new RegExp(spaRoutePattern!)

    expect([
      '/login',
      '/setup',
      '/dashboard',
      '/projects',
      '/projects/new',
      '/projects/project-uid',
      '/projects/project-uid/deployments/current',
      '/projects/project-uid/database',
      '/databases',
      '/billing',
      '/domains',
      '/feedback',
      '/settings',
      '/secretstores',
      '/admin',
      '/admin/dashboard',
      '/admin/users',
      '/admin/projects',
      '/admin/containers',
      '/admin/images',
      '/admin/networks',
      '/admin/volumes',
      '/admin/settings',
      '/admin/feedback',
      '/admin/databases',
      '/admin/domains',
      '/admin/queue',
      '/admin/secretstores',
      '/admin/billing',
    ].every((path) => isValidSpaRoute.test(path))).toBe(true)
  })

  it('preserves HTTP 404 for unknown routes while loading the React app shell', () => {
    expect(nginxConfig).toContain('error_page 404 /index.html;')
    expect(nginxConfig).toContain('try_files $uri $uri/ =404;')

    expect(spaRoutePattern).toBeDefined()
    const isValidSpaRoute = new RegExp(spaRoutePattern!)
    expect(['/owner', '/unknown', '/admin/unknown', '/projects/project-uid/unknown'].some((path) => isValidSpaRoute.test(path))).toBe(false)
  })
})
