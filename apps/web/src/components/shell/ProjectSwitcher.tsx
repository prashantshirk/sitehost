import { useNavigate } from 'react-router-dom';
import { Check, ChevronsUpDown } from 'lucide-react';
import type { Project } from '../../lib/types';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger,
} from '../ui/dropdown-menu';

export function ProjectSwitcher({ projects, currentId, onOpen }: { projects: Project[]; currentId: string; onOpen: () => void }) {
  const navigate = useNavigate();
  const current = projects.find((p) => p.id === currentId);
  if (!current) return null;
  return (
    <nav aria-label="Breadcrumb" className="flex min-w-0 items-center gap-1 sm:gap-2">
      <span className="text-muted-foreground/50" aria-hidden>/</span>
      <DropdownMenu onOpenChange={(open) => { if (open) onOpen(); }}>
        <DropdownMenuTrigger asChild>
          <button type="button" aria-label={`Switch project, current: ${current.name}`}
            className="flex min-w-0 items-center gap-1 rounded-md px-1.5 py-1.5 text-sm font-medium hover:bg-accent">
            <span className="max-w-40 truncate">{current.name}</span>
            <ChevronsUpDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="max-h-72 w-60 overflow-y-auto">
          <DropdownMenuLabel>Projects</DropdownMenuLabel>
          {projects.filter((p) => p.status !== 'deleted').map((p) => (
            <DropdownMenuItem key={p.id} aria-current={p.id === currentId ? 'page' : undefined}
              onSelect={() => navigate(`/projects/${p.id}`)}>
              <span className="min-w-0 flex-1 truncate">{p.name}</span>
              {p.id === currentId && <Check aria-hidden />}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </nav>
  );
}
