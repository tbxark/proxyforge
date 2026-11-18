import { create } from 'zustand';

/** What the graph page's inspector can show. */
export type InspectorTab = 'node' | 'files' | 'issues' | 'deploy';

/** A deployment someone asked for (e.g. from a server node) that the deploy panel should show for confirmation. */
export interface DeployRequest {
  kind: 'deploy' | 'rollback' | 'firewall';
  servers: string[];
  /** Changes on every request, so asking twice for the same thing still shows it. */
  id: number;
}

interface UiState {
  /**
   * The graph page's one inspector: the tab it shows, or null when closed. There is only one panel, so opening a tab
   * replaces the one that was open instead of stacking over it.
   */
  tab: InspectorTab | null;
  request?: DeployRequest;
  /** Shows the tab, or closes the panel when that tab is the one already shown. */
  toggleTab: (tab: InspectorTab) => void;
  showTab: (tab: InspectorTab) => void;
  close: () => void;
  /** Show the deploy tab; with servers, ask to deploy exactly those (the panel still asks for confirmation). */
  openDeploy: (servers?: string[], kind?: DeployRequest['kind']) => void;
  consumeRequest: () => void;
}

let counter = 0;

export const useUiStore = create<UiState>(set => ({
  tab: null,
  toggleTab: tab => set(s => ({ tab: s.tab === tab ? null : tab })),
  showTab: tab => set({ tab }),
  close: () => set({ tab: null }),
  openDeploy: (servers, kind = 'deploy') => set({ tab: 'deploy', request: servers?.length ? { kind, servers, id: ++counter } : undefined }),
  consumeRequest: () => set({ request: undefined }),
}));
