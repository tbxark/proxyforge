import { MousePointerClick } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';
import type { NodeProps } from '@xyflow/react';
import type { ComponentType } from 'react';
import { InDrawer } from '@/features/graph/nodes/NodeShell.tsx';
import { NODE_TYPES } from '@/features/graph/nodes/nodes.tsx';
import { Field } from '@/shared/ui/fields.tsx';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import type { FrameData } from '@/features/graph/model/index.ts';
import { useGraphStore } from '@/features/graph/store/graph.ts';

function FrameForm({ id, data }: { id: string; data: FrameData }) {
  const updateData = useGraphStore(s => s.updateData);
  const toggle = useGraphStore(s => s.toggleFrame);
  return (
    <div className="flex flex-col gap-3.5">
      <Field label="Frame title">
        <Input value={data.title} placeholder="Frame title" onChange={e => updateData(id, { title: e.target.value })} />
      </Field>
      <label className="flex cursor-pointer items-center justify-between gap-2 text-xs">
        <span className="text-muted-foreground">Collapse member details</span>
        <Switch checked={data.collapsed} onCheckedChange={() => toggle(id)} />
      </label>
    </div>
  );
}

/**
 * The details of the selected node, in the inspector. It renders the node's own component in "panel" mode (see
 * InDrawer), so the fields are exactly the ones on the card, only roomier and always in reach.
 */
export function NodePanel() {
  const selected = useGraphStore(useShallow(s => s.nodes.filter(n => n.selected)));
  const node = selected.length === 1 ? selected[0] : undefined;
  const Body = node ? (NODE_TYPES[node.type as keyof typeof NODE_TYPES] as ComponentType<NodeProps> | undefined) : undefined;

  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-4">
      {node && node.type === 'frame' && <FrameForm id={node.id} data={node.data as unknown as FrameData} />}
      {node && node.type !== 'frame' && Body && (
        <InDrawer.Provider value>
          {/* keyed by node, so a draft in one text field never leaks into the next node */}
          <Body key={node.id} {...({ id: node.id, data: node.data, selected: true } as unknown as NodeProps)} />
        </InDrawer.Provider>
      )}
      {!node && (
        <div className="flex h-full min-h-40 flex-col items-center justify-center gap-2 text-center text-xs text-muted-foreground">
          <MousePointerClick className="size-6 opacity-60" />
          {selected.length > 1 ? `${selected.length} selected; select a single node to edit` : 'Click a node on the canvas to edit its details here'}
        </div>
      )}
    </div>
  );
}
