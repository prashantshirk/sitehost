import { Link } from 'react-router-dom';
import { GitBranch, Globe } from 'lucide-react';
import { formatBytes, timeAgo } from '../lib/format';
import type { Deployment, Project } from '../lib/types';
import { DeploymentChip, ProjectChip } from './shared';

export type ProjectView = 'grid' | 'list';

export function ProjectCard({ project: p, deployments, view = 'grid' }: {
  project: Project; deployments: Deployment[] | null; view?: ProjectView;
}) {
  const own = deployments?.filter((d) => d.projectId === p.id) ?? [];
  const latest = own[0];
  const production = own.find((d) => d.environment !== 'preview');
  const hasLivePreview = p.status === 'active' && !!p.productionUrl && (!!p.currentDeploymentId || production?.status === 'success');
  const list = view === 'list';
  const summary = latest
    ? latest.commitMessage?.split('\n')[0] || `${latest.source} deployment`
    : p.currentDeploymentId ? 'Deployed' : deployments ? 'No recent deployments' : 'Deployment activity unavailable';

  return (
    <li className={`relative flex min-w-0 overflow-hidden rounded-md border bg-card transition-colors hover:border-foreground/40 ${list ? 'flex-row items-start' : 'flex-col'}`}>
      <div className={`relative aspect-[16/10] shrink-0 overflow-hidden bg-muted/50 ${list ? 'm-3 w-24 rounded-sm border sm:w-40' : 'w-full border-b'}`}>
        {hasLivePreview ? (
          <iframe
            key={p.currentDeploymentId}
            src={p.productionUrl}
            title={`Preview of ${p.name}`}
            loading="lazy"
            sandbox="allow-scripts allow-same-origin"
            tabIndex={-1}
            className={`pointer-events-none absolute left-0 top-0 origin-top-left border-0 bg-background ${list ? 'h-[800%] w-[800%] scale-[0.125]' : 'h-[400%] w-[400%] scale-25'}`}
          />
        ) : (
          <div className="flex h-full items-center justify-center">
            <Globe className="h-5 w-5 text-muted-foreground" aria-hidden />
          </div>
        )}
      </div>
      <div className={`min-w-0 flex-1 ${list ? 'py-3 pr-4' : 'p-4'}`}>
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <Link to={`/projects/${p.id}`}
              className="font-semibold focus-visible:outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-ring">
              <span className="block truncate">{p.name}</span>
            </Link>
            <span className="block truncate font-mono text-xs text-muted-foreground">{p.slug}</span>
          </div>
          <ProjectChip status={p.status} />
        </div>
        {p.productionUrl && (
          <a href={p.productionUrl} target="_blank" rel="noreferrer" aria-label={p.productionUrl}
            className="relative z-10 mt-2 block w-fit max-w-full truncate font-mono text-[13px] underline-offset-2 hover:underline">
            {p.productionUrl.replace(/^https?:\/\//, '').replace(/\/$/, '')}
          </a>
        )}
        <p className="mt-3 truncate text-sm">{summary}</p>
        <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
          {latest && <DeploymentChip status={latest.status} />}
          {latest?.environment === 'preview' && <span>Preview</span>}
          {latest?.branch && (
            <span className="flex min-w-0 items-center gap-1">
              <GitBranch className="h-3 w-3 shrink-0" aria-hidden />
              <span className="max-w-32 truncate font-mono">{latest.branch}</span>
            </span>
          )}
          <span>{latest ? timeAgo(latest.createdAt) : `Updated ${timeAgo(p.updatedAt)}`}</span>
        </div>
        <p className="mt-2 truncate text-xs text-muted-foreground">
          <span className="capitalize">{p.framework}</span> · {formatBytes(p.storageBytes)}
          {p.githubRepoFullName && <> · <span className="font-mono">{p.githubRepoFullName}</span></>}
        </p>
      </div>
    </li>
  );
}
