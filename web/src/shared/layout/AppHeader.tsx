import { Workflow } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import type { ReactNode } from 'react';
import { AppNav } from '@/shared/layout/AppNav.tsx';
import { cn } from '@/shared/lib/utils';

export interface InspectorTabDef {
  id: string;
  label: string;
  icon: LucideIcon;
  /** A count or a spinner next to the label. */
  badge?: ReactNode;
}

interface Props {
  /** The page's status, next to the navigation. */
  status?: ReactNode;
  /** The page's own actions. */
  actions?: ReactNode;
  tabs: InspectorTabDef[];
  /** The tab the inspector shows, or null while it is closed. */
  active: string | null;
  /** Picks a tab: the inspector switches to it, or closes when it is the one shown. */
  onSelect: (id: string) => void;
  /** Trailing menu. */
  more?: ReactNode;
}

/**
 * The top bar both pages share: logo and navigation, the page's status and actions, and the switch for the inspector
 * (the one side panel of the page, see Inspector).
 */
export function AppHeader({ status, actions, tabs, active, onSelect, more }: Props) {
  return (
    <header className="relative z-20 flex shrink-0 flex-wrap items-center gap-2 border-b bg-background/80 px-4 py-2 backdrop-blur-xl">
      <div className="flex items-center gap-2 pr-2">
        <div className="flex size-7 items-center justify-center rounded-lg bg-primary/15 text-primary"><Workflow className="size-4" /></div>
        <h1 className="text-sm font-semibold">Proxy Graph</h1>
      </div>
      <AppNav />
      {status}

      <div className="flex-1" />
      {actions}

      <nav aria-label="Inspector" className="flex items-center rounded-lg bg-muted p-0.5 text-muted-foreground">
        {tabs.map((tab) => {
          const on = tab.id === active;
          return (
            <button
              key={tab.id}
              type="button"
              aria-pressed={on}
              title={on ? `Close ${tab.label}` : tab.label}
              onClick={() => onSelect(tab.id)}
              className={cn('inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium whitespace-nowrap transition-all', on ? 'bg-background text-foreground shadow-sm' : 'hover:text-foreground')}
            >
              <tab.icon className="size-3.5" />{tab.label}{tab.badge}
            </button>
          );
        })}
      </nav>
      {more}
    </header>
  );
}
