import type { ComponentProps } from 'react'
import { motion, useReducedMotion } from 'framer-motion'
import useTranslation from '@/lib/useTranslation'
import { cn } from '@/lib/utils'

// Scripted tetris fill: blocks drop into preset slots on a 4x4 well, staggered,
// then the whole stack loops. No physics engine — predetermined coordinates.
// Fill the well bottom-up, row by row, so it reads as a stack completing.
const blocks: Array<[number, number]> = [
  [0, 3], [1, 3], [2, 3], [3, 3],
  [0, 2], [1, 2], [2, 2], [3, 2],
  [0, 1], [1, 1], [2, 1], [3, 1],
  [0, 0], [1, 0], [2, 0], [3, 0],
]

export function BlockLoader({
  compact = false,
  className,
  style,
  ...props
}: ComponentProps<'div'> & { compact?: boolean }) {
  const reduceMotion = useReducedMotion()
  const cell = compact ? 6 : 16
  const gap = compact ? 2 : 3
  const step = cell + gap
  const wellSize = 4 * step - gap

  return (
    <div
      aria-hidden="true"
      className={cn('relative text-primary', className)}
      style={{ width: wellSize, height: wellSize, ...style }}
      {...props}
    >
      {blocks.map(([col, row], i) => {
        const left = col * step
        const top = row * step
        return (
          <motion.span
            key={i}
            className={cn('absolute bg-current', compact ? 'rounded-[1.5px]' : 'rounded-[3px]')}
            style={{ width: cell, height: cell, left }}
            initial={reduceMotion ? { top, opacity: 1 } : { top: -step, opacity: 0 }}
            animate={
              reduceMotion
                ? { top, opacity: 1 }
                : { top: [-step, top, top, -step], opacity: [0, 1, 1, 0] }
            }
            transition={
              reduceMotion
                ? undefined
                : {
                    duration: 3,
                    times: [0, 0.2, 0.9, 1],
                    repeat: Infinity,
                    ease: 'easeInOut',
                    delay: i * 0.1,
                  }
            }
          />
        )
      })}
    </div>
  )
}

export default function LoadingScreen() {
  const reduceMotion = useReducedMotion()
  const { t } = useTranslation()

  return (
    <div className="flex min-h-screen flex-col items-center justify-center gap-6 bg-background font-sans antialiased">
      <BlockLoader />
      <motion.p
        className="text-sm font-medium tracking-wide text-muted-foreground"
        animate={reduceMotion ? undefined : { opacity: [0.5, 1, 0.5] }}
        transition={{ duration: 1.6, repeat: Infinity, ease: 'easeInOut' }}
      >
        {t('common.loading')}
      </motion.p>
    </div>
  )
}
