import { Link, useLocation } from 'react-router-dom';
import type { ProjectStatus } from '../../lib/types';

const base = 'mb-4 rounded-md px-3 py-2 text-sm ring-1 ring-inset';
const amber = `${base} bg-amber-500/10 text-amber-700 ring-amber-600/20 dark:text-amber-400`;

export function ProjectBanners({ status, notice }: { status: ProjectStatus; notice?: string }) {
  const { state } = useLocation();
  const settings = <Link to="?tab=settings" state={state} className="font-medium underline underline-offset-2">Settings</Link>;
  return (
    <>
      {notice && <p className={amber} role="status">{notice}</p>}
      {status === 'paused' && <p className={amber}>This project is paused — visitors see a paused page until you resume it in {settings}.</p>}
      {status === 'suspended' && <p className={`${base} bg-red-500/10 text-red-600 ring-red-600/20 dark:text-red-400`}>This project was suspended by an administrator.</p>}
      {status === 'deleted' && <p className={`${base} bg-muted text-muted-foreground ring-border`}>This project is deleted. Restore it in {settings} to bring the site back.</p>}
    </>
  );
}
