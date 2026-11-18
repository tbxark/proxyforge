import { Background, BackgroundVariant, Controls, MiniMap, ReactFlow, SelectionMode, getNodesBounds, useReactFlow } from '@xyflow/react';
import { useCallback, useEffect, useState } from 'react';
import { lookOf } from '@/features/graph/nodes/categories.ts';
import { NODE_TYPES } from '@/features/graph/nodes/nodes.tsx';
import type { NodeKind } from '@/features/graph/model/index.ts';
import { useGraphStore } from '@/features/graph/store/graph.ts';
import { motionMs } from '@/shared/lib/motion';
import { useUiStore } from '@/features/graph/store/ui.ts';
import { ContextMenu } from '@/shared/ui/context-menu.tsx';
import type { MenuState } from '@/shared/ui/context-menu.tsx';
import { edgeMenu, nodeMenu, paneMenu } from './menus.tsx';

export function GraphCanvas({ loadId, active = true }: { loadId: number; active?: boolean }) {
  const { nodes, edges, onNodesChange, onEdgesChange, onConnect, isValidConnection, snap, beforeDelete } = useGraphStore();
  const { setViewport, getNodes, screenToFlowPosition, fitView } = useReactFlow();
  const [menu, setMenu] = useState<MenuState | null>(null);
  const closeMenu = useCallback(() => setMenu(null), []);

  // Frame the graph after a whole graph was loaded (file, import, example); not on every edit. A large graph is
  // anchored at its top-left at a readable zoom instead of being shrunk until nothing can be read.
  useEffect(() => {
    const timer = setTimeout(() => {
      const all = getNodes();
      if (all.length === 0) return;
      const bounds = getNodesBounds(all);
      const width = window.innerWidth - 60;
      const height = window.innerHeight - 140;
      const zoom = Math.min(1, Math.max(0.5, Math.min(width / bounds.width, height / bounds.height)));
      void setViewport({ x: 30 - bounds.x * zoom, y: 30 - bounds.y * zoom, zoom }, { duration: motionMs(300) });
    }, 80);
    return () => clearTimeout(timer);
  }, [loadId, getNodes, setViewport]);

  // Shift+F10 (or the Menu key) opens the same node menu from the keyboard, at the selected node.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!active) return; // the hidden page must not answer
      if (!(event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10'))) return;
      const target = event.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return;
      const selected = useGraphStore.getState().nodes.filter(n => n.selected);
      const first = selected[0];
      if (!first) return;
      event.preventDefault();
      const node = document.querySelector<HTMLElement>(`.react-flow__node[data-id="${CSS.escape(first.id)}"]`);
      const box = node?.getBoundingClientRect();
      setMenu(nodeMenu(box ? box.left + 24 : 24, box ? box.top + 24 : 24, first.id) ?? null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [active]);

  return (
    <>
    <ReactFlow
      nodes={nodes}
      edges={edges}
      nodeTypes={NODE_TYPES}
      onNodesChange={onNodesChange}
      onEdgesChange={onEdgesChange}
      onConnect={onConnect}
      isValidConnection={isValidConnection}
      deleteKeyCode={['Backspace', 'Delete']}
      onBeforeDelete={beforeDelete}
      onPaneContextMenu={(event) => {
        event.preventDefault();
        const e = event as MouseEvent;
        setMenu(paneMenu(e.clientX, e.clientY, { flowPosition: screenToFlowPosition({ x: e.clientX, y: e.clientY }), fitView: () => void fitView({ duration: motionMs(300) }) }));
      }}
      onNodeDoubleClick={(event) => {
        if (!(event.target as HTMLElement).closest('input, textarea, button, select, [role=combobox]')) useUiStore.getState().showTab('node'); // not while editing a field
      }}
      onNodeContextMenu={(event, node) => {
        event.preventDefault();
        if (!node.selected) useGraphStore.getState().selectOnly(node.id); // right-clicking a node outside the selection acts on that node alone
        setMenu(nodeMenu(event.clientX, event.clientY, node.id) ?? null);
      }}
      onSelectionContextMenu={(event, selected) => {
        event.preventDefault();
        setMenu(selected[0] ? nodeMenu(event.clientX, event.clientY, selected[0].id) ?? null : null);
      }}
      onEdgeContextMenu={(event, edge) => {
        event.preventDefault();
        setMenu(edgeMenu(event.clientX, event.clientY, edge.id));
      }}
      // Left-drag on the background draws a selection box; Shift/Cmd/Ctrl-click adds to it. The canvas pans with
      // two-finger scroll, the middle button, or Space + drag (the right button opens the context menu).
      selectionOnDrag
      selectionMode={SelectionMode.Partial}
      multiSelectionKeyCode={['Shift', 'Meta', 'Control']}
      panOnDrag={[1]}
      panOnScroll
      panActivationKeyCode="Space"
      snapToGrid={snap}
      snapGrid={[20, 20]}
      minZoom={0.1}
      maxZoom={1.6}
      proOptions={{ hideAttribution: true }}
      colorMode="dark"
      className="size-full"
      connectionLineStyle={{ stroke: '#71717a', strokeWidth: 2 }}
    >
      <Background variant={BackgroundVariant.Dots} gap={snap ? 20 : 24} size={snap ? 1.5 : 1} color="#52525b" className={snap ? 'opacity-60' : 'opacity-30'} />
      <Controls showInteractive={false} position="bottom-left" />
      <MiniMap pannable zoomable position="bottom-right" nodeColor={n => (n.type && n.type in NODE_TYPES ? lookOf(n.type as NodeKind).minimap : '#71717a')} maskColor="rgba(0,0,0,0.6)" />
    </ReactFlow>
    {menu && <ContextMenu menu={menu} onClose={closeMenu} />}
    </>
  );
}
