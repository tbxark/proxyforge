import { X } from 'lucide-react';
import type { ReactNode } from 'react';
import { Button } from '@/components/ui/button';

/**
 * The page's one side panel. It takes its own column beside the canvas (the canvas narrows to make room), so it never
 * covers another panel: switching tabs in the header replaces what is shown.
 */
export function Inspector({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  return (
    <aside className="flex min-h-0 w-[440px] max-w-[45%] shrink-0 flex-col border-l bg-background/95 backdrop-blur-xl">
      <div className="flex shrink-0 items-center justify-between border-b px-4 py-2.5">
        <h2 className="text-sm font-semibold">{title}</h2>
        <Button variant="ghost" size="icon-xs" title="Close" onClick={onClose}><X /></Button>
      </div>
      <div className="flex min-h-0 flex-1 flex-col">{children}</div>
    </aside>
  );
}
