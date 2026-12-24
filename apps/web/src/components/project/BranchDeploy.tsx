import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { endpoints, errorMessage } from '../../lib/api';
import type { Project } from '../../lib/types';
import { btnSecondary, cardCls, ErrorState, inputCls, labelCls, useAsync, useMounted } from '../shared';

export function BranchDeploy({ project: p, repoId }: { project: Project; repoId: string }) {
  const navigate = useNavigate();
  const mounted = useMounted();
  const branches = useAsync(() => endpoints.githubRepositoryBranches(repoId), [repoId]);
  const [picked, setPicked] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const names = branches.data?.branches ?? [];
  const branch = picked || (names.includes(p.productionBranch ?? '') ? p.productionBranch! : names[0] ?? '');
  const environment = branch === p.productionBranch ? 'production' : 'preview';

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const next = await endpoints.createDeployment(p.id, repoId, { environment, branch });
      if (mounted.current) navigate(`/deployments/${next.id}`);
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  };

  if (branches.error) return <ErrorState message={branches.error} onRetry={branches.reload} />;

  return (
    <form onSubmit={submit} className={cardCls} aria-label="Deploy branch">
      <div className="flex flex-wrap items-end gap-3">
        <div className="min-w-0 flex-1 basis-56">
          <label htmlFor="deploy-branch" className={labelCls}>Deploy branch</label>
          <select id="deploy-branch" className={`${inputCls} font-mono`} value={branch} disabled={branches.loading || !names.length}
            onChange={(e) => setPicked(e.target.value)}>
            {!names.length && <option value="">{branches.loading ? 'Loading branches…' : 'No branches found'}</option>}
            {names.map((name) => <option key={name} value={name}>{name}</option>)}
          </select>
        </div>
        <button type="submit" className={btnSecondary} disabled={!branch || busy}>
          {busy ? 'Deploying…' : `Create ${environment} deployment`}
        </button>
      </div>
      {error && <p className="mt-2 text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
    </form>
  );
}
