import { ExternalLink } from 'lucide-react';
import { timeAgo } from '../../lib/format';
import type { Deployment, Project } from '../../lib/types';
import { cardCls, ErrorState, Spinner } from '../shared';
import { ZipUpload } from '../ZipUpload';
import { ProductionCard } from './ProductionCard';
import type { DeploymentsState } from './types';

function latestPreviews(deployments: Deployment[]): Deployment[] {
  const latest = new Map<string, Deployment>();
  for (const d of deployments) {
    if (d.environment !== 'preview' || d.status !== 'success' || !d.url) continue;
    const group = d.branch || d.id;
    const seen = latest.get(group);
    if (!seen || d.createdAt > seen.createdAt) latest.set(group, d);
  }
  return [...latest.values()];
}

function ActivePreviews({ deployments }: { deployments: Deployment[] }) {
  const previews = latestPreviews(deployments);
  return (
    <section className="rounded-md border bg-card" aria-label="Active previews">
      <h2 className="border-b px-5 py-4 font-semibold">Active previews</h2>
      {previews.length === 0
        ? <p className="px-5 py-4 text-sm text-muted-foreground">No active preview deployments.</p>
        : (
          <ul className="divide-y divide-border">
            {previews.map((d) => (
              <li key={d.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-5 py-3 text-sm">
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-mono font-medium">{d.branch || d.id.slice(0, 8)}</span>
                  <a href={d.url} target="_blank" rel="noreferrer" className="flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground hover:underline">
                    <span className="truncate font-mono">{d.url}</span><ExternalLink className="h-3 w-3 shrink-0" aria-hidden />
                  </a>
                </span>
                <span className="text-xs text-muted-foreground">{timeAgo(d.createdAt)}</span>
              </li>
            ))}
          </ul>
        )}
    </section>
  );
}

export function OverviewTab({ project: p, deployments }: { project: Project; deployments: DeploymentsState }) {
  return (
    <div className="space-y-4">
      {deployments.data ? (
        <>
          <ProductionCard project={p} deployments={deployments.data} />
          <ActivePreviews deployments={deployments.data} />
        </>
      ) : deployments.error
        ? <ErrorState message={deployments.error} onRetry={deployments.reload} />
        : <Spinner label="Loading deployments…" />}
      {p.status !== 'deleted' && p.status !== 'suspended' && <section className={cardCls} aria-label="Deploy">
        <h2 className="font-semibold">Deploy</h2>
        <p className="mb-4 mt-1 text-sm text-muted-foreground">
          {p.githubRepoFullName
            ? <>Pushes to <span className="font-mono">{p.productionBranch ?? 'the production branch'}</span> of <span className="break-all font-mono">{p.githubRepoFullName}</span> deploy automatically. You can also upload a ZIP manually.</>
            : 'Upload a ZIP of your built site (or source, for framework presets) to deploy.'}
        </p>
        <ZipUpload projectId={p.id} onDone={deployments.reload} />
      </section>}
    </div>
  );
}
