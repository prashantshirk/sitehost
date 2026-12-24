import { useEffect, useId, useState, type KeyboardEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Bell, ExternalLink, Folder, KeyRound, LayoutDashboard, LogOut, Plus, Rocket, Search, Settings, Shield, SunMoon,
  type LucideIcon,
} from 'lucide-react';
import { endpoints } from '../../lib/api';
import { useAuth } from '../../lib/auth';
import { useTheme } from '../../lib/theme';
import { useAsync } from '../shared';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '../ui/dialog';

interface Item { id: string; group: 'Projects' | 'Pages' | 'Actions'; label: string; icon: LucideIcon; run: () => void; }

const GROUPS = ['Projects', 'Pages', 'Actions'] as const;

function Palette({ close }: { close: () => void }) {
  const navigate = useNavigate();
  const { user, signOut } = useAuth();
  const { toggle } = useTheme();
  const projects = useAsync(() => endpoints.projects());
  const [query, setQuery] = useState('');
  const [activeId, setActiveId] = useState<string | null>(null);
  const baseId = useId();
  const listId = `${baseId}-list`;

  const q = query.trim().toLowerCase();
  const matches = (text: string) => text.toLowerCase().includes(q);
  const go = (to: string) => () => { navigate(to); };

  const projectItems = (projects.data ?? [])
    .filter((p) => p.status !== 'deleted' && (matches(p.name) || matches(p.slug)))
    .slice(0, q ? undefined : 5)
    .flatMap((p): Item[] => {
      const base = `/projects/${p.id}`;
      const main: Item = { id: p.id, group: 'Projects', label: p.name, icon: Folder, run: go(base) };
      if (!q || !matches(p.name)) return [main];
      const sub = (key: string, label: string, icon: LucideIcon, run: () => void): Item =>
        ({ id: `${p.id}-${key}`, group: 'Projects', label: `${p.name} / ${label}`, icon, run });
      return [
        main,
        sub('deployments', 'Deployments', Rocket, go(`${base}?tab=deployments`)),
        sub('env', 'Environment variables', KeyRound, go(`${base}?tab=env`)),
        sub('settings', 'Settings', Settings, go(`${base}?tab=settings`)),
        ...(p.productionUrl
          ? [sub('visit', 'Visit site', ExternalLink, () => { window.open(p.productionUrl, '_blank', 'noopener,noreferrer'); })]
          : []),
      ];
    });

  const page = (label: string, to: string, icon: LucideIcon): Item => ({ id: `page-${to}`, group: 'Pages', label, icon, run: go(to) });
  const action = (label: string, icon: LucideIcon, run: () => void): Item => ({ id: `action-${label}`, group: 'Actions', label, icon, run });
  const staticItems = [
    page('Overview', '/', LayoutDashboard),
    page('Projects', '/projects', Folder),
    page('Deployments', '/deployments', Rocket),
    page('Notifications', '/notifications', Bell),
    page('Settings', '/account', Settings),
    ...(user?.role === 'admin' ? [page('Admin', '/admin', Shield)] : []),
    action('New project', Plus, go('/projects/new')),
    action('Toggle theme', SunMoon, toggle),
    action('Log out', LogOut, () => { void signOut().then(() => navigate('/login')); }),
  ].filter((i) => matches(i.label));

  const items = [...projectItems, ...staticItems];
  const activeIndex = Math.max(0, items.findIndex((i) => i.id === activeId));
  const active = items[activeIndex];
  const optionId = (item: Item) => `${baseId}-${item.id.replace(/\s+/g, '-')}`;
  const activeOptionId = active ? optionId(active) : undefined;

  useEffect(() => {
    if (activeOptionId) document.getElementById(activeOptionId)?.scrollIntoView?.({ block: 'nearest' });
  }, [activeOptionId]);

  const select = (item: Item) => { close(); item.run(); };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing || !items.length) return;
    const last = items.length - 1;
    const next = {
      ArrowDown: activeIndex === last ? 0 : activeIndex + 1,
      ArrowUp: activeIndex === 0 ? last : activeIndex - 1,
      Home: 0,
      End: last,
    }[e.key];
    if (next !== undefined) { e.preventDefault(); setActiveId(items[next].id); }
    else if (e.key === 'Enter' && active) { e.preventDefault(); select(active); }
  };

  return (
    <>
      <div className="flex items-center gap-2 border-b py-1 pl-4 pr-12">
        <Search className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden />
        <input value={query} onChange={(e) => { setQuery(e.target.value); setActiveId(null); }} onKeyDown={onKeyDown}
          role="combobox" aria-expanded={items.length > 0} aria-controls={listId} aria-autocomplete="list"
          aria-activedescendant={activeOptionId} aria-label="Search" placeholder="Search projects, pages and actions…"
          className="h-11 min-w-0 flex-1 bg-transparent text-sm outline-none focus-visible:outline-none placeholder:text-muted-foreground" />
      </div>
      <div className="max-h-[min(60vh,24rem)] overflow-auto p-1.5">
        <div role="listbox" id={listId} aria-label="Results">
          {GROUPS.map((group) => {
            const groupItems = items.filter((i) => i.group === group);
            if (!groupItems.length) return null;
            return (
              <div key={group} role="group" aria-labelledby={`${baseId}-${group}`}>
                <div id={`${baseId}-${group}`} className="px-2.5 pb-1 pt-2 text-xs font-medium text-muted-foreground">{group}</div>
                {groupItems.map((item) => (
                  <button key={item.id} id={optionId(item)} type="button" role="option" tabIndex={-1}
                    aria-selected={item === active} onClick={() => select(item)} onMouseMove={() => setActiveId(item.id)}
                    className="flex w-full items-center gap-2.5 rounded-sm px-2.5 py-2 text-left text-sm aria-selected:bg-accent">
                    <item.icon className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden />
                    <span className="truncate">{item.label}</span>
                  </button>
                ))}
              </div>
            );
          })}
        </div>
        {projects.loading && !projects.data && <p className="px-2.5 py-2 text-xs text-muted-foreground" role="status">Loading projects…</p>}
        {!items.length && !projects.loading && <p className="px-2.5 py-6 text-center text-sm text-muted-foreground">No results.</p>}
        {projects.error && <p className="px-2.5 py-2 text-xs text-muted-foreground" role="status">Projects could not be loaded.</p>}
      </div>
    </>
  );
}

export function CommandMenu({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="top-[12%] w-[calc(100%-2rem)] max-w-lg translate-y-0 gap-0 p-0">
        <DialogHeader className="sr-only">
          <DialogTitle>Command menu</DialogTitle>
          <DialogDescription>Search projects, pages and actions</DialogDescription>
        </DialogHeader>
        <Palette close={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}
