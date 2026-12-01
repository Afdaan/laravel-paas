import type { ComponentProps, ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { BlockLoader } from '@/components/LoadingScreen'

// Radial bar spinner (v-spinner-14 style): 12 bars fade in sequence around a
// circle. Pure CSS via the `spinner-bar` keyframe in index.css — no JS ticker.
const BARS = Array.from({ length: 12 }, (_, i) => i)

export function Spinner({ className, ...props }: ComponentProps<'span'>) {
  return (
    <span
      role="status"
      aria-label="Loading"
      className={cn('relative inline-block size-4 shrink-0', className)}
      {...props}
    >
      {BARS.map((i) => (
        <span
          key={i}
          className="absolute left-1/2 top-0 h-[30%] w-[8%] -translate-x-1/2 rounded-full bg-current"
          style={{
            transformOrigin: 'center 166%',
            transform: `rotate(${i * 30}deg)`,
            animation: 'spinner-bar 1s linear infinite',
            animationDelay: `${(i - 12) / 12}s`,
          }}
        />
      ))}
    </span>
  )
}

export function LoadingState({ label, className }: { label: ReactNode; className?: string }) {
  return (
    <div
      role="status"
      aria-live="polite"
      className={cn('flex items-center justify-center', className)}
    >
      <div className="flex items-center gap-3 text-sm font-medium text-muted-foreground">
        <BlockLoader compact className="shrink-0" />
        <span>{label}</span>
      </div>
    </div>
  )
}
