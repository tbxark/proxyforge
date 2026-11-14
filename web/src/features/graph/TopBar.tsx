import { useReactFlow } from '@xyflow/react';
import { AlertTriangle, CheckCircle2, Redo2, Undo2, ChevronDown, Download, FileJson, FlaskConical, Grid3x3, Loader2, Plus, Rocket, SlidersHorizontal, Trash2, Upload } from 'lucide-react';
import { toast } from 'sonner';
import { AppHeader } from '@/shared/layout/AppHeader.tsx';
import type { InspectorTabDef } from '@/shared/layout/AppHeader.tsx';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from '@/shared/ui/dropdown-menu';
import type { Graph, NodeKind } from '@/features/graph/model/index.ts';
import { fetchSample, importGraph as parseImported } from '@/features/graph/api.ts';
import { downloadBlob, pickTextFile } from '@/shared/lib/files.ts';
import { toGraph, useGraphStore } from '@/features/graph/store/graph.ts';
import { redo, undo, useHistoryStore } from '@/features/graph/store/history.ts';
import { useUiStore } from '@/features/graph/store/ui.ts';
import type { InspectorTab } from '@/features/graph/store/ui.ts';
import { useResultStore } from '@/features/graph/store/result.ts';
import type { Backend, SyncState } from '@/features/graph/store/sync.ts';
import { ADD_GROUPS, NODE_META } from '@/features/graph/nodes/nodes.tsx';

const SYNC_LABEL: Record<SyncState, string> = {
  saved: 'Saved',
  saving: 'Saving…',
  conflict: 'File changed externally',
  invalid: 'Invalid file, saving paused',
  error: 'Save failed',
};

interface Props {
  /** A deploy / rollback job is running: the Deploy tab shows a spinner. */
  deployRunning: boolean;
  backend: Backend;
  sync: SyncState;
  onReplace: (graph: Graph) => void;
  onClear: () => void;
}

export function TopBar({ deployRunning, backend, sync, onReplace, onClear }: Props) {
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

  const exportGraph = () => {
    const { nodes, edges } = useGraphStore.getState();
    downloadBlob('proxy-graph.json', `${JSON.stringify(toGraph(nodes, edges), null, 2)}\n`, 'application/json');
  };
  const importGraph = async () => {
    const text = await pickTextFile();
    if (text === null) return;
    try {
      onReplace(await parseImported(text));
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
    <Badge variant={sync === 'saved' ? 'success' : sync === 'saving' ? 'default' : 'destructive'} title={backend.path}>
      {sync === 'saving' ? <Loader2 className="size-3 animate-spin" /> : sync === 'saved' ? <CheckCircle2 className="size-3" /> : <AlertTriangle className="size-3" />}
      {backend.path.split('/').slice(-2).join('/')} · {SYNC_LABEL[sync]}
    </Badge>
  ) : null;

  const actions = (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button size="sm"><Plus />Add node<ChevronDown className="opacity-70" /></Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-64">
          {ADD_GROUPS.map((group, index) => (
            <div key={group.title}>
              {index > 0 && <DropdownMenuSeparator />}
              <DropdownMenuLabel>{group.title}</DropdownMenuLabel>
              {group.kinds.map((kind) => {
                const meta = NODE_META[kind];
                return (
                  <DropdownMenuItem key={kind} onSelect={() => add(kind)}>
                    <meta.icon />
                    <span className="flex-1">{meta.label}</span>
                    <span className="text-[10px] text-muted-foreground">{meta.hint}</span>
                  </DropdownMenuItem>
                );
              })}
            </div>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>

      <div className="flex items-center">
        <Button variant="outline" size="icon-sm" title="Undo (⌘Z)" disabled={!canUndo} onClick={undo} className="rounded-r-none"><Undo2 /></Button>
        <Button variant="outline" size="icon-sm" title="Redo (⇧⌘Z)" disabled={!canRedo} onClick={redo} className="-ml-px rounded-l-none"><Redo2 /></Button>
      </div>
      <Button variant={snap ? 'secondary' : 'outline'} size="sm" title="Snap nodes to a 20px grid while dragging" onClick={() => setSnap(!snap)}><Grid3x3 />Snap to grid</Button>
    </>
  );

  const more = (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon-sm" title="More"><ChevronDown /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => void importGraph()}><Upload />Import JSON</DropdownMenuItem>
        <DropdownMenuItem onSelect={exportGraph}><Download />Export JSON</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => void fetchSample().then(onReplace, error => toast.error(`Failed to load sample: ${error instanceof Error ? error.message : String(error)}`))}><FlaskConical />Load sample</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          className="text-red-400"
          onSelect={() => {
            if (confirm('Clear the canvas? This overwrites the graph file on disk.')) onClear();
          }}
        >
          <Trash2 />Clear canvas
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );

  return (
    <AppHeader
      status={status}
      actions={actions}
      tabs={tabs}
      active={tab}
      onSelect={id => toggleTab(id as InspectorTab)}
      more={more}
    />
  );
}
