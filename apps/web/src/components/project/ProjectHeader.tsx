import { useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { ExternalLink } from 'lucide-react';
import { endpoints, errorMessage } from '../../lib/api';
import type { Project } from '../../lib/types';
import { btnPrimary, btnSecondary, ProjectChip, useMounted } from '../shared';

export function ProjectHeader({ project: p }: { project: Project }) {
  const navigate = useNavigate();
  const mounted = useMounted();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const live = p.status === 'active' && !!p.currentDeploymentId && !!p.productionUrl;

  const redeploy = async (repoId: string) => {
    setBusy(true);
    setError(null);
    try {
      const next = await endpoints.createDeployment(p.id, repoId);
      if (mounted.current) navigate(`/deployments/${next.id}`);
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  };

  return (
    <>
      <Link to="/projects" className="text-sm text-muted-foreground underline-offset-2 hover:underline">← Projects</Link>
      <div className="mb-6 mt-2 flex flex-wrap items-center justify-between gap-4">
        <div className="flex min-w-0 flex-wrap items-center gap-3">
          <h1 className="break-all text-2xl font-semibold tracking-tight">{p.name}</h1>
          <ProjectChip status={p.status} />
        </div>
        <div className="flex flex-wrap gap-2">
          {p.githubRepoId && p.status === 'active' && (
            <button type="button" disabled={busy} className={btnSecondary} onClick={() => redeploy(p.githubRepoId!)}>
              {busy ? 'Redeploying…' : 'Redeploy'}
            </button>
          )}
          {live && (
            <a href={p.productionUrl} target="_blank" rel="noreferrer" className={btnPrimary}>
              Visit <ExternalLink className="h-3.5 w-3.5" aria-hidden />
            </a>
          )}
        </div>
      </div>
      {error && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
    </>
  );
}
