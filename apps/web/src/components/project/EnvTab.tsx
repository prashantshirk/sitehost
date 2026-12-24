import { useState } from 'react';
import { endpoints, errorMessage } from '../../lib/api';
import { formatDate } from '../../lib/format';
import type { Project } from '../../lib/types';
import { btnDanger, ConfirmButton, ErrorState, Spinner, useAsync } from '../shared';
import { toast } from '../ui/sonner';
import { EnvForm } from './EnvForm';

export function EnvTab({ project: p, onRedeployed }: { project: Project; onRedeployed: () => void }) {
  const env = useAsync(() => endpoints.envVars(p.id), [p.id]);
  const [error, setError] = useState<string | null>(null);

  const apply = async (message: string) => {
    setError(null);
    env.reload();
    if (p.githubRepoId && p.status === 'active') {
      try {
        await endpoints.createDeployment(p.id, p.githubRepoId);
        onRedeployed();
        toast(`${message} — redeploying your site`);
        return;
      } catch (e) {
        setError(errorMessage(e));
      }
    }
    toast(p.githubRepoId ? `${message} — redeploy from Deployments to apply` : `${message} — upload your ZIP again to apply`);
  };

  const remove = async (key: string) => {
    setError(null);
    try {
      await endpoints.deleteEnvVar(p.id, key);
      await apply('Environment variable removed');
    } catch (e) { setError(errorMessage(e)); }
  };

  return (
    <section className="rounded-md border bg-card" aria-label="Environment variables">
      <div className="p-5">
        <h2 className="font-semibold">Environment variables</h2>
        <p className="mt-1 text-sm text-muted-foreground">Values are stored encrypted and only ever shown masked. Setting an existing key replaces its value.</p>
        <p className="mt-3 rounded-md bg-amber-500/10 px-3 py-2 text-sm text-amber-700 ring-1 ring-inset ring-amber-600/20 dark:text-amber-400">
          Values are bundled into your public site at build time, so anyone can read them. Do not store secrets here.
        </p>
        {error && <p className="mt-3 text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
      </div>
      <EnvForm projectId={p.id} onSaved={(count) => apply(count === 1 ? 'Environment variable saved' : `${count} environment variables saved`)} />
      <div className="border-t px-5 py-2">
        {!env.data ? (env.error
          ? <div className="py-3"><ErrorState message={env.error} onRetry={env.reload} /></div>
          : <Spinner label="Loading variables…" />)
          : env.data.length ? (
            <ul className="divide-y divide-border">
              {env.data.map((v) => (
                <li key={v.key} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-3">
                  <span className="break-all font-mono text-sm font-medium">{v.key}</span>
                  <span className="font-mono text-sm text-muted-foreground">{v.masked}</span>
                  <span className="text-xs text-muted-foreground">Updated {formatDate(v.updatedAt)}</span>
                  <span className="ml-auto">
                    <ConfirmButton label="Remove" confirmLabel="Yes, remove" className={btnDanger} onConfirm={() => remove(v.key)} />
                  </span>
                </li>
              ))}
            </ul>
          ) : <p className="py-3 text-sm text-muted-foreground">No environment variables set.</p>}
      </div>
    </section>
  );
}
