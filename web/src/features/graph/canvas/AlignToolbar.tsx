import { Group, Ungroup, X } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';
import { cn } from '@/shared/lib/utils';
import { MOD, SHIFT_MOD } from '@/shared/lib/shortcuts.ts';
import { groupableCategories } from '@/features/graph/store/frames.ts';
import { layoutTargets, useGraphStore } from '@/features/graph/store/graph.ts';
import { ALIGN_GROUPS } from './alignTools.tsx';

/**
 * Floats above the canvas while two or more nodes are selected, or a frame with two or more members: a selected frame
 * stands for its members, so the layout tools work on a whole group at once.
 */
export function AlignToolbar() {
  const [selected, count] = useGraphStore(useShallow(s => [s.nodes.filter(n => n.selected).length, layoutTargets(s.nodes).length]));
  const categories = useGraphStore(s => groupableCategories(s.nodes, new Set(s.nodes.filter(n => n.selected).map(n => n.id))).size);
  const group = useGraphStore(s => s.group);
  const ungroup = useGraphStore(s => s.ungroup);
  const align = useGraphStore(s => s.align);
  const clear = useGraphStore(s => s.clearSelection);
  if (count < 2 && selected < 2) return null;

  return (
    <div className="absolute top-[64px] left-1/2 z-20 flex max-w-[calc(100%_-_16px)] -translate-x-1/2 animate-in fade-in-0 zoom-in-95 items-center gap-1 overflow-x-auto rounded-xl border bg-popover/95 px-2 py-1.5 shadow-xl backdrop-blur-xl duration-150 ease-out [&>*]:shrink-0">
      <span className="px-1.5 text-[11px] font-medium text-muted-foreground">{count === selected ? `${count} selected` : `${selected} selected · ${count} nodes`}</span>
      {ALIGN_GROUPS.map((group, index) => (
        <div key={index} className="flex items-center gap-0.5 border-l pl-1">
          {group.map(tool => (
            <button
              key={tool.mode}
              type="button"
              title={tool.min && count < tool.min ? `${tool.label} (select at least ${tool.min})` : tool.label}
              disabled={tool.min !== undefined && count < tool.min}
              onClick={() => align(tool.mode)}
              className={cn('cursor-pointer rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground disabled:cursor-not-allowed disabled:opacity-30 disabled:hover:bg-transparent [&_svg]:size-4')}
            >
              {tool.icon}
            </button>
          ))}
        </div>
      ))}
      <div className="flex items-center gap-0.5 border-l pl-1">
        <button
          type="button"
          title={categories > 1 ? 'Only cards of the same type can be grouped: the selected cards are of different types' : `Group: box the selected cards of one type together, so they can be tidied, moved and collapsed as one (${MOD}G). Connections and output are unaffected`}
          disabled={categories !== 1}
          onClick={group}
          className="flex cursor-pointer items-center gap-1 rounded-md px-2 py-1.5 text-xs text-muted-foreground transition-colors hover:bg-accent hover:text-foreground disabled:cursor-not-allowed disabled:opacity-30 disabled:hover:bg-transparent [&_svg]:size-4"
        >
          <Group />Group
        </button>
        <button type="button" title={`Ungroup the selected nodes' group; the nodes are kept (${SHIFT_MOD}G)`} onClick={ungroup} className="cursor-pointer rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground [&_svg]:size-4">
          <Ungroup />
        </button>
      </div>
      <button type="button" title="Clear selection (Esc)" onClick={clear} className="ml-1 cursor-pointer rounded-md border-l p-1.5 pl-2 text-muted-foreground hover:text-foreground [&_svg]:size-3.5">
        <X />
      </button>
    </div>
  );
}
