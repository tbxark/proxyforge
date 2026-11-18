import { Handle, Position, useUpdateNodeInternals } from '@xyflow/react';
import { Copy, Trash2 } from 'lucide-react';
import { createContext, useContext, useEffect } from 'react';
import type { ReactNode } from 'react';
import type { NodeKind, Tone } from '@/features/graph/model/index.ts';
import { cn } from '@/shared/lib/utils';
import { useGraphStore } from '@/features/graph/store/graph.ts';
import { useResultStore } from '@/features/graph/store/result.ts';
import { lookOf } from './categories.ts';



/** True while a node is rendered in the inspector (NodePanel): the same details, as a plain form with no card or connection points. */
export const InDrawer = createContext(false);

export const TONES: Record<Tone, string> = {
  sky: '!border-sky-400 !bg-sky-950 !shadow-sky-500/30',
  amber: '!border-amber-400 !bg-amber-950 !shadow-amber-500/30',
  violet: '!border-violet-400 !bg-violet-950 !shadow-violet-500/30',
  rose: '!border-rose-400 !bg-rose-950 !shadow-rose-500/30',
};

export interface HandleDef {
  id: string;
  label: string;
  tone: Tone;
}

interface Props {
  id: string;
  title: string;
  subtitle?: string;
  icon: ReactNode;
  /** Which kind of card this is: its category sets the colour of the icon and the header. */
  kind: NodeKind;
  selected?: boolean;
  width?: number;
  inputs?: HandleDef[];
  outputs?: HandleDef[];
  children?: ReactNode;
  /** Greyed out, e.g. a paused server. */
  dimmed?: boolean;
  /** Extra controls in the header, next to copy and delete. */
  headerExtra?: ReactNode;
}

