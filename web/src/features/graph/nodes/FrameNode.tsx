import type { NodeProps } from '@xyflow/react';
import { ChevronDown, Ungroup } from 'lucide-react';
import type { FrameData } from '@/features/graph/model/index.ts';
import { cn } from '@/shared/lib/utils';
import { frameCategory } from '@/features/graph/store/frames.ts';
import { useGraphStore } from '@/features/graph/store/graph.ts';
import { CATEGORY_LOOK, NEUTRAL_LOOK } from './categories.ts';

/**
 * A box around cards of one category, for tidying the canvas; its colour is the category's. It always wraps its members (see fitFrames), so it has no resize handle.
 * Only the header takes the mouse (drag it to move the whole group), so a selection rectangle drawn over the box still
 * reaches the nodes inside.
 */
export function FrameNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as FrameData;
  const updateData = useGraphStore(s => s.updateData);
  const ungroup = useGraphStore(s => s.removeNode); // for a frame, "delete" dissolves it
  const toggle = useGraphStore(s => s.toggleFrame);
  const members = useGraphStore(s => s.nodes.filter(n => n.parentId === id).length);
  const category = useGraphStore(s => frameCategory(s.nodes, id));
  const look = category ? CATEGORY_LOOK[category] : NEUTRAL_LOOK;

  return (
    <div className={cn('relative size-full rounded-2xl border-2 border-dashed', look.box, selected && 'border-primary/70')}>
      <div className="frame-drag-handle pointer-events-auto absolute inset-x-0 top-0 flex h-11 cursor-grab items-center gap-2 rounded-t-2xl px-3 active:cursor-grabbing">
        <button type="button" title={d.collapsed ? 'Expand details' : 'Collapse details'} onClick={() => toggle(id)} className="nodrag cursor-pointer rounded-md p-1 text-muted-foreground hover:bg-accent hover:text-foreground">
          <ChevronDown className={cn('size-4 transition-transform', d.collapsed && '-rotate-90')} />
        </button>
        <input
          className="nodrag min-w-0 flex-1 rounded-md bg-transparent px-1.5 py-1 text-base font-semibold text-foreground outline-none placeholder:text-muted-foreground/70 focus:bg-muted/50 sm:text-sm"
          value={d.title}
          placeholder="Group name"
          spellCheck={false}
          onChange={e => updateData(id, { title: e.target.value })}
        />
        <span className="shrink-0 text-[11px] text-muted-foreground" title="Drag cards in to add them; drag a card out to remove it">{members} nodes</span>
        <button type="button" title="Ungroup (nodes are kept)" onClick={() => ungroup(id)} className="nodrag cursor-pointer rounded-md p-1 text-muted-foreground hover:bg-accent hover:text-foreground">
          <Ungroup className="size-4" />
        </button>
      </div>
    </div>
  );
}
