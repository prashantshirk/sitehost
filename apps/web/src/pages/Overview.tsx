import { Link } from 'react-router-dom';
import { endpoints } from '../lib/api';
import { formatBytes } from '../lib/format';
import { Progress } from '../components/ui/progress';
import { btnPrimary, cardCls, DeploymentRow, EmptyState, ErrorState, PageHeader, Spinner, useAsync } from '../components/shared';

export default function Overview() {
  const { data, error, loading, reload } = useAsync(async () => {
    const [usage, rawProjects, github] = await Promise.all([
      endpoints.usage(), endpoints.projects(), endpoints.githubStatus().catch(() => ({ configured: false, installUrl: undefined })),
    ]);
    const projects = rawProjects.filter((p) => p.status !== 'deleted');
    const lists = await Promise.all(
      projects.slice(0, 10).map((p) => endpoints.projectDeployments(p.id).catch(() => [])),
    );
    const deployments = lists.flat().sort((a, b) => b.createdAt.localeCompare(a.createdAt));
    return { usage, projects, github, deployments };
  });

  if (loading) return <Spinner label="Loading overview…" />;
  if (error || !data) return <ErrorState message={error ?? 'No data.'} onRetry={reload} />;

  const { usage, projects, github, deployments } = data;
  const queued = usage.queuedJobs ?? deployments.filter((d) => d.status === 'queued').length;
  const running = deployments.filter((d) => d.status === 'building' || d.status === 'publishing').length;

  return (
    <>
      <PageHeader title="Overview" description="Your projects, usage and latest deployments."
        action={<Link to="/projects/new" className={btnPrimary}>New project</Link>} />
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <section className={cardCls} aria-label="Projects">
          <p className="text-sm text-muted-foreground">Projects</p>
          <p className="mt-1 text-3xl font-semibold">{usage.projects}<span className="text-base font-normal text-muted-foreground"> / {usage.projectsLimit}</span></p>
          <p className="mt-1 text-xs text-muted-foreground">{projects.filter((p) => p.status === 'active').length} active</p>
        </section>
        <section className={cardCls} aria-label="Storage">
          <p className="text-sm text-muted-foreground">Storage</p>
          <p className="mt-1 text-3xl font-semibold">{formatBytes(usage.storageBytes)}</p>
          <p className="mb-2 text-xs text-muted-foreground">of {formatBytes(usage.storageLimitBytes)}</p>
          <Progress value={usage.storageLimitBytes ? Math.min(100, (usage.storageBytes / usage.storageLimitBytes) * 100) : 0} aria-label="Storage usage" />
        </section>
        <section className={cardCls} aria-label="Deployments">
          <p className="text-sm text-muted-foreground">Deployments</p>
          <p className="mt-1 text-3xl font-semibold">{usage.deploymentsTotal}</p>
          <p className="mt-1 text-xs text-muted-foreground">all time</p>
          <p className="mt-3 border-t border-border pt-3 text-sm">
            Bandwidth: {usage.bandwidthMeasured && typeof usage.bandwidthBytes === 'number'
              && Number.isFinite(usage.bandwidthBytes) && usage.bandwidthBytes >= 0
              ? <span className="font-medium">{formatBytes(usage.bandwidthBytes)} measured</span>
              : <span className="text-muted-foreground">not measured yet</span>}
          </p>
        </section>
        <section className={cardCls} aria-label="Queue and GitHub">
          <p className="text-sm text-muted-foreground">Queue</p>
          <p className="mt-1 text-3xl font-semibold">{queued + running}</p>
          <p className="mt-1 text-xs text-muted-foreground">{queued} queued · {running} running</p>
          <p className="mt-3 border-t border-border pt-3 text-sm">
            GitHub: {github.configured
              ? <span className="font-medium">app configured{github.installUrl ? <> — <a className="underline" href={github.installUrl}>install / manage</a></> : ''}</span>
              : <span className="text-muted-foreground">not configured</span>}
          </p>
        </section>
      </div>

      <section className="mt-6 rounded-md border border-border bg-card" aria-label="Recent deployments">
        <div className="flex items-center justify-between border-b border-border px-5 py-4">
          <h2 className="font-semibold">Recent deployments</h2>
          <Link to="/projects" className="text-sm font-medium underline-offset-2 hover:underline">All projects</Link>
        </div>
        {deployments.length === 0 ? (
          <div className="p-5">
            <EmptyState title="No deployments yet" body="Create a project and upload a ZIP, or connect a GitHub repository."
              action={<Link to="/projects/new" className={btnPrimary}>Create your first project</Link>} />
          </div>
        ) : (
          <ul className="divide-y divide-border">
            {deployments.slice(0, 10).map((d) => <DeploymentRow key={d.id} d={d} showProject />)}
          </ul>
        )}
      </section>
    </>
  );
}
