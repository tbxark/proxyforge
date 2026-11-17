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
  /** The page's document menu, next to the mark: import, export, help and wiping the document. */
  menu?: ReactNode;
}

/**
 * The top bar both pages share, in two zones: left is where you are (mark, page menu, page navigation, file status) and
 * right is what you can do there (page actions, then the one panel switch). On a phone the zones stack into three short
 * rows instead of one tall wrap, and the panel switch turns into an icon strip so it never leaves the viewport.
 */
export function AppHeader({ status, actions, tabs, active, onSelect, menu }: Props) {
  return (
    <header className="relative z-20 flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-b bg-background/80 px-3 py-2 backdrop-blur-xl sm:px-4">
      <div className="flex min-w-0 items-center gap-2">
        <div className="flex size-7 shrink-0 items-center justify-center rounded-lg bg-primary/15 text-primary"><Workflow className="size-4" /></div>
        <h1 className="sr-only text-sm font-semibold sm:not-sr-only">Proxy Graph</h1>
      </div>
      {menu}
      <AppNav />
      <div className="min-w-0">{status}</div>

      {/* Page tools and the panel switch travel together as one right-hand cluster, so they never split across rows. */}
      <div className="order-3 flex w-full flex-wrap items-center gap-x-3 gap-y-2 sm:order-none sm:ml-auto sm:w-auto">
        <div className="flex items-center gap-1.5">
          {actions}
        </div>

        <div className="flex w-full items-center gap-2 sm:w-auto lg:border-l lg:border-border lg:pl-3">
          <span className="hidden text-[11px] font-medium tracking-wide text-muted-foreground uppercase xl:inline">Panel</span>
          <nav aria-label="Inspector" className="flex items-center rounded-lg bg-muted p-0.5 text-muted-foreground">
            {tabs.map((tab) => {
              const on = tab.id === active;
              return (
                <button
                  key={tab.id}
                  type="button"
                  aria-pressed={on}
                  aria-label={tab.label}
                  title={on ? `Close ${tab.label}` : tab.label}
                  onClick={() => onSelect(tab.id)}
                  className={cn('inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2 py-1.5 text-xs font-medium whitespace-nowrap transition-[color,background-color,box-shadow,transform] duration-150 ease-out active:scale-[0.98] xl:px-2.5 xl:py-1', on ? 'bg-background text-foreground shadow-sm' : 'hover:text-foreground')}
                >
                  <tab.icon className="size-3.5" />
                  <span className="hidden xl:inline">{tab.label}</span>
                  {tab.badge}
                </button>
              );
            })}
          </nav>
        </div>
      </div>
    </header>
  );
}
