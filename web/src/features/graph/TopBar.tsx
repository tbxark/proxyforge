import { useState } from 'react';
import { useReactFlow } from '@xyflow/react';
import { AlertTriangle, CheckCircle2, Ellipsis, Redo2, Undo2, ChevronDown, Download, FileJson, Grid3x3, Loader2, Plus, Rocket, SlidersHorizontal, Trash2, Upload } from 'lucide-react';
import { toast } from 'sonner';
import { AppHeader } from '@/shared/layout/AppHeader.tsx';
import type { InspectorTabDef } from '@/shared/layout/AppHeader.tsx';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { ConfirmDialog } from '@/shared/ui/confirm-dialog.tsx';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from '@/shared/ui/dropdown-menu';
import type { Graph, NodeKind } from '@/features/graph/model/index.ts';
import { importGraph as parseImported } from '@/features/graph/api.ts';
import { exportDocument, pickDocument } from '@/shared/lib/files.ts';
import { MOD, SHIFT_KEY, SHIFT_MOD } from '@/shared/lib/shortcuts.ts';
import { toGraph, useGraphStore } from '@/features/graph/store/graph.ts';
import { redo, undo, useHistoryStore } from '@/features/graph/store/history.ts';
import { useUiStore } from '@/features/graph/store/ui.ts';
import type { InspectorTab } from '@/features/graph/store/ui.ts';
import { useResultStore } from '@/features/graph/store/result.ts';
import type { Backend, SyncState } from '@/features/graph/store/sync.ts';
import { ADD_GROUPS, NODE_META } from '@/features/graph/nodes/nodes.tsx';
import { lookOf } from '@/features/graph/nodes/categories.ts';
import { cn } from '@/shared/lib/utils';

const SYNC_LABEL: Record<SyncState, string> = {
  saved: 'Saved',
  saving: 'Saving…',
  conflict: 'File changed externally',
  invalid: 'Invalid file, saving paused',
  error: 'Save failed',
};

/** The canvas gestures and keys, listed in the More menu rather than drawn over the canvas. */
const SHORTCUTS: Array<[keys: string, action: string]> = [
  ['Drag', 'Box-select'],
  [`${SHIFT_KEY} / ${MOD} click`, 'Multi-select'],
  [`${MOD}A`, 'Select all'],
  [`${MOD}G / ${SHIFT_MOD}G`, 'Group / ungroup'],
  [`${MOD}Z / ${SHIFT_MOD}Z`, 'Undo / redo'],
  [`${MOD}S`, 'Save now'],
  ['Space / middle drag', 'Pan'],
  [`${SHIFT_KEY}F10`, 'Menu for selected node'],
  ['Esc', 'Clear selection'],
];

interface Props {
  /** A deploy / rollback job is running: the Deploy tab shows a spinner. */
  deployRunning: boolean;
  backend: Backend;
  sync: SyncState;
  onReplace: (graph: Graph) => void;
  onClear: () => void;
}

