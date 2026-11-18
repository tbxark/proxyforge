import { ChevronRight } from 'lucide-react';
import { useEffect, useId, useState } from 'react';
import type { ComponentProps, ReactNode } from 'react';
import { Label } from '@/shared/ui/label';
import { Input, Textarea } from '@/shared/ui/input';
import { FieldContext } from '@/shared/ui/field-context';
import { cn } from '@/shared/lib/utils';

export function Field({ label, hint, children, className }: { label: string; hint?: ReactNode; children: ReactNode; className?: string }) {
  const id = useId();
  const labelId = `${id}-label`;
  return (
    <FieldContext.Provider value={{ id, labelId }}>
      <div className={cn('flex flex-col gap-1.5', className)}>
        <Label id={labelId} htmlFor={id}>{label}</Label>
        {children}
        {hint && <p className="text-[11px] leading-snug text-muted-foreground">{hint}</p>}
      </div>
    </FieldContext.Provider>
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
export function JsonField({ label, value, onChange, validate, rows = 4, hint }: { label: string; value: unknown; onChange: (value: unknown) => void; validate?: (value: unknown) => string; rows?: number; hint?: string }) {
  const formatted = value === undefined ? '' : JSON.stringify(value, null, 2);
  const [text, setText] = useState(formatted);
  const [error, setError] = useState('');
  const [interacted, setInteracted] = useState(false);
  const errorId = `${useId()}-error`;
  useEffect(() => {
    setText(formatted);
    setError('');
  }, [formatted]);
  const commit = () => {
    setInteracted(true);
    if (text.trim() === '') {
      setError('');
      onChange(undefined);
      return;
    }
    try {
      const parsed = JSON.parse(text);
      const invalid = validate?.(parsed) ?? '';
      if (invalid) {
        setError(invalid);
        return;
      }
      setError('');
      onChange(parsed);
    } catch (e) {
      setError(`Invalid JSON: ${e instanceof Error ? e.message : String(e)}`);
    }
  };
  return (
    <Field label={label} hint={hint}>
      <Textarea
        rows={rows}
        value={text}
        spellCheck={false}
        aria-invalid={interacted && error !== '' ? 'true' : 'false'}
        aria-describedby={error ? errorId : undefined}
        onChange={event => setText(event.target.value)}
        onBlur={commit}
      />
      {error && <p id={errorId} className="text-[11px] text-red-400">{error}</p>}
    </Field>
  );
}

/**
 * Text box that hands its value over on blur / Enter, not on every keystroke, so half-typed input never reaches the
 * store. `validate` returns why a value is not acceptable ('' when it is): such a value is flagged and not handed over.
 */
export function CommitInput({ value, onCommit, validate, className, ...props }: { value: string; onCommit: (value: string) => void; validate?: (value: string) => string } & Omit<ComponentProps<typeof Input>, 'value' | 'onChange' | 'onBlur'>) {
  const [draft, setDraft] = useState(value);
  const [interacted, setInteracted] = useState(false);
  useEffect(() => setDraft(value), [value]);
  const error = validate?.(draft) ?? '';
  const commit = () => {
    setInteracted(true);
    if (!error && draft !== value) onCommit(draft);
  };
  return (
    <Input
      {...props}
      className={cn(error && 'border-red-500/60', className)}
      title={error || props.title}
      aria-invalid={interacted && error !== '' ? 'true' : 'false'}
      value={draft}
      onChange={e => setDraft(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => {
        if (e.key === 'Enter') e.currentTarget.blur();
        props.onKeyDown?.(e);
      }}
    />
  );
}
