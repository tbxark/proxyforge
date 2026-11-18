import { useEffect, useMemo, useRef } from 'react';
import { toast } from 'sonner';
import { Loader2, Workflow } from 'lucide-react';
import { DeployPanel } from '@/features/deploy/DeployPanel.tsx';
import { useJobStore } from '@/features/deploy/store.ts';
import { fetchSample } from '@/features/graph/api.ts';
import { AlignToolbar } from '@/features/graph/canvas/AlignToolbar.tsx';
import { GraphCanvas } from '@/features/graph/canvas/GraphCanvas.tsx';
import { FilesPanel, IssuesPanel } from '@/features/graph/panels/OutputPanel.tsx';
import { NodePanel } from '@/features/graph/panels/NodePanel.tsx';
import { redo, undo } from '@/features/graph/store/history.ts';
import { toGraph, useGraphStore } from '@/features/graph/store/graph.ts';
import { useResultStore } from '@/features/graph/store/result.ts';
import { useSync } from '@/features/graph/store/sync.ts';
import { useUiStore } from '@/features/graph/store/ui.ts';
import type { InspectorTab } from '@/features/graph/store/ui.ts';
import { TopBar } from '@/features/graph/TopBar.tsx';
import { Inspector } from '@/shared/layout/Inspector.tsx';
import { Button } from '@/shared/ui/button';

/** Recompile only when something that affects the output changes, not while dragging nodes around. */
function useCompileOnChange() {
  const nodes = useGraphStore(s => s.nodes);
  const edges = useGraphStore(s => s.edges);
  const update = useResultStore(s => s.update);
  const key = useMemo(() => JSON.stringify([nodes.map(n => [n.id, n.type, n.data]), edges.map(e => [e.source, e.sourceHandle, e.target, e.targetHandle])]), [nodes, edges]);
  const firstRun = useRef(true);
  useEffect(() => {
    const run = () => {
      const state = useGraphStore.getState();
      update(toGraph(state.nodes, state.edges));
    };
    if (firstRun.current) {
      firstRun.current = false;
      run();
      return;
    }
    const timer = setTimeout(run, 150);
    return () => clearTimeout(timer);
  }, [key, update]);
}

/** Cmd/Ctrl+A selects every node, Cmd/Ctrl+G groups the selection (with Shift: ungroups), Cmd/Ctrl+S saves now, Cmd/Ctrl+Z undoes (with Shift, or Y: redoes), Escape clears the selection. Ignored while typing, where the text field's own undo applies. */
function useSelectionShortcuts(save: () => void, active: boolean) {
  const latest = useRef({ save, active });
  latest.current = { save, active };
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      // The canvas stays mounted behind the other pages; its shortcuts must not act on what cannot be seen.
      if (!latest.current.active) return;
      // Cmd/Ctrl+S is the app's own save (the browser's "save page" must never open), also while typing in a field.
      if ((event.metaKey || event.ctrlKey) && !event.shiftKey && event.key.toLowerCase() === 's') {
        event.preventDefault();
        latest.current.save();
        return;
      }
      const target = event.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return;
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'a') {
        event.preventDefault();
        useGraphStore.getState().selectAll();
      } else if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'z') {
        event.preventDefault();
        if (event.shiftKey) redo();
        else undo();
      } else if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'y') {
        event.preventDefault();
        redo();
      } else if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'g') {
        event.preventDefault();
        if (event.shiftKey) useGraphStore.getState().ungroup();
        else useGraphStore.getState().group();
      } else if (event.key === 'Escape') {
        if (document.querySelector('[role="menu"]')) return; // the open menu closes itself; do not also drop the selection
        useGraphStore.getState().clearSelection();
      }
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, []);
}

const INSPECTOR_TITLE: Record<InspectorTab, string> = { node: 'Node details', files: 'Output', issues: 'Issues', deploy: 'Deploy' };

