import { Link } from 'react-router-dom';
import { GitBranch, GitCommitHorizontal, Globe } from 'lucide-react';
import { formatDate, timeAgo } from '../../lib/format';
import type { Deployment, Project } from '../../lib/types';
import { btnSecondary, DeploymentChip } from '../shared';
import { LivePreview } from './LivePreview';
import { RollbackDialog } from './RollbackDialog';

function Source({ d }: { d: Deployment }) {
  if (!d.branch && !d.commitSha) return <span className="capitalize">{d.source} deployment</span>;
  return (
    <span className="block space-y-1">
      {d.branch && <span className="flex items-center gap-1.5 font-mono"><GitBranch className="h-3.5 w-3.5 shrink-0" aria-hidden /><span className="truncate">{d.branch}</span></span>}
      {d.commitSha && (
        <span className="flex items-center gap-1.5">
          <GitCommitHorizontal className="h-3.5 w-3.5 shrink-0" aria-hidden />
          <span className="font-mono">{d.commitSha.slice(0, 7)}</span>
          {d.commitMessage && <span className="truncate text-muted-foreground">{d.commitMessage.split('\n')[0]}</span>}
        </span>
      )}
    </span>
  );
}

export function ProductionCard({ project: p, deployments }: { project: Project; deployments: Deployment[] }) {
  const currentId = p.currentDeploymentId;
  const current = deployments.find((d) => d.id === currentId);
  const live = p.status === 'active' && !!currentId && !!p.productionUrl;
  const canRollback = p.status !== 'deleted' && p.status !== 'suspended';

  return (
    <section className="rounded-md border bg-card" aria-label="Production deployment">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4">
        <h2 className="font-semibold">Production deployment</h2>
        {currentId && (
          <div className="flex flex-wrap gap-2">
            <Link to={`/deployments/${currentId}`} className={btnSecondary}>Build logs</Link>
            {canRollback && <RollbackDialog deployments={deployments} currentId={currentId} />}
          </div>
        )}
      </div>
      <div className="grid gap-5 p-5 md:grid-cols-[minmax(0,6fr)_minmax(0,5fr)]">
        {live
          ? <LivePreview key={currentId} src={p.productionUrl} title={`Preview of ${p.name}`} />
          : (
            <div className="flex aspect-[16/10] w-full flex-col items-center justify-center gap-2 rounded-md border bg-muted/50 px-4 text-center">
              <Globe className="h-5 w-5 text-muted-foreground" aria-hidden />
              <p className="text-sm text-muted-foreground">{currentId ? 'Preview unavailable while the site is offline.' : 'No production deployment yet.'}</p>
            </div>
          )}
        <dl className="min-w-0 space-y-4 text-sm">
          <div>
            <dt className="text-muted-foreground">Domain</dt>
            <dd className="mt-0.5 truncate font-mono text-[13px]">
              {live
                ? <a href={p.productionUrl} target="_blank" rel="noreferrer" className="underline-offset-2 hover:underline">{p.productionUrl}</a>
                : p.productionUrl || p.slug}
            </dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Status</dt>
            <dd className="mt-1">{current ? <DeploymentChip status={current.status} /> : '—'}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Created</dt>
            <dd className="mt-0.5 font-medium">
              {current ? <>{timeAgo(current.createdAt)} <span className="font-normal text-muted-foreground">· {formatDate(current.createdAt)}</span></> : '—'}
              {current?.commitAuthor && <span className="font-normal text-muted-foreground"> by {current.commitAuthor}</span>}
            </dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Source</dt>
            <dd className="mt-0.5 font-medium">{current ? <Source d={current} /> : '—'}</dd>
          </div>
        </dl>
      </div>
    </section>
  );
}
