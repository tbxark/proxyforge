import { ChevronRight } from 'lucide-react';
import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/input';
import { cn } from '@/lib/utils';

export function Field({ label, hint, children, className }: { label: string; hint?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <div className={cn('flex flex-col gap-1.5', className)}>
      <Label>{label}</Label>
      {children}
      {hint && <p className="text-[10px] leading-snug text-muted-foreground">{hint}</p>}
    </div>
  );
}

/** Collapsible section for advanced settings. */
export function Advanced({ title = 'Advanced', children }: { title?: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <div>
      <button type="button" onClick={() => setOpen(!open)} className="flex cursor-pointer items-center gap-1 text-[11px] font-medium text-muted-foreground hover:text-foreground">
        <ChevronRight className={cn('size-3 transition-transform', open && 'rotate-90')} />
        {title}
      </button>
      {open && <div className="mt-2 flex flex-col gap-2.5">{children}</div>}
    </div>
  );
}

/** JSON text area; invalid JSON is flagged and not committed. */
export function JsonField({ label, value, onChange, rows = 4, hint }: { label: string; value: unknown; onChange: (value: unknown) => void; rows?: number; hint?: string }) {
  const formatted = value === undefined ? '' : JSON.stringify(value, null, 2);
  const [text, setText] = useState(formatted);
  const [error, setError] = useState('');
  useEffect(() => {
    setText(formatted);
    setError('');
  }, [formatted]);
  const commit = () => {
    if (text.trim() === '') {
      setError('');
      onChange(undefined);
      return;
    }
    try {
      onChange(JSON.parse(text));
      setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };
  return (
    <Field label={label} hint={hint}>
      <Textarea rows={rows} value={text} spellCheck={false} onChange={event => setText(event.target.value)} onBlur={commit} />
      {error && <p className="text-[10px] text-red-400">Invalid JSON: {error}</p>}
    </Field>
  );
}
