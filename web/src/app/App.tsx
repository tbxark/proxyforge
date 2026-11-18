import { ReactFlowProvider } from '@xyflow/react';
import { Toaster } from 'sonner';
import { HashRouter, Route, Routes, useLocation } from 'react-router';
import { ConfigsPage } from '@/features/configs/ConfigsPage.tsx';
import { useConfigsSync } from '@/features/configs/store.ts';
import { GraphPage } from './GraphPage.tsx';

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
          <GraphPage active={onCanvas} />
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
      <Toaster theme="dark" position="bottom-center" />
    </HashRouter>
  );
}
