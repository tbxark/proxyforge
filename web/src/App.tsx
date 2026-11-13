import { ReactFlowProvider } from '@xyflow/react';
import { useEffect, useMemo, useRef } from 'react';
import { HashRouter, Route, Routes, useLocation } from 'react-router';
import { Toaster, toast } from 'sonner';
import { Workflow } from 'lucide-react';
import { AlignToolbar } from '@/components/canvas/AlignToolbar.tsx';
import { GraphCanvas } from '@/components/canvas/GraphCanvas.tsx';
import { DeployPanel } from '@/components/DeployPanel.tsx';
import { FilesPanel, IssuesPanel } from '@/components/OutputPanel.tsx';
import { Inspector } from '@/components/Inspector.tsx';
import { NodePanel } from '@/components/NodePanel.tsx';
import { TopBar } from '@/components/TopBar.tsx';
import { Button } from '@/components/ui/button';
import { ConfigsPage } from '@/pages/ConfigsPage.tsx';
import { useConfigsSync } from '@/store/configs.ts';
import { fetchSample } from '@/storage/api.ts';
import { toGraph, useGraphStore } from '@/store/graph.ts';
import { useResultStore } from '@/store/result.ts';
import { useJobStore } from '@/store/job.ts';
import { redo, undo } from '@/store/history.ts';
import { useSync } from '@/store/sync.ts';
import { useUiStore } from '@/store/ui.ts';
import type { InspectorTab } from '@/store/ui.ts';

/** Recompile only when something that affects the output changes, not while dragging nodes around. */
function useCompileOnChange() {
  const nodes = useGraphStore(s => s.nodes);
  const edges = useGraphStore(s => s.edges);
  const update = useResultStore(s => s.update);
  const key = useMemo(() => JSON.stringify([nodes.map(n => [n.id, n.type, n.data]), edges.map(e => [e.source, e.sourceHandle, e.target, e.targetHandle])]), [nodes, edges]);
  useEffect(() => {
    update(toGraph(nodes, edges));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, update]);
}

/** Cmd/Ctrl+A selects every node, Cmd/Ctrl+G groups the selection (with Shift: ungroups), Cmd/Ctrl+S saves now, Cmd/Ctrl+Z undoes (with Shift, or Y: redoes), Escape clears the selection. Ignored while typing, where the text field's own undo applies. */
function useSelectionShortcuts(save: () => void) {
  const latest = useRef(save);
  latest.current = save;
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      // The canvas stays mounted behind the other pages; its shortcuts must not act on what cannot be seen.
      if (!/^#\/?$/.test(window.location.hash)) return;
      // Cmd/Ctrl+S is the app's own save (the browser's "save page" must never open), also while typing in a field.
      if ((event.metaKey || event.ctrlKey) && !event.shiftKey && event.key.toLowerCase() === 's') {
        event.preventDefault();
        latest.current();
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
        useGraphStore.getState().clearSelection();
      }
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, []);
}

const INSPECTOR_TITLE: Record<InspectorTab, string> = { node: 'Node details', files: 'Output', issues: 'Issues', deploy: 'Deploy' };

