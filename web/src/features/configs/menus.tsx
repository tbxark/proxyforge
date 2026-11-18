import { BoxSelect, Copy, FileCode2, Grid3x3, Maximize, Plus, Redo2, Scissors, Trash2, Undo2, Unplug } from 'lucide-react';
import type { ConfigNodeKind } from '@/features/configs/model.ts';
import { ADD_MENU } from '@/features/configs/ConfigNodes.tsx';
import { redoConfigs, undoConfigs, useConfigsHistoryStore } from '@/features/configs/history.ts';
import { useConfigsStore } from '@/features/configs/store.ts';
import { MOD, SHIFT_MOD } from '@/shared/lib/shortcuts.ts';
import type { MenuItem, MenuState } from '@/shared/ui/context-menu.tsx';

export interface ConfigsMenuContext {
  /** Where the click was, in canvas coordinates (for "Add node here"). */
  flowPosition: { x: number; y: number };
  fitView: () => void;
}

function historyItems(): MenuItem[] {
  const { canUndo, canRedo } = useConfigsHistoryStore.getState();
  return [
    { label: 'Undo', icon: <Undo2 />, hint: `${MOD}Z`, disabled: !canUndo, onSelect: undoConfigs },
    { label: 'Redo', icon: <Redo2 />, hint: `${SHIFT_MOD}Z`, disabled: !canRedo, onSelect: redoConfigs },
  ];
}

/** Right-click on empty configs canvas. */
export function configsPaneMenu(x: number, y: number, ctx: ConfigsMenuContext): MenuState {
  const store = useConfigsStore.getState();
  const add: MenuItem[] = ADD_MENU.map(item => ({
    label: item.label,
    icon: <item.icon />,
    onSelect: () => store.addNode(item.kind, ctx.flowPosition),
  }));
  return {
    x,
    y,
    sections: [
      [{ label: 'Add node here', icon: <Plus />, children: add }],
      historyItems(),
      [
        { label: 'Select all', icon: <BoxSelect />, hint: `${MOD}A`, onSelect: store.selectAll },
        { label: 'Fit view', icon: <Maximize />, onSelect: ctx.fitView },
        { label: 'Snap to grid', icon: <Grid3x3 />, checked: store.snap, onSelect: () => store.setSnap(!store.snap) },
      ],
    ],
  };
}

/** Right-click on a configs node, or on the selection when the node is part of it. */
export function configsNodeMenu(x: number, y: number, id: string): MenuState | undefined {
  const store = useConfigsStore.getState();
  const node = store.nodes.find(n => n.id === id);
  if (!node || !node.type) return undefined;
  const meta = ADD_MENU.find(item => item.kind === node.type);
  const selected = store.nodes.filter(n => n.selected);
  const many = selected.length > 1;
  const data = node.data as Record<string, unknown>;
  const name = (data.name as string | undefined) ?? '';

  const specific: MenuItem[] = [];
  if (!many && node.type === 'config') {
    specific.push({
      label: 'Edit template',
      icon: <FileCode2 />,
      onSelect: () => {
        const current = useConfigsStore.getState();
        const template = (data as { template?: string }).template;
        if (template && current.templates.some(t => t.name === template)) current.editTemplate(template);
        else current.newTemplateFor(id);
      },
    });
  }

  return {
    x,
    y,
    title: many ? `${selected.length} selected` : `${meta?.label ?? node.type}${name ? ` · ${name}` : ''}`,
    sections: [
      specific,
      [
        ...(!many ? [{ label: 'Duplicate node', icon: <Copy />, onSelect: () => store.duplicateNode(id) }] : []),
        { label: 'Select same kind', icon: <BoxSelect />, onSelect: () => store.selectKind(node.type as ConfigNodeKind) },
        ...(!many ? [{ label: 'Disconnect all connections', icon: <Unplug />, onSelect: () => store.disconnectNode(id) }] : []),
      ],
      [{
        label: many ? `Delete selected (${selected.length})` : 'Delete node',
        icon: <Trash2 />,
        danger: true,
        hint: many ? undefined : 'Delete',
        onSelect: many ? store.deleteSelected : () => store.removeNode(id),
      }],
    ],
  };
}

/** Right-click on a configs wire. */
export function configsEdgeMenu(x: number, y: number, id: string): MenuState {
  return {
    x,
    y,
    title: 'Connection',
    sections: [[{ label: 'Delete connection', icon: <Scissors />, danger: true, hint: 'Delete', onSelect: () => useConfigsStore.getState().removeEdge(id) }]],
  };
}
