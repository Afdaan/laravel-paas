import { ArrowLeft, LayoutDashboard } from 'lucide-react'
import { Link } from 'react-router-dom'

import { buttonVariants } from '@/components/ui/button'
import useTranslation from '@/lib/useTranslation'

function NotFound() {
  const { t } = useTranslation()

  return (
    <main className="min-h-svh bg-background p-4 text-foreground sm:p-6">
      <section
        className="relative flex min-h-[calc(100svh-2rem)] items-center justify-center overflow-hidden rounded-3xl border border-border bg-card px-6 py-24 sm:min-h-[calc(100svh-3rem)] sm:px-10"
        aria-labelledby="not-found-title"
      >
        <img
          src="/runara-icon.png"
          alt=""
          className="absolute left-1/2 top-8 size-9 -translate-x-1/2 object-contain sm:top-10"
        />

        <div className="mx-auto flex w-full max-w-3xl flex-col items-center text-center">
          <p
            className="select-none text-[clamp(7rem,22vw,13rem)] font-semibold leading-none tracking-[-0.08em] text-muted/70"
            aria-hidden="true"
          >
            404
          </p>

          <h1
            id="not-found-title"
            className="mt-6 max-w-2xl text-balance text-4xl font-semibold tracking-[-0.04em] sm:text-5xl lg:text-6xl"
          >
            {t('notFound.title')}
          </h1>

          <p className="mt-5 max-w-2xl text-pretty text-sm leading-6 text-muted-foreground sm:text-base sm:leading-7">
            {t('notFound.description')}
          </p>

          <div className="mt-8 flex w-full flex-col justify-center gap-3 sm:w-auto sm:flex-row">
            <Link
              to="/"
              className={buttonVariants({
                size: 'lg',
                className: 'min-h-11 px-4',
              })}
            >
              <ArrowLeft aria-hidden="true" />
              {t('notFound.backToHome')}
            </Link>
            <Link
              to="/dashboard"
              className={buttonVariants({
                variant: 'outline',
                size: 'lg',
                className: 'min-h-11 px-4',
              })}
            >
              <LayoutDashboard aria-hidden="true" />
              {t('notFound.openDashboard')}
            </Link>
          </div>
        </div>
      </section>
    </main>
  )
}

export default NotFound