function Shell() {
  const sync = useSync();
  useSelectionShortcuts(() => void sync.saveNow());
  // After a page reload, pick a running (or the latest) deployment back up so its progress is not lost.
  useEffect(() => {
    if (sync.backend.kind === 'file') void useJobStore.getState().restore();
  }, [sync.backend.kind]);
  const tab = useUiStore(s => s.tab);
  const close = useUiStore(s => s.close);
  const empty = useGraphStore(s => s.nodes.length === 0);
  useCompileOnChange();

  if (sync.backend.kind === 'loading') {
    return <div className="flex h-full items-center justify-center text-sm text-muted-foreground">Loading…</div>;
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
      <TopBar backend={sync.backend} sync={sync.sync} onReplace={sync.replaceGraph} onClear={sync.clear} />

      <div className="relative flex min-h-0 flex-1">
        <div className="relative min-w-0 flex-1">
          <div className="absolute inset-0">
            <GraphCanvas loadId={sync.loadId} />
          </div>

          {sync.backend.kind === 'file' && sync.sync === 'conflict' && (
            <div className="absolute inset-x-0 top-0 z-20 flex flex-wrap items-center gap-2 border-b border-amber-500/30 bg-amber-500/10 px-4 py-2 text-xs backdrop-blur">
              The graph file changed on disk, and the canvas has unsaved edits.
              <Button size="xs" variant="outline" onClick={() => void sync.reloadFromDisk().then(() => toast.success('Loaded disk version'))}>Load disk version (discard canvas edits)</Button>
              <Button size="xs" variant="outline" onClick={() => void sync.overwrite()}>Overwrite with canvas version</Button>
            </div>
          )}
          {sync.backend.kind === 'file' && sync.sync === 'invalid' && (
            <div className="absolute inset-x-0 top-0 z-20 flex flex-wrap items-center gap-2 border-b border-red-500/30 bg-red-500/10 px-4 py-2 text-xs backdrop-blur">
              The graph file on disk cannot be parsed. Saving is paused to avoid overwriting it: {sync.detail}
              <Button size="xs" variant="outline" onClick={() => void sync.reloadFromDisk()}>Reload</Button>
              <Button size="xs" variant="outline" onClick={() => void sync.overwrite()}>Overwrite with canvas data</Button>
            </div>
          )}
          {sync.sync === 'error' && <div className="absolute inset-x-0 top-0 z-20 border-b border-red-500/30 bg-red-500/10 px-4 py-2 text-xs">Save failed: {sync.detail}</div>}

          {empty && (
            <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
              <div className="pointer-events-auto flex max-w-sm flex-col items-center gap-3 rounded-2xl border bg-card/90 p-8 text-center shadow-2xl backdrop-blur">
                <div className="flex size-10 items-center justify-center rounded-xl bg-primary/15 text-primary"><Workflow className="size-5" /></div>
                <h2 className="text-sm font-semibold">Canvas is empty</h2>
                <p className="text-xs leading-relaxed text-muted-foreground">
                  Start with “Add node”: proxy node → server → output. Connect a proxy to a server to deploy it, or to a subscription to publish it to clients.
                </p>
                <Button size="sm" onClick={() => void fetchSample().then(sync.replaceGraph, error => toast.error(`Failed to load sample: ${error instanceof Error ? error.message : String(error)}`))}>Load sample</Button>
              </div>
            </div>
          )}

          <AlignToolbar />
          <p className="pointer-events-none absolute bottom-3 left-1/2 z-10 -translate-x-1/2 rounded-full bg-background/70 px-3 py-1 text-[10px] text-muted-foreground backdrop-blur">
            Drag to box-select · Shift / ⌘ click to multi-select · ⌘A select all · ⌘G group · ⌘S save · ⌘Z undo · Right-click menu · Space or middle-drag to pan
          </p>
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
      <Toaster theme="dark" position="bottom-center" />
    </div>
  );
}

/**
 * The canvas stays mounted while another page is shown: it autosaves after a pause, and loads the file when it
 * mounts, so unmounting it could lose an edit that has not been written yet.
 */
function Pages() {
  const onCanvas = useLocation().pathname === '/';
  useConfigsSync();
  return (
    <>
      <div className={onCanvas ? 'contents' : 'hidden'}>
        <ReactFlowProvider>
          <Shell />
        </ReactFlowProvider>
      </div>
      <Routes>
        <Route path="/configs" element={<ConfigsPage />} />
        <Route path="*" element={null} />
      </Routes>
    </>
  );
}

export function App() {
  // A hash router: the UI is served from any base path (vite `base: './'`), so routes must not change the document URL.
  return (
    <HashRouter>
      <Pages />
    </HashRouter>
  );
}
