import { FileCog, Workflow } from 'lucide-react';
import { NavLink } from 'react-router';
import { cn } from '@/shared/lib/utils';

const LINKS = [
  { to: '/', label: 'Proxy nodes', icon: Workflow, end: true },
  { to: '/configs', label: 'Configs', icon: FileCog, end: false },
];

/** Switches between the two pages: the proxy graph and the config canvas. */
export function AppNav({ className }: { className?: string }) {
  return (
    <nav className={cn('flex items-center rounded-lg bg-muted p-0.5 text-muted-foreground', className)}>
      {LINKS.map(link => (
        <NavLink
          key={link.to}
          to={link.to}
          end={link.end}
          className={({ isActive }) => cn('inline-flex items-center gap-1.5 rounded-md px-3 py-1 text-xs font-medium whitespace-nowrap transition-all', isActive ? 'bg-background text-foreground shadow-sm' : 'hover:text-foreground')}
        >
          <link.icon className="size-3.5" />{link.label}
        </NavLink>
      ))}
    </nav>
  );
}
