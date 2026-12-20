import { useState, type FormEvent } from 'react';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { endpoints, errorMessage } from '../lib/api';
import { formatBytes, formatDate } from '../lib/format';
import type { Framework, PackageManager, Project } from '../lib/types';
import {
  btnDanger, btnPrimary, btnSecondary, cardCls, ConfirmButton, DeploymentRow, EmptyState,
  ErrorState, inputCls, labelCls, ProjectChip, Spinner, useAsync,
} from '../components/shared';
import { ZipUpload } from '../components/ZipUpload';
import { toast } from '../components/ui/sonner';

export default function ProjectDetail() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const notice = (location.state as { notice?: string } | null)?.notice;
  const [actionError, setActionError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const project = useAsync(() => endpoints.project(id), [id]);
  const deployments = useAsync(() => endpoints.projectDeployments(id), [id]);
  const env = useAsync(() => endpoints.envVars(id), [id]);
  const [envKey, setEnvKey] = useState('');
  const [envValue, setEnvValue] = useState('');

  if (project.loading) return <Spinner label="Loading project…" />;
  if (project.error || !project.data) return <ErrorState message={project.error ?? 'Project not found.'} onRetry={project.reload} />;
  const p: Project = project.data;

  const act = async (fn: () => Promise<Project>) => {
    setBusy(true); setActionError(null);
    try { project.setData(await fn()); }
    catch (e) { setActionError(errorMessage(e)); }
    finally { setBusy(false); }
  };

  const triggerEnvRedeploy = async (msgPrefix: string) => {
    env.reload();
    if (p.githubRepoId && p.status === 'active') {
      try {
        await endpoints.createDeployment(id, p.githubRepoId);
        deployments.reload();
        toast(`${msgPrefix} — redeploying your site`);
        return;
      } catch {
        // Fall through (e.g. a deployment is already in progress).
      }
    }
    toast(p.githubRepoId ? `${msgPrefix} — redeploy from Deployments to apply` : `${msgPrefix} — upload your ZIP again to apply`);
  };

  const addEnv = async (e: FormEvent) => {
    e.preventDefault();
    setActionError(null);
    try {
      await endpoints.putEnvVar(id, envKey.trim(), envValue);
      setEnvKey(''); setEnvValue('');
      await triggerEnvRedeploy('Environment variable saved');
    } catch (err) { setActionError(errorMessage(err)); }
  };

  return (
    <>
      <Link to="/projects" className="text-sm text-muted-foreground underline-offset-2 hover:underline">← Projects</Link>
      <div className="mb-6 mt-2 flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="text-2xl font-semibold tracking-tight">{p.name}</h1>
            <ProjectChip status={p.status} />
          </div>
          {p.productionUrl
            ? <a href={p.productionUrl} target="_blank" rel="noreferrer" className="mt-1 block truncate font-mono text-[13px] underline-offset-2 hover:underline">{p.productionUrl}</a>
            : <p className="mt-1 font-mono text-sm text-muted-foreground">{p.slug}</p>}
        </div>
        <div className="flex flex-wrap gap-2">
          {p.status === 'active' && (
            <button type="button" disabled={busy} className={btnSecondary} onClick={() => act(() => endpoints.pauseProject(id))}>Pause</button>
          )}
          {p.status === 'paused' && (
            <button type="button" disabled={busy} className={btnPrimary} onClick={() => act(() => endpoints.resumeProject(id))}>Resume</button>
          )}
          {p.status === 'deleted' && (
            <>
              <button type="button" disabled={busy} className={btnPrimary} onClick={() => act(() => endpoints.restoreProject(id))}>Restore</button>
              <ConfirmButton label="Delete permanently" confirmLabel="Yes, permanently delete" className={btnDanger} disabled={busy}
                onConfirm={async () => {
                  try { await endpoints.deleteProjectPermanently(id); navigate('/projects'); }
                  catch (e) { setActionError(errorMessage(e)); }
                }} />
            </>
          )}
          {p.status !== 'deleted' && !p.currentDeploymentId && (
            <ConfirmButton label="Delete & release subdomain" confirmLabel="Yes, delete & release" className={btnDanger} disabled={busy}
              onConfirm={async () => {
                try { await endpoints.deleteProjectPermanently(id); navigate('/projects'); }
                catch (e) { setActionError(errorMessage(e)); }
              }} />
          )}
          {p.status !== 'deleted' && !!p.currentDeploymentId && (
            <ConfirmButton label="Delete" confirmLabel="Yes, delete project" disabled={busy}
              onConfirm={async () => { await act(() => endpoints.deleteProject(id)); navigate('/projects'); }} />
          )}
        </div>
      </div>

      {notice && <p className="mb-4 rounded-md bg-amber-500/10 px-3 py-2 text-sm text-amber-700 dark:text-amber-400 ring-1 ring-inset ring-amber-600/20" role="status">{notice}</p>}
      {p.status === 'paused' && <p className="mb-4 rounded-md bg-amber-500/10 px-3 py-2 text-sm text-amber-700 dark:text-amber-400 ring-1 ring-inset ring-amber-600/20">This project is paused — visitors see a paused page until you resume it.</p>}
      {p.status === 'suspended' && <p className="mb-4 rounded-md bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400 ring-1 ring-inset ring-red-600/20">This project was suspended by an administrator.</p>}
      {p.status === 'deleted' && <p className="mb-4 rounded-md bg-muted px-3 py-2 text-sm text-muted-foreground ring-1 ring-inset ring-border">This project is deleted. Restore it to bring the site back.</p>}
      {actionError && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">{actionError}</p>}

      <div className="grid gap-4 lg:grid-cols-3">
        <section className={cardCls} aria-label="Project settings">
          <h2 className="font-semibold">Settings</h2>
          <dl className="mt-4 space-y-3 text-sm">
            {[
              ['Framework', p.framework],
              ['Root directory', p.rootDir],
              ['Package manager', p.packageManager],
              ['Node version', p.nodeVersion],
              ['SPA fallback', p.spaFallback ? 'On' : 'Off'],
              ['Storage', formatBytes(p.storageBytes)],
              ['Repository', p.githubRepoFullName ?? '—'],
              ['Production branch', p.productionBranch ?? '—'],
              ['Created', formatDate(p.createdAt)],
            ].map(([k, v]) => (
              <div key={k} className="flex justify-between gap-4">
                <dt className="text-muted-foreground">{k}</dt>
                <dd className="truncate text-right font-medium capitalize">{v}</dd>
              </div>
            ))}
          </dl>
          <form className="mt-5 space-y-3 border-t border-border pt-4" onSubmit={async (e) => {
            e.preventDefault();
            const fd = new FormData(e.currentTarget);
            await act(() => endpoints.updateProject(id, {
              name: String(fd.get('name') ?? p.name),
              framework: String(fd.get('framework')) as Framework,
              rootDir: String(fd.get('rootDir') ?? '.'),
              packageManager: String(fd.get('packageManager')) as PackageManager,
              nodeVersion: String(fd.get('nodeVersion')) as string,
              spaFallback: fd.get('spaFallback') === 'on',
            }));
            toast('Settings saved');
          }}>
            <div>
              <label htmlFor="edit-name" className={labelCls}>Name</label>
              <input id="edit-name" name="name" className={inputCls} defaultValue={p.name} required />
            </div>
            <div>
              <label htmlFor="edit-framework" className={labelCls}>Framework preset</label>
              <select id="edit-framework" name="framework" className={inputCls} defaultValue={p.framework}>
                {['plain', 'react-vite', 'vue-vite', 'svelte-vite', 'astro', 'angular'].map((f) => (
                  <option key={f} value={f}>{f}</option>
                ))}
              </select>
            </div>
            <div>
              <label htmlFor="edit-root" className={labelCls}>Root directory</label>
              <input id="edit-root" name="rootDir" className={`${inputCls} font-mono`} defaultValue={p.rootDir} />
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label htmlFor="edit-pm" className={labelCls}>Package manager</label>
                <select id="edit-pm" name="packageManager" className={inputCls} defaultValue={p.packageManager}>
                  {['npm', 'pnpm', 'yarn'].map((f) => <option key={f} value={f}>{f}</option>)}
                </select>
              </div>
              <div>
                <label htmlFor="edit-node" className={labelCls}>Node</label>
                <select id="edit-node" name="nodeVersion" className={inputCls} defaultValue={p.nodeVersion}>
                  {['20', '22'].map((f) => <option key={f} value={f}>{f}</option>)}
                </select>
              </div>
            </div>
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" name="spaFallback" defaultChecked={p.spaFallback} />
              SPA fallback
            </label>
            <button type="submit" disabled={busy} className={btnSecondary}>Save settings</button>
            <p className="text-xs text-muted-foreground">Slug <span className="font-mono">{p.slug}</span> is immutable.</p>
          </form>
        </section>

        <section className={`${cardCls} lg:col-span-2`} aria-label="Deploy">
          <h2 className="font-semibold">Deploy</h2>
          <p className="mb-4 mt-1 text-sm text-muted-foreground">
            {p.githubRepoFullName
              ? <>Pushes to <span className="font-mono">{p.productionBranch ?? 'the production branch'}</span> of <span className="font-mono">{p.githubRepoFullName}</span> deploy automatically. You can also upload a ZIP manually.</>
              : 'Upload a ZIP of your built site (or source, for framework presets) to deploy.'}
          </p>
          <ZipUpload projectId={id} onDone={deployments.reload} />
        </section>
      </div>

      <section className="mt-4 rounded-md border border-border bg-card" aria-label="Deployments">
        <h2 className="border-b border-border px-5 py-4 font-semibold">Deployments</h2>
        {deployments.loading ? <div className="px-5"><Spinner label="Loading deployments…" /></div>
          : deployments.error ? <div className="p-5"><ErrorState message={deployments.error} onRetry={deployments.reload} /></div>
          : !deployments.data?.length ? <div className="p-5"><EmptyState title="No deployments yet" body="Upload a ZIP above to create the first deployment." /></div>
          : <ul className="divide-y divide-border">{deployments.data.map((d) => <DeploymentRow key={d.id} d={d} />)}</ul>}
      </section>

      <section className={`${cardCls} mt-4`} aria-label="Environment variables">
        <h2 className="font-semibold">Environment variables</h2>
        <p className="mt-1 text-sm text-muted-foreground">Values are stored encrypted and only ever shown masked. Setting an existing key replaces its value.</p>
        {env.loading ? <Spinner label="Loading variables…" />
          : env.error ? <div className="mt-4"><ErrorState message={env.error} onRetry={env.reload} /></div>
          : env.data?.length ? (
            <ul className="mt-4 divide-y divide-border">
              {env.data.map((v) => (
                <li key={v.key} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-3">
                  <span className="font-mono text-sm font-medium">{v.key}</span>
                  <span className="font-mono text-sm text-muted-foreground">{v.masked}</span>
                  <span className="text-xs text-muted-foreground">Updated {formatDate(v.updatedAt)}</span>
                  <span className="ml-auto">
                    <ConfirmButton label="Remove" confirmLabel="Yes, remove" className={btnDanger}
                      onConfirm={async () => {
                        try { await endpoints.deleteEnvVar(id, v.key); await triggerEnvRedeploy('Environment variable removed'); }
                        catch (e) { setActionError(errorMessage(e)); }
                      }} />
                  </span>
                </li>
              ))}
            </ul>
          ) : <p className="mt-4 text-sm text-muted-foreground">No environment variables set.</p>}
        <form onSubmit={addEnv} className="mt-5 grid gap-3 border-t border-border pt-5 sm:grid-cols-[1fr_1fr_auto] sm:items-end">
          <div>
            <label htmlFor="env-key" className={labelCls}>Key</label>
            <input id="env-key" className={`${inputCls} font-mono`} value={envKey} required
              pattern="[A-Z_][A-Z0-9_]*" title="Letters, numbers and underscores; must not start with a number."
              placeholder="API_URL" onChange={(e) => setEnvKey(e.target.value)} />
          </div>
          <div>
            <label htmlFor="env-value" className={labelCls}>Value</label>
            <input id="env-value" type="password" className={inputCls} value={envValue} required
              autoComplete="off" placeholder="••••••••" onChange={(e) => setEnvValue(e.target.value)} />
          </div>
          <button type="submit" className={btnPrimary}>Set variable</button>
        </form>
      </section>
    </>
  );
}
