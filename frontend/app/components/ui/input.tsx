import * as React from 'react'

import { cn } from '~/lib/utils'

export interface InputProps
  extends React.InputHTMLAttributes<HTMLInputElement> {}

const Input = React.forwardRef<HTMLInputElement, InputProps>(
  ({ className, ...props }, ref) => (
    <input
      className={cn(
        'h-10 w-full rounded-md border border-zinc-500 bg-zinc-900 px-3 text-base text-zinc-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-50 disabled:opacity-50',
        className
      )}
      ref={ref}
      {...props}
    />
  )
)
Input.displayName = 'Input'

export { Input }
