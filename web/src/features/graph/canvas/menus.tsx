import { PanelRight, BoxSelect, Copy, Eye, EyeOff, FolderMinus, FolderPlus, FolderTree, Grid3x3, Group, Maximize, MousePointerSquareDashed, Plus, Redo2, Rocket, Scissors, Shield, Trash2, Undo2, Ungroup, Unplug, Save } from 'lucide-react';
import { toast } from 'sonner';
import type { FrameData, NodeKind, ProxyData, ServerData, SubscriptionData } from '@/features/graph/model/index.ts';
import { writeFiles } from '@/features/graph/api.ts';
import { framesForNode, groupableCategories } from '@/features/graph/store/frames.ts';
import { layoutTargets, toGraph, useGraphStore } from '@/features/graph/store/graph.ts';
import { redo, undo, useHistoryStore } from '@/features/graph/store/history.ts';
import { useUiStore } from '@/features/graph/store/ui.ts';
import { ADD_GROUPS, NODE_META } from '@/features/graph/nodes/nodes.tsx';
import { MOD, SHIFT_MOD } from '@/shared/lib/shortcuts.ts';
import { ALIGN_GROUPS } from './alignTools.tsx';
import type { MenuItem, MenuState } from '@/shared/ui/context-menu.tsx';

export interface MenuContext {
  /** Where the click was, in canvas coordinates (for "add node here"). */
  flowPosition: { x: number; y: number };
  fitView: () => void;
}

async function writeNode(id: string): Promise<void> {
  try {
    const { nodes, edges } = useGraphStore.getState();
    const { written } = await writeFiles(toGraph(nodes, edges), [id]);
    toast.success(written.length === 0 ? 'No files to write' : `Wrote ${written.length} file${written.length === 1 ? '' : 's'}`, { description: written[0]?.path.replace(/\/[^/]*$/, '') });
  } catch (error) {
    toast.error(`Write failed: ${error instanceof Error ? error.message : String(error)}`);
  }
}

/** The layout tools as menu rows; they act on the selection (a selected frame stands for its members). */
function alignItems(count: number): MenuItem[] {
  const { align } = useGraphStore.getState();
  return ALIGN_GROUPS.flat().map(tool => ({ label: tool.label, icon: tool.icon, disabled: tool.min !== undefined && count < tool.min, onSelect: () => align(tool.mode) }));
}

function historyItems(): MenuItem[] {
  const { canUndo, canRedo } = useHistoryStore.getState();
  return [
    { label: 'Undo', icon: <Undo2 />, hint: `${MOD}Z`, disabled: !canUndo, onSelect: undo },
    { label: 'Redo', icon: <Redo2 />, hint: `${SHIFT_MOD}Z`, disabled: !canRedo, onSelect: redo },
  ];
}

