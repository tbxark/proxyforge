import { X } from 'lucide-react';
import type { ReactNode } from 'react';
import { Button } from '@/shared/ui/button';

/**
 * The page's one side panel. From `md` up it takes its own column beside the canvas (the canvas narrows to make room),
 * so it never covers another panel: switching tabs in the header replaces what is shown. Below `md` there is no room
 * for a column, so it becomes the whole working area under the header, and closing it returns to the canvas.
 */
export function Inspector({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  return (
    <aside className="absolute inset-0 z-30 flex min-h-0 flex-col border-l bg-background/95 backdrop-blur-xl md:static md:z-auto md:w-[440px] md:max-w-[45%] md:shrink-0">
      <div className="flex shrink-0 items-center justify-between border-b px-4 py-2.5">
        <h2 className="text-sm font-semibold">{title}</h2>
        <Button variant="ghost" size="icon-xs" title="Close" onClick={onClose}><X /></Button>
      </div>
      {/* Keyed by title: opening the panel or switching tabs fades the new body in, so a swap never reads as a flicker. */}
      <div key={title} className="flex min-h-0 flex-1 flex-col animate-in fade-in-0 duration-150">{children}</div>
    </aside>
  );
}
