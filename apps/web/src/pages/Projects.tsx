import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { endpoints } from '../lib/api';
import { formatBytes, timeAgo } from '../lib/format';
import { btnPrimary, DeploymentChip, EmptyState, ErrorState, inputCls, PageHeader, ProjectChip, Spinner, useAsync } from '../components/shared';
import { Globe } from 'lucide-react';

export default function Projects() {
  const { data: result, error, loading, reload } = useAsync(async () => {
    const projects = await endpoints.projects();
    const last = await Promise.all(projects.map((p) =>
      endpoints.projectDeployments(p.id).then((d) => d[0] ?? null).catch(() => null)));
    return { projects, last: new Map(projects.map((p, i) => [p.id, last[i]])) };
  });
  const data = result?.projects;
  const [query, setQuery] = useState('');
  const [status, setStatus] = useState('all');

  const filtered = useMemo(() => (data ?? []).filter((p) =>
    p.status !== 'deleted' &&
    (status === 'all' || p.status === status) &&
    (`${p.name} ${p.slug} ${p.framework}`.toLowerCase().includes(query.toLowerCase())),
  ), [data, query, status]);

  return (
    <>
      <PageHeader title="Projects" description="Every site you host on SiteHost."
        action={<Link to="/projects/new" className={btnPrimary}>New project</Link>} />
      <div className="mb-4 flex flex-col gap-3 sm:flex-row">
        <div className="flex-1">
          <label htmlFor="project-search" className="sr-only">Search projects</label>
          <input id="project-search" className={inputCls} placeholder="Search by name, slug or framework…"
            value={query} onChange={(e) => setQuery(e.target.value)} />
        </div>
        <div>
          <label htmlFor="project-status" className="sr-only">Filter by status</label>
          <select id="project-status" className={inputCls} value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="all">All statuses</option>
            <option value="active">Active</option>
            <option value="paused">Paused</option>
            <option value="suspended">Suspended</option>
          </select>
        </div>
      </div>
      {loading ? <Spinner label="Loading projects…" />
        : error ? <ErrorState message={error} onRetry={reload} />
        : filtered.length === 0 ? (
          <EmptyState title={data?.length ? 'No projects match' : 'No projects yet'}
            body={data?.length ? 'Try a different search or status filter.' : 'Create a project to deploy your first static site.'}
            action={!data?.length ? <Link to="/projects/new" className={btnPrimary}>New project</Link> : undefined} />
        ) : (
          <ul className="grid gap-4 md:grid-cols-2">
            {filtered.map((p) => {
              const lastDep = result?.last.get(p.id);
              const hasLivePreview = p.status === 'active' && !!p.productionUrl && (!!p.currentDeploymentId || lastDep?.status === 'success');
              return (
              <li key={p.id} className="overflow-hidden rounded-md border bg-card transition-colors hover:border-foreground/40">
                <div className="relative h-40 overflow-hidden border-b bg-muted/50">
                  {hasLivePreview ? (
                    <iframe
                      src={p.productionUrl}
                      title={`Preview of ${p.name}`}
                      loading="lazy"
                      sandbox="allow-scripts allow-same-origin"
                      tabIndex={-1}
                      className="pointer-events-none h-[480px] w-[1280px] origin-top-left scale-[0.36] border-0 bg-background"
                    />
                  ) : (
                    <div className="flex h-full items-center justify-center">
                      <span className="flex h-11 w-11 items-center justify-center rounded-md border bg-background">
                        <Globe className="h-5 w-5 text-muted-foreground" />
                      </span>
                    </div>
                  )}
                  <Link to={`/projects/${p.id}`} aria-label={`Open ${p.name}`} className="absolute inset-0" />
                </div>
                <div className="p-5">
                <div className="flex items-start justify-between gap-3">
                  <Link to={`/projects/${p.id}`} className="min-w-0">
                    <span className="block truncate font-semibold hover:underline">{p.name}</span>
                    <span className="block truncate font-mono text-xs text-muted-foreground">{p.slug}</span>
                  </Link>
                  <ProjectChip status={p.status} />
                </div>
                {p.productionUrl && (
                  <a href={p.productionUrl} target="_blank" rel="noreferrer" className="mt-3 block truncate font-mono text-[13px] underline-offset-2 hover:underline">
                    {p.productionUrl}
                  </a>
                )}
                <dl className="mt-4 flex flex-wrap gap-x-5 gap-y-1 text-xs text-muted-foreground">
                  <div><dt className="sr-only">Framework</dt><dd className="capitalize">{p.framework}</dd></div>
                  <div><dt className="sr-only">Storage</dt><dd>{formatBytes(p.storageBytes)}</dd></div>
                  <div><dt className="sr-only">Updated</dt><dd>Updated {timeAgo(p.updatedAt)}</dd></div>
                  {p.githubRepoFullName && <div><dt className="sr-only">Repository</dt><dd className="font-mono">{p.githubRepoFullName}</dd></div>}
                </dl>
                {result?.last.get(p.id) && (
                  <p className="mt-3 flex items-center gap-2 border-t pt-3 text-xs text-muted-foreground">
                    <DeploymentChip status={result.last.get(p.id)!.status} />
                    <span>Last deployment {timeAgo(result.last.get(p.id)!.createdAt)}</span>
                  </p>
                )}
                </div>
              </li>
              );
            })}
          </ul>
        )}
    </>
  );
}
