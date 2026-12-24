import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { endpoints, errorMessage } from '../../lib/api';
import type { Project } from '../../lib/types';
import { btnDanger, btnPrimary, btnSecondary, ConfirmButton, useMounted } from '../shared';

export function DangerZone({ project: p, onSaved }: { project: Project; onSaved: (p: Project) => void }) {
  const navigate = useNavigate();
  const mounted = useMounted();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try { await fn(); }
    catch (e) { setError(errorMessage(e)); }
    finally { setBusy(false); }
  };
  const update = (fn: (id: string) => Promise<Project>) => run(async () => onSaved(await fn(p.id)));
  const destroy = (fn: (id: string) => Promise<unknown>) => run(async () => { await fn(p.id); if (mounted.current) navigate('/projects'); });

  return (
    <section className="rounded-md border border-red-600/40 bg-card p-5" aria-label="Danger zone">
      <h2 className="font-semibold">Danger zone</h2>
      <p className="mb-4 mt-1 text-sm text-muted-foreground">These actions affect whether your site is reachable.</p>
      <div className="flex flex-wrap gap-2">
        {p.status === 'active' && (
          <button type="button" disabled={busy} className={btnSecondary} onClick={() => update(endpoints.pauseProject)}>Pause</button>
        )}
        {p.status === 'paused' && (
          <button type="button" disabled={busy} className={btnPrimary} onClick={() => update(endpoints.resumeProject)}>Resume</button>
        )}
        {p.status === 'deleted' && (
          <>
            <button type="button" disabled={busy} className={btnPrimary} onClick={() => update(endpoints.restoreProject)}>Restore</button>
            <ConfirmButton key="permanent" label="Delete permanently" confirmLabel="Yes, permanently delete" className={btnDanger} disabled={busy}
              onConfirm={() => destroy(endpoints.deleteProjectPermanently)} />
          </>
        )}
        {p.status !== 'deleted' && p.status !== 'suspended' && !p.currentDeploymentId && (
          <ConfirmButton key="release" label="Delete & release subdomain" confirmLabel="Yes, delete & release" className={btnDanger} disabled={busy}
            onConfirm={() => destroy(endpoints.deleteProjectPermanently)} />
        )}
        {p.status !== 'deleted' && p.status !== 'suspended' && !!p.currentDeploymentId && (
          <ConfirmButton key="soft" label="Delete" confirmLabel="Yes, delete project" disabled={busy}
            onConfirm={() => destroy(endpoints.deleteProject)} />
        )}
      </div>
      {error && <p className="mt-3 text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
    </section>
  );
}
