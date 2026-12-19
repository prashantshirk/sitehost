import { cva, type VariantProps } from 'class-variance-authority';
import type { HTMLAttributes } from 'react';
import { cn } from '../../lib/utils';

const alertVariants = cva('relative w-full rounded-md border px-4 py-3 text-sm [&_svg]:size-4', {
  variants: {
    variant: {
      default: 'bg-background text-foreground',
      warning: 'border-amber-600/30 bg-amber-500/10 text-amber-800 dark:text-amber-300',
      destructive: 'border-red-600/30 bg-red-500/10 text-red-800 dark:text-red-300',
    },
  },
  defaultVariants: { variant: 'default' },
});

export function Alert({ className, variant, ...props }: HTMLAttributes<HTMLDivElement> & VariantProps<typeof alertVariants>) {
  return <div role="alert" className={cn(alertVariants({ variant }), className)} {...props} />;
}
