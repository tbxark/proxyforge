import { CATEGORY_OF } from '@/features/graph/model/index.ts';
import type { Category, NodeKind } from '@/features/graph/model/index.ts';

/** How a category looks. Class names are written out in full so Tailwind can see them. */
export interface CategoryLook {
  /** Icon chip in a card header. */
  accent: string;
  /** Card header background. */
  head: string;
  /** Frame outline and fill. */
  box: string;
  /** Mini-map. */
  minimap: string;
}

export const CATEGORY_LOOK: Record<Category, CategoryLook> = {
  proxy: { accent: 'bg-sky-500/15 text-sky-300', head: 'bg-sky-500/10', box: 'border-sky-500/40 bg-sky-500/[0.06]', minimap: '#38bdf8' },
  server: { accent: 'bg-violet-500/15 text-violet-300', head: 'bg-violet-500/10', box: 'border-violet-500/40 bg-violet-500/[0.06]', minimap: '#a78bfa' },
  exit: { accent: 'bg-amber-500/15 text-amber-300', head: 'bg-amber-500/10', box: 'border-amber-500/40 bg-amber-500/[0.06]', minimap: '#fbbf24' },
  output: { accent: 'bg-emerald-500/15 text-emerald-300', head: 'bg-emerald-500/10', box: 'border-emerald-500/40 bg-emerald-500/[0.06]', minimap: '#34d399' },
};

/** A frame with no members, or members of mixed categories (an older file): neutral. */
export const NEUTRAL_LOOK: CategoryLook = { accent: 'bg-zinc-500/15 text-zinc-300', head: 'bg-white/5', box: 'border-zinc-500/40 bg-zinc-500/[0.06]', minimap: '#3f3f46' };

export function lookOf(kind: NodeKind): CategoryLook {
  return kind === 'frame' ? NEUTRAL_LOOK : CATEGORY_LOOK[CATEGORY_OF[kind]];
}
