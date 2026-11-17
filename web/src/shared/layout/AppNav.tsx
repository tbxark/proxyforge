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
    <nav aria-label="Pages" className={cn('flex items-center gap-1', className)}>
      {LINKS.map(link => (
        <NavLink
          key={link.to}
          to={link.to}
          end={link.end}
          className={({ isActive }) => cn('inline-flex items-center gap-1.5 border-b-2 px-1.5 py-1 text-xs font-medium whitespace-nowrap transition-colors', isActive ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground hover:border-border hover:text-foreground')}
        >
          <link.icon className="hidden size-3.5 sm:block" />{link.label}
        </NavLink>
      ))}
    </nav>
  );
}
