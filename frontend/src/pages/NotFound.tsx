import { ArrowLeft, LayoutDashboard } from 'lucide-react'
import { Link } from 'react-router-dom'

import { buttonVariants } from '@/components/ui/button'
import useTranslation from '@/lib/useTranslation'

function NotFound() {
  const { t } = useTranslation()

  return (
    <main className="relative min-h-svh overflow-hidden bg-background text-foreground">
      <div className="pointer-events-none absolute inset-0" aria-hidden="true">
        <div className="absolute inset-x-0 top-20 border-t border-border/70 sm:top-24" />
        <div className="absolute inset-y-0 left-[8%] hidden border-l border-border/50 lg:block" />
        <div className="absolute inset-y-0 right-[8%] hidden border-l border-border/50 lg:block" />
      </div>

      <header className="relative z-10 mx-auto flex h-20 max-w-6xl items-center px-6 sm:h-24 sm:px-10 lg:px-16">
        <Link
          to="/"
          aria-label={t('notFound.homeLinkLabel')}
          className="rounded-lg p-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background"
        >
          <img src="/runara-icon.png" alt="" className="size-9 object-contain" />
        </Link>
      </header>

      <section
        className="relative z-10 mx-auto grid min-h-[calc(100svh-5rem)] max-w-6xl items-center gap-10 px-6 py-12 sm:min-h-[calc(100svh-6rem)] sm:px-10 sm:py-16 lg:grid-cols-[0.9fr_1.1fr] lg:gap-20 lg:px-16"
        aria-labelledby="not-found-title"
      >
        <div className="relative flex items-center justify-center lg:justify-start" aria-hidden="true">
          <p className="select-none text-[clamp(8rem,28vw,19rem)] font-semibold leading-[0.72] tracking-[-0.1em] text-muted/70 lg:-ml-3 lg:text-[clamp(12rem,22vw,19rem)]">
            404
          </p>
          <span className="absolute bottom-0 left-1/2 h-px w-20 -translate-x-1/2 bg-border lg:left-0 lg:translate-x-0" />
        </div>

        <div className="flex flex-col items-center text-center lg:items-start lg:text-left">
          <h1
            id="not-found-title"
            className="max-w-2xl text-balance text-4xl font-semibold tracking-[-0.045em] sm:text-5xl lg:text-6xl"
          >
            {t('notFound.title')}
          </h1>

          <p className="mt-5 max-w-xl text-pretty text-sm leading-6 text-muted-foreground sm:text-base sm:leading-7">
            {t('notFound.description')}
          </p>

          <div className="mt-8 flex w-full flex-col gap-3 sm:w-auto sm:flex-row">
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