/** Card chrome shared by every node: header, labelled connection points, issue list. */
export function NodeShell({ id, title, subtitle, icon, kind, selected, width = 300, inputs = [], outputs = [], children, dimmed, headerExtra }: Props) {
  const inDrawer = useContext(InDrawer);
  const updateNodeInternals = useUpdateNodeInternals();
  const removeNode = useGraphStore(s => s.removeNode);
  const duplicateNode = useGraphStore(s => s.duplicateNode);
  const issues = useResultStore(s => s.byNode.get(id));
  // Inside a folded frame only the header and the connection points stay; the details are folded away.
  const folded = useGraphStore((s) => {
    if (inDrawer) return false;
    const parent = s.nodes.find(n => n.id === id)?.parentId;
    return parent !== undefined && (s.nodes.find(n => n.id === parent)?.data as { collapsed?: boolean } | undefined)?.collapsed === true;
  });
  const look = lookOf(kind);
  const rows = Math.max(inputs.length, outputs.length);
  const hasError = issues?.some(i => i.level === 'error') ?? false;
  const inputIds = inputs.map(i => i.id).join(',');
  const outputIds = outputs.map(o => o.id).join(',');

  useEffect(() => {
    if (!inDrawer) updateNodeInternals(id);
  }, [id, rows, folded, inputIds, outputIds, inDrawer, updateNodeInternals]);

  if (inDrawer) {
    return (
      <div className="flex flex-col gap-3.5">
        <div className="flex items-center justify-between gap-2">
          <div className="flex min-w-0 items-center gap-2.5">
            <div className={cn('flex size-8 shrink-0 items-center justify-center rounded-lg border border-border [&_svg]:size-4', look.accent)}>{icon}</div>
            <div className="min-w-0">
              <div className="truncate text-sm font-bold">{title}</div>
              {subtitle && <div className="truncate text-[11px] text-muted-foreground">{subtitle}</div>}
            </div>
          </div>
          <div className="flex items-center gap-0.5 text-muted-foreground">
            {headerExtra}
            <button type="button" title="Duplicate node" onClick={() => duplicateNode(id)} className="cursor-pointer rounded-md p-1.5 transition-colors hover:bg-accent hover:text-foreground">
              <Copy className="size-4" />
            </button>
            <button type="button" title="Delete node" onClick={() => removeNode(id)} className="cursor-pointer rounded-md p-1.5 transition-colors hover:bg-red-500/10 hover:text-red-400">
              <Trash2 className="size-4" />
            </button>
          </div>
        </div>
        {issues?.map((issue, index) => (
          <p key={index} className={cn('rounded-md px-2.5 py-1.5 text-[11px] leading-snug', issue.level === 'error' ? 'bg-red-500/10 text-red-300' : 'bg-amber-500/10 text-amber-300')}>{issue.message}</p>
        ))}
        {children}
      </div>
    );
  }

  return (
    <div
      className={cn(
        'relative rounded-2xl border bg-card/95 text-foreground shadow-2xl backdrop-blur-xl transition-[box-shadow,border-color] duration-150 ease-out',
        'border-border',
        selected && 'border-primary ring-2 ring-primary/60',
        hasError && !selected && 'border-red-500/60 ring-1 ring-red-500/40',
        dimmed && 'border-dashed opacity-55 saturate-50',
      )}
      style={{ width }}
    >
      <div className={cn('flex cursor-grab items-center justify-between gap-2 rounded-t-2xl border-b border-border px-3.5 py-2.5 active:cursor-grabbing', look.head)}>
        <div className="pointer-events-none flex min-w-0 items-center gap-2">
          <div className={cn('flex size-6 shrink-0 items-center justify-center rounded-lg border border-border [&_svg]:size-3.5', look.accent)}>{icon}</div>
          <div className="min-w-0">
            <div className="truncate text-[13px] font-semibold leading-tight">{title}</div>
            {subtitle && <div className="truncate text-[11px] text-muted-foreground">{subtitle}</div>}
          </div>
        </div>
        <div className="nodrag nopan flex items-center gap-0.5 text-muted-foreground">
          {headerExtra}
          <button type="button" title="Duplicate node" onClick={() => duplicateNode(id)} className="cursor-pointer rounded-md p-1 transition-colors hover:bg-accent hover:text-foreground">
            <Copy className="size-3.5" />
          </button>
          <button type="button" title="Delete node" onClick={() => removeNode(id)} className="cursor-pointer rounded-md p-1 transition-colors hover:bg-red-500/10 hover:text-red-400">
            <Trash2 className="size-3.5" />
          </button>
        </div>
      </div>

      {rows > 0 && (
        <div className="pt-2">
          {Array.from({ length: rows }, (_, index) => {
            const input = inputs[index];
            const output = outputs[index];
            return (
              <div key={index} className="relative grid min-h-6 grid-cols-2 items-center gap-3 px-3.5">
                <div className="min-w-0">
                  {input && (
                    <>
                      <Handle type="target" position={Position.Left} id={input.id} className={cn('!size-3.5 !rounded-full !border-2 !shadow-md transition-transform duration-150 ease-out', TONES[input.tone])} />
                      <span className="pointer-events-none block text-[11px] leading-4 text-muted-foreground">{input.label}</span>
                    </>
                  )}
                </div>
                <div className="min-w-0 text-right">
                  {output && (
                    <>
                      <span className="pointer-events-none block text-[11px] leading-4 text-muted-foreground">{output.label}</span>
                      <Handle type="source" position={Position.Right} id={output.id} className={cn('!size-3.5 !rounded-full !border-2 !shadow-md transition-transform duration-150 ease-out hover:!scale-125', TONES[output.tone])} />
                    </>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}

      {issues && issues.length > 0 && (
        <div className="nodrag nopan mx-3.5 mt-2 flex flex-col gap-1">
          {issues.slice(0, 3).map((issue, index) => (
            <p key={index} className={cn('rounded-md px-2 py-1 text-[11px] leading-snug', issue.level === 'error' ? 'bg-red-500/10 text-red-300' : 'bg-amber-500/10 text-amber-300')}>
              {issue.message}
            </p>
          ))}
          {issues.length > 3 && <p className="text-[11px] text-muted-foreground/70">{issues.length - 3} more, see Issues</p>}
        </div>
      )}

      {folded ? <div className="h-2.5" /> : <div className="nodrag nopan flex flex-col gap-3 px-3.5 pt-2.5 pb-3.5">{children}</div>}
    </div>
  );
}