export function TopBar({ deployRunning, backend, sync, onReplace, onClear }: Props) {
  const [confirmClear, setConfirmClear] = useState(false);
  const canUndo = useHistoryStore(s => s.canUndo);
  const canRedo = useHistoryStore(s => s.canRedo);
  const { screenToFlowPosition } = useReactFlow();
  const addNode = useGraphStore(s => s.addNode);
  const snap = useGraphStore(s => s.snap);
  const setSnap = useGraphStore(s => s.setSnap);
  const tab = useUiStore(s => s.tab);
  const toggleTab = useUiStore(s => s.toggleTab);
  const issues = useResultStore(s => s.result.issues);
  const fileCount = useResultStore(s => s.result.files.length);
  const errors = issues.filter(i => i.level === 'error').length;

  const add = (kind: NodeKind) => {
    const count = useGraphStore.getState().nodes.length % 6;
    const position = screenToFlowPosition({ x: window.innerWidth / 2 - 150 + count * 24, y: window.innerHeight / 2 - 160 + count * 24 });
    addNode(kind, position);
  };

  const exportGraph = (format: 'json' | 'yaml') => {
    const { nodes, edges } = useGraphStore.getState();
    void exportDocument('proxy-graph', toGraph(nodes, edges), format);
  };
  const importGraph = async () => {
    const file = await pickDocument();
    if (file === null) return;
    try {
      onReplace(await parseImported(file));
      toast.success('Imported');
    } catch (error) {
      toast.error(`Import failed: ${error instanceof Error ? error.message : String(error)}`);
    }
  };

  const tabs: InspectorTabDef[] = [
    { id: 'node', label: 'Node', icon: SlidersHorizontal },
    { id: 'files', label: 'Output', icon: FileJson, badge: fileCount > 0 ? <Badge variant="secondary">{fileCount}</Badge> : undefined },
    { id: 'deploy', label: 'Deploy', icon: Rocket, badge: deployRunning ? <Loader2 className="size-3 animate-spin text-sky-400" /> : undefined },
    {
      id: 'issues',
      label: 'Issues',
      icon: AlertTriangle,
      badge: issues.length > 0 ? <Badge variant={errors > 0 ? 'destructive' : 'warning'}>{issues.length}</Badge> : undefined,
    },
  ];

  const status = backend.kind === 'file' ? (
    <Badge variant={sync === 'saved' ? 'success' : sync === 'saving' ? 'secondary' : 'destructive'} title={`${backend.path} · ${SYNC_LABEL[sync]}`}>
      {sync === 'saving' ? <Loader2 className="size-3 animate-spin" /> : sync === 'saved' ? <CheckCircle2 className="size-3" /> : <AlertTriangle className="size-3" />}
      <span className="hidden max-w-[18rem] truncate xl:inline-block xl:align-middle">{backend.path.split('/').slice(-2).join('/')} · </span>
      {SYNC_LABEL[sync]}
    </Badge>
  ) : null;

  const actions = (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button size="sm"><Plus />Add node<ChevronDown className="opacity-70" /></Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-72">
          {ADD_GROUPS.map((group, index) => (
            <div key={group.title}>
              {index > 0 && <DropdownMenuSeparator />}
              <DropdownMenuLabel>{group.title}</DropdownMenuLabel>
              {group.kinds.map((kind) => {
                const meta = NODE_META[kind];
                return (
                  <DropdownMenuItem key={kind} onSelect={() => add(kind)} className="py-2">
                    <span className={cn('flex size-7 shrink-0 items-center justify-center rounded-lg border border-border [&_svg]:text-current!', lookOf(kind).accent)}>
                      <meta.icon />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block whitespace-nowrap text-xs font-medium text-foreground">{meta.label}</span>
                      <span className="block text-[11px] leading-snug text-muted-foreground">{meta.hint}</span>
                    </span>
                  </DropdownMenuItem>
                );
              })}
            </div>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>

      <div className="flex items-center gap-0.5 rounded-lg border bg-background p-0.5 shadow-xs">
        <Button variant="ghost" size="icon-xs" title={`Undo (${MOD}Z)`} aria-label="Undo" disabled={!canUndo} onClick={undo}><Undo2 /></Button>
        <Button variant="ghost" size="icon-xs" title={`Redo (${SHIFT_MOD}Z)`} aria-label="Redo" disabled={!canRedo} onClick={redo}><Redo2 /></Button>
        <span className="mx-0.5 h-4 w-px bg-border" aria-hidden />
        <Button
          variant="ghost"
          size="icon-xs"
          title={snap ? 'Snap to a 20px grid: on' : 'Snap nodes to a 20px grid while dragging'}
          aria-label="Snap to grid"
          aria-pressed={snap}
          onClick={() => setSnap(!snap)}
          className={snap ? 'bg-accent text-primary hover:text-primary' : 'text-muted-foreground'}
        >
          <Grid3x3 />
        </Button>
      </div>
    </>
  );

  const menu = (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon-sm" title="More actions" aria-label="More actions"><Ellipsis /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-64">
        <DropdownMenuItem onSelect={() => void importGraph()}><Upload />Import JSON or YAML</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => exportGraph('json')}><Download />Export JSON</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => exportGraph('yaml')}><Download />Export YAML</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuLabel>Canvas shortcuts</DropdownMenuLabel>
        {SHORTCUTS.map(([keys, action]) => (
          <div key={keys} className="flex items-center justify-between gap-4 px-2 py-1 text-xs text-muted-foreground">
            <span>{action}</span>
            <kbd className="font-mono text-[11px] text-foreground/80">{keys}</kbd>
          </div>
        ))}
        <DropdownMenuSeparator />
        <DropdownMenuItem className="text-red-400" onSelect={() => setConfirmClear(true)}>
          <Trash2 />Clear canvas
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );

  return (
    <>
      <AppHeader
        status={status}
        actions={actions}
        tabs={tabs}
        active={tab}
        onSelect={id => toggleTab(id as InspectorTab)}
        menu={menu}
      />
      <ConfirmDialog
        open={confirmClear}
        onOpenChange={setConfirmClear}
        title="Clear proxy canvas?"
        description="This removes every node and wire and overwrites the graph file on disk."
        confirmLabel="Clear canvas"
        danger
        onConfirm={onClear}
      />
    </>
  );
}
