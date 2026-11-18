import { Check, ChevronDown } from 'lucide-react';
import { Select as SelectPrimitive } from 'radix-ui';
import { cn } from '@/shared/lib/utils';
import { useFieldControl } from '@/shared/ui/field-context';

export interface Option<T extends string> {
  value: T;
  label: string;
}

/** shadcn-style select with a flat options API. */
export function Select<T extends string>({ value, options, onValueChange, className, id }: { value: T; options: Array<Option<T>>; onValueChange: (value: T) => void; className?: string; id?: string }) {
  const field = useFieldControl();
  return (
    <SelectPrimitive.Root value={value} onValueChange={v => onValueChange(v as T)}>
      <SelectPrimitive.Trigger
        id={id ?? field?.id}
        aria-labelledby={id ? undefined : field?.labelId}
        data-slot="select-trigger"
        className={cn(
          'flex h-8 w-full items-center justify-between gap-2 rounded-md border border-input bg-transparent px-2.5 text-base shadow-xs transition-colors focus-visible:border-ring focus-visible:ring-[2px] focus-visible:ring-ring/50 focus-visible:outline-none data-[placeholder]:text-muted-foreground sm:text-xs',
          className,
        )}
      >
        <SelectPrimitive.Value />
        <SelectPrimitive.Icon asChild>
          <ChevronDown className="size-3.5 opacity-60" />
        </SelectPrimitive.Icon>
      </SelectPrimitive.Trigger>
      <SelectPrimitive.Portal>
        <SelectPrimitive.Content
          position="popper"
          sideOffset={4}
          className="z-50 min-w-[var(--radix-select-trigger-width)] origin-[var(--radix-select-content-transform-origin)] overflow-hidden rounded-md border bg-popover text-popover-foreground shadow-xl data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 data-[state=open]:duration-150 data-[state=open]:ease-out"
        >
          <SelectPrimitive.Viewport className="p-1">
            {options.map(option => (
              <SelectPrimitive.Item
                key={option.value}
                value={option.value}
                className="relative flex cursor-pointer items-center rounded-sm py-1.5 pr-7 pl-2 text-xs outline-none select-none data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground"
              >
                <SelectPrimitive.ItemText>{option.label}</SelectPrimitive.ItemText>
                <SelectPrimitive.ItemIndicator className="absolute right-2 flex items-center">
                  <Check className="size-3.5" />
                </SelectPrimitive.ItemIndicator>
              </SelectPrimitive.Item>
            ))}
          </SelectPrimitive.Viewport>
        </SelectPrimitive.Content>
      </SelectPrimitive.Portal>
    </SelectPrimitive.Root>
  );
}
