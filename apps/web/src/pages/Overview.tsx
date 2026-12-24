import { useState } from 'react';
import { Link } from 'react-router-dom';
import { endpoints } from '../lib/api';
import { formatBytes } from '../lib/format';
import { Progress } from '../components/ui/progress';
import { btnPrimary, DeploymentRow, EmptyState, ErrorState, inputCls, PageHeader, Spinner, useAsync } from '../components/shared';
import { ProjectCard } from '../components/ProjectCard';
import { useProjectFeed } from '../components/shell/useProjectFeed';

const panelCls = 'rounded-md border bg-card';

export default function Overview() {
  const account = useAsync(async () => {
    const [usage, github] = await Promise.all([
      endpoints.usage(), endpoints.githubStatus().catch(() => ({ configured: false, installUrl: undefined })),
    ]);
    return { usage, github };
  });
  const { projects, deployments, reload } = useProjectFeed(account);
  const [query, setQuery] = useState('');

  if (!projects.data) {
    return projects.error
      ? <ErrorState message={projects.error} onRetry={reload} />
      : <Spinner label="Loading overview…" />;
  }

  const live = projects.data.filter((p) => p.status !== 'deleted');
  const recent = deployments.data ?? [];
  const lastActivity = (id: string, updatedAt: string) => recent.find((d) => d.projectId === id)?.createdAt ?? updatedAt;
  const visible = live
    .filter((p) => `${p.name} ${p.slug} ${p.framework}`.toLowerCase().includes(query.toLowerCase()))
    .sort((a, b) => lastActivity(b.id, b.updatedAt).localeCompare(lastActivity(a.id, a.updatedAt)));
  const usage = account.data?.usage;
  const github = account.data?.github;
  const queued = usage?.queuedJobs ?? recent.filter((d) => d.status === 'queued').length;
  const running = recent.filter((d) => d.status === 'building' || d.status === 'publishing').length;
  const stale = projects.error || account.error || (deployments.data && deployments.error);

  return (
    <>
      <PageHeader title="Overview" description="Your projects, usage and latest deployments."
        action={<Link to="/projects/new" className={btnPrimary}>New project</Link>} />
      {stale && <p className="mb-4 text-sm text-muted-foreground" role="status">Could not refresh everything. Some data may be out of date.</p>}
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_320px]">
        <section aria-label="Your projects" className="min-w-0">
          {live.length === 0 ? (
            <div className={`${panelCls} p-6`}>
              <h2 className="font-semibold">Deploy your first site</h2>
              <p className="mt-1 text-sm text-muted-foreground">Pick how you want to get your code here.</p>
              <ol className="mt-4 grid gap-3 sm:grid-cols-2">
                <li className="rounded-md border p-4">
                  <h3 className="text-sm font-medium">1. Import from GitHub</h3>
                  <p className="mt-1 text-sm text-muted-foreground">Choose a repository and a production branch. Pushes deploy automatically.</p>
                </li>
                <li className="rounded-md border p-4">
                  <h3 className="text-sm font-medium">2. Or upload a ZIP</h3>
                  <p className="mt-1 text-sm text-muted-foreground">Upload your site files or project source and publish them.</p>
                </li>
              </ol>
              <Link to="/projects/new" className={`${btnPrimary} mt-4`}>Create your first project</Link>
            </div>
          ) : (
            <>
              <label htmlFor="overview-search" className="sr-only">Search projects</label>
              <input id="overview-search" className={`${inputCls} mb-4`} placeholder="Search projects…"
                value={query} onChange={(e) => setQuery(e.target.value)} />
              {visible.length === 0
                ? <EmptyState title="No projects match" body="Try a different search." />
                : (
                  <ul className="grid gap-4 sm:grid-cols-2">
                    {visible.map((p) => <ProjectCard key={p.id} project={p} deployments={deployments.data} />)}
                  </ul>
                )}
            </>
          )}
        </section>

        <div className="min-w-0 space-y-6">
          {!usage ? (
            account.error ? <ErrorState message={account.error} onRetry={account.reload} /> : <Spinner label="Loading usage…" />
          ) : (
            <div className={`${panelCls} divide-y divide-border`}>
              <h2 className="px-5 py-4 font-semibold">Usage</h2>
              <section className="px-5 py-3" aria-label="Projects">
                <div className="flex justify-between gap-3 text-sm">
                  <span className="text-muted-foreground">Projects</span>
                  <span className="font-medium">{usage.projects} / {usage.projectsLimit}</span>
                </div>
                <p className="text-xs text-muted-foreground">{live.filter((p) => p.status === 'active').length} active · {usage.deploymentsTotal} deployments all time</p>
              </section>
              <section className="px-5 py-3" aria-label="Storage">
                <div className="mb-2 flex justify-between gap-3 text-sm">
                  <span className="text-muted-foreground">Storage</span>
                  <span className="font-medium">{formatBytes(usage.storageBytes)}</span>
                </div>
                <Progress value={usage.storageLimitBytes ? Math.min(100, (usage.storageBytes / usage.storageLimitBytes) * 100) : 0} aria-label="Storage usage" />
                <p className="mt-1.5 text-xs text-muted-foreground">of {formatBytes(usage.storageLimitBytes)}</p>
              </section>
              <p className="px-5 py-3 text-sm">
                Bandwidth: {usage.bandwidthMeasured && typeof usage.bandwidthBytes === 'number'
                  && Number.isFinite(usage.bandwidthBytes) && usage.bandwidthBytes >= 0
                  ? <span className="font-medium">{formatBytes(usage.bandwidthBytes)} measured</span>
                  : <span className="text-muted-foreground">not measured yet</span>}
              </p>
              <section className="px-5 py-3" aria-label="Queue and GitHub">
                <div className="flex justify-between gap-3 text-sm">
                  <span className="text-muted-foreground">Queue</span>
                  <span className="font-medium">{queued} queued · {running} running</span>
                </div>
                <p className="mt-2 text-sm">
                  GitHub: {github?.configured
                    ? <span className="font-medium">app configured{github.installUrl ? <> — <a className="underline" href={github.installUrl}>install / manage</a></> : ''}</span>
                    : <span className="text-muted-foreground">not configured</span>}
                </p>
              </section>
            </div>
          )}

          <section className={panelCls} aria-label="Recent deployments">
            <div className="flex items-center justify-between gap-3 border-b px-5 py-4">
              <h2 className="font-semibold">Recent deployments</h2>
              <Link to="/deployments" className="text-sm font-medium underline-offset-2 hover:underline">View all</Link>
            </div>
            {!deployments.data ? (
              <div className="px-4">
                {deployments.error
                  ? <div className="py-4"><ErrorState message={deployments.error} onRetry={reload} /></div>
                  : <Spinner label="Loading deployments…" />}
              </div>
            ) : recent.length === 0 ? (
              <p className="px-5 py-8 text-center text-sm text-muted-foreground">No deployments yet</p>
            ) : (
              <ul className="divide-y divide-border">
                {recent.slice(0, 6).map((d) => <DeploymentRow key={d.id} d={d} showProject />)}
              </ul>
            )}
          </section>
        </div>
      </div>
    </>
  );
}