/** Right-click on empty canvas. */
export function paneMenu(x: number, y: number, ctx: MenuContext): MenuState {
  const store = useGraphStore.getState();
  const add = ADD_GROUPS.flatMap(group => group.kinds).map((kind: NodeKind): MenuItem => {
    const meta = NODE_META[kind];
    return { label: meta.label, icon: <meta.icon />, hint: meta.hint.length > 12 ? undefined : meta.hint, onSelect: () => store.addNode(kind, ctx.flowPosition) };
  });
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

/** Right-click on a node, or on the selection when the node is part of it. */
export function nodeMenu(x: number, y: number, id: string): MenuState | undefined {
  const store = useGraphStore.getState();
  const node = store.nodes.find(n => n.id === id);
  if (!node) return undefined;
  const meta = NODE_META[node.type as NodeKind];
  const selected = store.nodes.filter(n => n.selected);
  const many = selected.length > 1;
  const targets = layoutTargets(store.nodes).length;
  const data = node.data as Record<string, unknown>;
  const name = (data.name as string | undefined) || (data.title as string | undefined) || (data.group as string | undefined) || '';
  const isFrame = node.type === 'frame';

  const specific: MenuItem[] = [];
  if (!many) specific.push({ label: 'Edit details', icon: <PanelRight />, onSelect: () => { store.selectOnly(id); useUiStore.getState().showTab('node'); } });
  if (node.type === 'server') {
    const server = data as unknown as ServerData;
    specific.push({ label: server.enabled ? 'Disable this server' : 'Enable this server', icon: server.enabled ? <EyeOff /> : <Eye />, onSelect: () => store.updateData(id, { enabled: !server.enabled }) });
    if (server.ssh.trim() && server.generate && server.enabled) {
      specific.push(
        { label: 'Deploy this server…', icon: <Rocket />, onSelect: () => useUiStore.getState().openDeploy([server.name]) },
        { label: 'Sync firewall…', icon: <Shield />, onSelect: () => useUiStore.getState().openDeploy([server.name], 'firewall') },
      );
    }
    if (server.dir.trim()) specific.push({ label: 'Write config file', icon: <Save />, onSelect: () => void writeNode(id) });
  }
  if (node.type === 'proxy') {
    const proxy = data as unknown as ProxyData;
    if (proxy.dir?.trim() && (proxy.formats?.length ?? 0) > 0) {
      specific.push({ label: 'Write proxy file', icon: <Save />, onSelect: () => void writeNode(id) });
    }
  }
  if (node.type === 'subscription' && (data as unknown as SubscriptionData).dir.trim()) specific.push({ label: 'Write subscription file', icon: <Save />, onSelect: () => void writeNode(id) });
  if (isFrame) {
    const frame = data as unknown as FrameData;
    specific.push(
      { label: frame.collapsed ? 'Expand group' : 'Collapse group', icon: <FolderTree />, onSelect: () => store.toggleFrame(id) },
    );
  }

  const selection: MenuItem[] = [];
  if (targets >= 2) {
    selection.push(
      { label: isFrame && !many ? 'Tidy members' : 'Align & arrange', icon: <MousePointerSquareDashed />, children: alignItems(targets) },
    );
  }
  const frames = selected.filter(n => n.type === 'frame');
  const categories = groupableCategories(store.nodes, new Set(selected.map(n => n.id))).size;
  if (categories > 0) selection.push({ label: frames.length === 1 ? 'Add to group' : 'Group selected nodes', icon: <Group />, hint: `${MOD}G`, disabled: categories > 1, onSelect: store.group });
  if (isFrame || selected.some(n => n.parentId)) selection.push({ label: 'Ungroup', icon: <Ungroup />, hint: `${SHIFT_MOD}G`, onSelect: store.ungroup });
  const members = selected.filter(n => n.parentId);
  if (!isFrame && members.length > 0) selection.push({ label: many ? 'Remove selected from group' : 'Remove from group', icon: <FolderMinus />, onSelect: () => members.forEach(n => store.removeFromFrame(n.id)) });
  const groupTargets = !isFrame && frames.length === 0 ? framesForNode(store.nodes, node) : [];
  if (groupTargets.length > 0) {
    selection.push({
      label: node.parentId ? 'Move to group' : 'Add to group',
      icon: <FolderPlus />,
      children: groupTargets.map(frame => ({ label: (frame.data as unknown as FrameData).title || 'Group', icon: <FolderTree />, onSelect: () => store.addToFrame(frame.id) })),
    });
  }

  return {
    x,
    y,
    title: many ? `${selected.length} selected` : `${meta?.label ?? node.type}${name ? ` · ${name}` : ''}`,
    sections: [
      specific,
      selection,
      [
        ...(!isFrame && !many ? [{ label: 'Duplicate node', icon: <Copy />, onSelect: () => store.duplicateNode(id) }] : []),
        { label: 'Select same kind', icon: <BoxSelect />, onSelect: () => store.selectKind(node.type as string) },
        ...(!isFrame && !many ? [{ label: 'Disconnect all connections', icon: <Unplug />, onSelect: () => store.disconnect(id) }] : []),
      ],
      [{ label: many ? `Delete selected (${selected.length})` : isFrame ? 'Ungroup and delete frame' : 'Delete node', icon: <Trash2 />, danger: true, hint: many || isFrame ? undefined : 'Delete', onSelect: many ? store.deleteSelected : () => store.removeNode(id) }],
    ],
  };
}

/** Right-click on a wire. */
export function edgeMenu(x: number, y: number, id: string): MenuState {
  return { x, y, title: 'Connection', sections: [[{ label: 'Delete connection', icon: <Scissors />, danger: true, hint: 'Delete', onSelect: () => useGraphStore.getState().removeEdge(id) }]] };
}
