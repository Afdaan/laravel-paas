import { ArrowLeft, LayoutDashboard } from 'lucide-react'
import { Link } from 'react-router-dom'

import { buttonVariants } from '@/components/ui/button'
import useTranslation from '@/lib/useTranslation'

function NotFound() {
  const { t } = useTranslation()

  return (
    <main className="relative min-h-svh overflow-hidden bg-background text-foreground">
      <div className="pointer-events-none absolute inset-0" aria-hidden="true">
        <div className="absolute inset-y-0 left-[8%] hidden border-l border-border/50 lg:block" />
        <div className="absolute inset-y-0 right-[8%] hidden border-l border-border/50 lg:block" />
      </div>

      <section
        className="relative z-10 mx-auto grid min-h-svh max-w-6xl items-center gap-10 px-6 py-12 sm:px-10 sm:py-16 lg:grid-cols-[0.9fr_1.1fr] lg:gap-20 lg:px-16"
        aria-labelledby="not-found-title"
      >
        <div className="relative flex items-center justify-center gap-2 sm:gap-3 lg:justify-start lg:gap-0">
          <Link
            to="/"
            aria-label={t('notFound.homeLinkLabel')}
            className="shrink-0 rounded-lg p-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background lg:absolute lg:left-0 lg:-translate-x-[calc(100%+0.75rem)]"
          >
            <img src="/runara-icon-256.png" alt="" className="size-20 object-contain sm:size-24 lg:size-28" />
          </Link>

          <div className="relative" aria-hidden="true">
            <p className="select-none text-[clamp(7rem,24vw,18rem)] font-extrabold leading-[0.82] tracking-[-0.085em] text-foreground lg:text-[clamp(11rem,19vw,18rem)]">
              <span>4</span>
              <span className="text-muted/70">0</span>
              <span>4</span>
            </p>
            <span className="absolute bottom-0 left-0 h-px w-20 bg-border" />
          </div>
        </div>

        <div className="flex flex-col items-center text-center lg:items-start lg:text-left">
          <h1
            id="not-found-title"
            className="max-w-2xl text-balance text-[clamp(3.25rem,8vw,7rem)] font-extrabold leading-[0.92] tracking-[-0.055em]"
          >
            {t('notFound.title')}
          </h1>

          <p className="mt-6 max-w-xl text-pretty text-base font-medium leading-7 text-muted-foreground sm:text-lg sm:leading-8">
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
