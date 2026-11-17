import type * as React from 'react';
import { cn } from '@/shared/lib/utils';
import { useFieldControl } from '@/shared/ui/field-context';

export function Input({ className, type, id, ...props }: React.ComponentProps<'input'>) {
  const field = useFieldControl();
  return (
    <input
      type={type}
      id={id ?? field?.id}
      data-slot="input"
      className={cn(
        'flex h-8 w-full min-w-0 rounded-md border border-input bg-transparent px-2.5 py-1 text-base shadow-xs transition-colors placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[2px] focus-visible:ring-ring/50 focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50 sm:text-xs',
        className,
      )}
      {...props}
    />
  );
}

export function Textarea({ className, id, ...props }: React.ComponentProps<'textarea'>) {
  const field = useFieldControl();
  return (
    <textarea
      id={id ?? field?.id}
      data-slot="textarea"
      className={cn(
        'flex min-h-16 w-full rounded-md border border-input bg-transparent px-2.5 py-1.5 font-mono text-base shadow-xs transition-colors placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[2px] focus-visible:ring-ring/50 focus-visible:outline-none disabled:opacity-50 sm:text-xs',
        className,
      )}
      {...props}
    />
  );
}
