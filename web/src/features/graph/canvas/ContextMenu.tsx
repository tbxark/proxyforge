import { ChevronRight } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { cn } from '@/shared/lib/utils';

export interface MenuItem {
  label: string;
  icon?: ReactNode;
  /** Shown on the right, e.g. a shortcut. */
  hint?: string;
  danger?: boolean;
  disabled?: boolean;
  /** A checkmark-style state, e.g. "snap to grid" is on. */
  checked?: boolean;
  onSelect?: () => void;
  /** A submenu; opens on hover. */
  children?: MenuItem[];
}

/** Sections are separated by lines; empty sections are dropped. */
export type MenuSections = MenuItem[][];

export interface MenuState {
  x: number;
  y: number;
  title?: string;
  sections: MenuSections;
}

function Items({ sections, close, depth }: { sections: MenuSections; close: () => void; depth: number }) {
  return (
    <>
      {sections.filter(section => section.length > 0).map((section, index) => (
        <div key={index} className={cn(index > 0 && 'mt-1 border-t pt-1')}>
          {section.map(item => <Row key={item.label} item={item} close={close} depth={depth} />)}
        </div>
      ))}
    </>
  );
}

function Row({ item, close, depth }: { item: MenuItem; close: () => void; depth: number }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const [flip, setFlip] = useState(false);
  // A submenu opens to the right, or to the left when there is no room.
  useLayoutEffect(() => {
    if (open && ref.current) setFlip(ref.current.getBoundingClientRect().right + 220 > window.innerWidth);
  }, [open]);
  const hasChildren = !!item.children?.length;
  return (
    <div ref={ref} className="relative" onMouseEnter={() => hasChildren && setOpen(true)} onMouseLeave={() => setOpen(false)}>
      <button
        type="button"
        role="menuitem"
        disabled={item.disabled}
        onClick={() => {
          if (hasChildren) return setOpen(o => !o);
          item.onSelect?.();
          close();
        }}
        className={cn(
          'flex w-full cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition-colors hover:bg-accent disabled:cursor-not-allowed disabled:opacity-40 disabled:hover:bg-transparent [&_svg]:size-3.5 [&_svg]:shrink-0',
          item.danger && 'text-red-400 hover:bg-red-500/10',
        )}
      >
        <span className="flex size-3.5 items-center justify-center text-muted-foreground">{item.checked ? '✓' : item.icon}</span>
        <span className="flex-1 whitespace-nowrap">{item.label}</span>
        {item.hint && <span className="pl-4 text-[11px] text-muted-foreground">{item.hint}</span>}
        {hasChildren && <ChevronRight className="text-muted-foreground" />}
      </button>
      {hasChildren && open && (
        <div className={cn('absolute top-0 z-10 min-w-40 rounded-lg border bg-popover p-1 shadow-xl', flip ? 'right-full mr-0.5' : 'left-full ml-0.5')} role="menu" data-depth={depth + 1}>
          <Items sections={[item.children!]} close={close} depth={depth + 1} />
        </div>
      )}
    </div>
  );
}

/** A right-click menu at the pointer. It closes on any click elsewhere, Escape, scrolling and losing focus. */
export function ContextMenu({ menu, onClose }: { menu: MenuState; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState({ x: menu.x, y: menu.y });

  // Keep the menu inside the window.
  useLayoutEffect(() => {
    const box = ref.current?.getBoundingClientRect();
    if (!box) return;
    setPlace({ x: Math.max(4, Math.min(menu.x, window.innerWidth - box.width - 4)), y: Math.max(4, Math.min(menu.y, window.innerHeight - box.height - 4)) });
  }, [menu]);

  useEffect(() => {
    const outside = (event: Event) => {
      if (!ref.current?.contains(event.target as Node)) onClose();
    };
    const key = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    window.addEventListener('pointerdown', outside, true);
    window.addEventListener('contextmenu', outside, true);
    window.addEventListener('wheel', onClose, { passive: true });
    window.addEventListener('keydown', key);
    window.addEventListener('blur', onClose);
    return () => {
      window.removeEventListener('pointerdown', outside, true);
      window.removeEventListener('contextmenu', outside, true);
      window.removeEventListener('wheel', onClose);
      window.removeEventListener('keydown', key);
      window.removeEventListener('blur', onClose);
    };
  }, [onClose]);

  return (
    <div ref={ref} role="menu" className="fixed z-50 min-w-48 rounded-xl border bg-popover/95 p-1 shadow-2xl backdrop-blur-xl" style={{ left: place.x, top: place.y }} onContextMenu={event => event.preventDefault()}>
      {menu.title && <div className="px-2.5 py-1 text-[11px] font-medium text-muted-foreground">{menu.title}</div>}
      <Items sections={menu.sections} close={onClose} depth={0} />
    </div>
  );
}