export function GraphPage({ active = true }: { active?: boolean }) {
  const sync = useSync();
  useSelectionShortcuts(() => void sync.saveNow(), active);
  // After a page reload, pick a running (or the latest) deployment back up so its progress is not lost.
  useEffect(() => {
    if (sync.backend.kind === 'file') void useJobStore.getState().restore();
  }, [sync.backend.kind]);
  const jobRunning = useJobStore(s => s.running);
  const tab = useUiStore(s => s.tab);
  const close = useUiStore(s => s.close);
  const empty = useGraphStore(s => s.nodes.length === 0);
  useCompileOnChange();

  if (sync.backend.kind === 'loading') {
    return <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground"><Loader2 className="size-4 animate-spin" />Loading graph…</div>;
  }
  if (sync.backend.kind === 'offline') {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-2 text-center text-sm">
        <p className="font-medium">Cannot connect to the proxygen backend</p>
        <p className="max-w-md text-xs leading-relaxed text-muted-foreground">
          Config, generation and deploy are handled by the Go backend. Run <code className="text-foreground">make dev</code> (development) or <code className="text-foreground">proxygen serve</code> (production); this page reconnects automatically.
        </p>
      </div>
    );
  }

  const canDeploy = sync.sync === 'saved';
  const deployReason = sync.sync === 'saving' ? 'Saving the graph file. You can deploy once the save finishes.' : 'The graph file has a problem (conflict, invalid, or failed save). Resolve the banner at the top first.';

  // The header and the inspector are real columns, so the canvas narrows to make room and nothing is drawn over it.
  return (
    <div className="flex h-full w-full flex-col overflow-hidden">
      <TopBar deployRunning={jobRunning} backend={sync.backend} sync={sync.sync} onReplace={sync.replaceGraph} onClear={sync.clear} />

      <div className="relative flex min-h-0 flex-1">
        <div className="relative min-w-0 flex-1">
          <div className="absolute inset-0">
            <GraphCanvas loadId={sync.loadId} active={active} />
          </div>

          {sync.backend.kind === 'file' && sync.sync === 'conflict' && (
            <div className="absolute inset-x-0 top-0 z-20 flex flex-wrap items-center gap-2 border-b border-amber-500/30 bg-amber-500/10 px-4 py-2 text-xs backdrop-blur animate-in fade-in-0 slide-in-from-top-1 duration-150 ease-out">
              The graph file changed on disk, and the canvas has unsaved edits.
              <Button size="xs" variant="outline" onClick={() => void sync.reloadFromDisk().then(() => toast.success('Loaded disk version'))}>Load disk version (discard canvas edits)</Button>
              <Button size="xs" variant="outline" onClick={() => void sync.overwrite()}>Overwrite with canvas version</Button>
            </div>
          )}
          {sync.backend.kind === 'file' && sync.sync === 'invalid' && (
            <div className="absolute inset-x-0 top-0 z-20 flex flex-wrap items-center gap-2 border-b border-red-500/30 bg-red-500/10 px-4 py-2 text-xs backdrop-blur animate-in fade-in-0 slide-in-from-top-1 duration-150 ease-out">
              The graph file on disk cannot be parsed. Saving is paused to avoid overwriting it: {sync.detail}
              <Button size="xs" variant="outline" onClick={() => void sync.reloadFromDisk()}>Reload</Button>
              <Button size="xs" variant="outline" onClick={() => void sync.overwrite()}>Overwrite with canvas data</Button>
            </div>
          )}
          {sync.sync === 'error' && <div className="absolute inset-x-0 top-0 z-20 border-b border-red-500/30 bg-red-500/10 px-4 py-2 text-xs animate-in fade-in-0 slide-in-from-top-1 duration-150 ease-out">Save failed: {sync.detail}</div>}

          {empty && (
            <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
              <div className="pointer-events-auto flex max-w-sm flex-col items-center gap-3 rounded-2xl border bg-card/90 p-8 text-center shadow-2xl backdrop-blur animate-in fade-in-0 zoom-in-95 duration-200 ease-out">
                <div className="flex size-10 items-center justify-center rounded-xl bg-primary/15 text-primary"><Workflow className="size-5" /></div>
                <h2 className="text-sm font-semibold">Get started</h2>
                <p className="text-xs leading-relaxed text-muted-foreground">
                  Load the sample to explore, or use “Add node” to connect a proxy to a server and the server to a subscription. Open Output to preview the generated files.
                </p>
                <p className="text-xs leading-relaxed text-muted-foreground">Replace sample addresses and passwords before use. For deployment, configure an SSH alias and preview the changes first.</p>
                <Button size="sm" onClick={() => void fetchSample().then(sync.replaceGraph, error => toast.error(`Failed to load sample: ${error instanceof Error ? error.message : String(error)}`))}>Load sample</Button>
              </div>
            </div>
          )}

          <AlignToolbar />
        </div>

        {tab && (
          <Inspector title={INSPECTOR_TITLE[tab]} onClose={close}>
            {tab === 'node' && <NodePanel />}
            {tab === 'files' && <FilesPanel />}
            {tab === 'issues' && <IssuesPanel />}
            {tab === 'deploy' && <DeployPanel canDeploy={canDeploy} reason={deployReason} />}
          </Inspector>
        )}
      </div>
    </div>
  );
}
