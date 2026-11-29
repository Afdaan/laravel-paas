import { act } from 'react'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it } from 'vitest'

import useLanguageStore from '@/stores/languageStore'
import NotFound from './NotFound'

describe('NotFound', () => {
  beforeEach(() => {
    localStorage.clear()
    useLanguageStore.setState({ language: 'id' })
  })

  it('uses the active language and exposes recovery links', () => {
    render(
      <MemoryRouter>
        <NotFound />
      </MemoryRouter>
    )

    expect(screen.getByRole('heading', { name: 'Halaman tidak ditemukan' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /buka halaman beranda/i })).toHaveAttribute('href', '/')
    expect(screen.getByRole('link', { name: /kembali ke beranda/i })).toHaveAttribute('href', '/')
    expect(screen.getByRole('link', { name: /buka dasbor/i })).toHaveAttribute('href', '/dashboard')

    act(() => useLanguageStore.getState().setLanguage('en'))

    expect(screen.getByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /go to homepage/i })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /back to homepage/i })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /open dashboard/i })).toBeInTheDocument()
  })
})
