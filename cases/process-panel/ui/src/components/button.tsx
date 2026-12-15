import { cva, type VariantProps } from 'class-variance-authority'
import { clsx } from 'clsx'
import type { ComponentProps } from 'react'
import { twMerge } from 'tailwind-merge'

// Adapted from the shadcn/ui Button.
const buttonVariants = cva(
  'inline-flex min-h-8 items-center justify-center gap-2 rounded-md border px-3 text-sm font-medium disabled:opacity-50',
  {
    variants: {
      variant: {
        outline: 'panel-button',
        selected: 'panel-button panel-button-selected',
      },
    },
    defaultVariants: { variant: 'outline' },
  },
)

type ButtonProps = ComponentProps<'button'> & VariantProps<typeof buttonVariants>

export function Button({ className, variant, type = 'button', ...props }: ButtonProps) {
  return (
    <button
      type={type}
      data-slot="button"
      className={twMerge(clsx(buttonVariants({ variant }), className))}
      {...props}
    />
  )
}
