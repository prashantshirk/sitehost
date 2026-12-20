import { useState } from 'react';
import { Link } from 'react-router-dom';
import { endpoints, errorMessage } from '../lib/api';
import { formatBytes, formatDate } from '../lib/format';
import {
  btnDanger, btnSecondary, cardCls, ConfirmButton, DeploymentRow, EmptyState,
  ErrorState, PageHeader, ProjectChip, Spinner, useAsync,
} from '../components/shared';

export default function Admin() {
  const [actionError, setActionError] = useState<string | null>(null);
  const { data, error, loading, reload } = useAsync(async () => {
    const [overview, users, projects, deployments, audit] = await Promise.all([
      endpoints.adminOverview(), endpoints.adminUsers(),
      endpoints.adminProjects(), endpoints.adminDeployments(),
      endpoints.adminAudit().catch(() => []),
    ]);
    return { overview, users, projects, deployments, audit };
  });

  if (loading) return <Spinner label="Loading admin…" />;
  if (error || !data) return <ErrorState message={error ?? 'No data.'} onRetry={reload} />;
  const { overview, users, projects: rawProjects, deployments, audit } = data;
  const projects = rawProjects.filter((p) => p.status !== 'deleted');

  const stats: [string, string][] = [
    ['Users', String(overview.users ?? users.length)],
    ['Projects', String(overview.projects ?? projects.length)],
    ['Deployments', String(overview.deployments ?? deployments.length)],
    ['Storage', formatBytes(typeof overview.storageBytes === 'number' ? overview.storageBytes : projects.reduce((s, p) => s + p.storageBytes, 0))],
  ];

  const toggleSuspend = async (id: string, suspended: boolean) => {
    setActionError(null);
    try {
      if (suspended) await endpoints.unsuspendProject(id);
      else await endpoints.suspendProject(id);
      reload();
    } catch (e) { setActionError(errorMessage(e)); }
  };

  return (
    <>
      <PageHeader title="Admin" description="Platform-wide view. Admins only." />
      {actionError && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">{actionError}</p>}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {stats.map(([k, v]) => (
          <section key={k} className={cardCls} aria-label={k}>
            <p className="text-sm text-muted-foreground">{k}</p>
            <p className="mt-1 text-3xl font-semibold">{v}</p>
          </section>
        ))}
      </div>

      <section className="mt-6 rounded-md border border-border bg-card" aria-label="Users">
        <h2 className="border-b border-border px-5 py-4 font-semibold">Users ({users.length})</h2>
        {users.length === 0 ? <div className="p-5"><EmptyState title="No users" /></div> : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead><tr className="border-b border-border text-muted-foreground">
                <th className="px-5 py-2.5 font-medium">Name</th><th className="px-5 py-2.5 font-medium">Email</th>
                <th className="px-5 py-2.5 font-medium">Role</th><th className="px-5 py-2.5 font-medium">Verified</th>
                <th className="px-5 py-2.5 font-medium">Joined</th>
              </tr></thead>
              <tbody className="divide-y divide-border">
                {users.map((u) => (
                  <tr key={u.id}>
                    <td className="px-5 py-3 font-medium">{u.name || '—'}</td>
                    <td className="px-5 py-3">{u.email}</td>
                    <td className="px-5 py-3 capitalize">{u.role}</td>
                    <td className="px-5 py-3">{u.emailVerified ? 'Yes' : 'No'}</td>
                    <td className="px-5 py-3 text-muted-foreground">{formatDate(u.createdAt)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className="mt-4 rounded-md border border-border bg-card" aria-label="All projects">
        <h2 className="border-b border-border px-5 py-4 font-semibold">Projects ({projects.length})</h2>
        {projects.length === 0 ? <div className="p-5"><EmptyState title="No projects" /></div> : (
          <ul className="divide-y divide-border">
            {projects.map((p) => (
              <li key={p.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
                <Link to={`/projects/${p.id}`} className="font-medium hover:underline">{p.name}</Link>
                <span className="font-mono text-xs text-muted-foreground">{p.slug}</span>
                <ProjectChip status={p.status} />
                <span className="text-xs text-muted-foreground">{formatBytes(p.storageBytes)}</span>
                <form className="flex items-center gap-1.5" onSubmit={async (e) => {
                  e.preventDefault();
                  const fd = new FormData(e.currentTarget);
                  const mb = String(fd.get('quotaMb') ?? '').trim();
                  try {
                    await endpoints.adminSetQuota(p.id, mb === '' ? null : Math.round(Number(mb) * 1024 * 1024));
                    reload();
                  } catch (err) { setActionError(errorMessage(err)); }
                }}>
                  <label className="sr-only" htmlFor={`quota-${p.id}`}>Quota override MB for {p.slug}</label>
                  <input id={`quota-${p.id}`} name="quotaMb" type="number" min="1" placeholder="Quota MB"
                    className="h-8 w-24 rounded-md border border-input bg-background px-2 text-sm" />
                  <button type="submit" className={btnSecondary}>Set quota</button>
                </form>
                <span className="ml-auto">
                  {p.status === 'suspended' ? (
                    <button type="button" className={btnSecondary} onClick={() => toggleSuspend(p.id, true)}>Unsuspend</button>
                  ) : (
                    <ConfirmButton label="Suspend" confirmLabel="Yes, suspend" className={btnDanger}
                      onConfirm={() => toggleSuspend(p.id, false)} />
                  )}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="mt-4 rounded-md border border-border bg-card" aria-label="All deployments">
        <h2 className="border-b border-border px-5 py-4 font-semibold">Recent deployments</h2>
        {deployments.length === 0 ? <div className="p-5"><EmptyState title="No deployments" /></div> : (
          <ul className="divide-y divide-border">
            {deployments.slice(0, 20).map((d) => (
              <li key={d.id} className="flex items-center gap-3 pr-5">
                <div className="min-w-0 flex-1"><DeploymentRow d={d} showProject /></div>
                {['queued', 'building', 'publishing'].includes(d.status) && (
                  <ConfirmButton label="Cancel" confirmLabel="Yes, cancel" className={btnDanger}
                    onConfirm={async () => {
                      try { await endpoints.adminCancelDeployment(d.id); reload(); }
                      catch (e) { setActionError(errorMessage(e)); }
                    }} />
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="mt-4 rounded-md border border-border bg-card" aria-label="Audit log">
        <h2 className="border-b border-border px-5 py-4 font-semibold">Recent audit events</h2>
        {audit.length === 0 ? <div className="p-5"><EmptyState title="No audit events" /></div> : (
          <ul className="divide-y divide-border text-sm">
            {audit.slice(0, 20).map((a, i) => (
              <li key={i} className="flex flex-wrap gap-x-4 px-5 py-3">
                <span className="font-mono text-xs">{String(a.action ?? '')}</span>
                <span className="text-muted-foreground">{String(a.targetType ?? '')} {String(a.targetId ?? '')}</span>
                <span className="ml-auto text-xs text-muted-foreground">{a.createdAt ? formatDate(String(a.createdAt)) : ''}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  );
}
