import { useState } from 'react';
import type { DeploymentEnvironment, DeploymentStatus, Project } from '../../lib/types';
import { DeploymentRow, EmptyState, ErrorState, inputCls, Spinner } from '../shared';
import { BranchDeploy } from './BranchDeploy';
import type { DeploymentsState } from './types';

const STATUSES: DeploymentStatus[] = ['queued', 'building', 'publishing', 'success', 'failed', 'cancelled'];

export function DeploymentsTab({ project: p, deployments }: { project: Project; deployments: DeploymentsState }) {
  const [environment, setEnvironment] = useState<DeploymentEnvironment | 'all'>('all');
  const [status, setStatus] = useState<DeploymentStatus | 'all'>('all');
  const all = deployments.data;
  const shown = (all ?? []).filter((d) =>
    (environment === 'all' || (d.environment || 'production') === environment) &&
    (status === 'all' || d.status === status));

  return (
    <div className="space-y-4">
      {p.githubRepoId && p.status === 'active' && <BranchDeploy project={p} repoId={p.githubRepoId} />}
      <div className="flex flex-col gap-3 sm:flex-row">
        <div className="sm:w-48">
          <label htmlFor="filter-environment" className="sr-only">Filter by environment</label>
          <select id="filter-environment" className={inputCls} value={environment}
            onChange={(e) => setEnvironment(e.target.value as DeploymentEnvironment | 'all')}>
            <option value="all">All environments</option>
            <option value="production">Production</option>
            <option value="preview">Preview</option>
          </select>
        </div>
        <div className="sm:w-48">
          <label htmlFor="filter-status" className="sr-only">Filter by status</label>
          <select id="filter-status" className={inputCls} value={status}
            onChange={(e) => setStatus(e.target.value as DeploymentStatus | 'all')}>
            <option value="all">All statuses</option>
            {STATUSES.map((s) => <option key={s} value={s}>{s === 'success' ? 'Ready' : s[0].toUpperCase() + s.slice(1)}</option>)}
          </select>
        </div>
      </div>
      {!all ? (deployments.error
        ? <ErrorState message={deployments.error} onRetry={deployments.reload} />
        : <Spinner label="Loading deployments…" />)
        : shown.length === 0 ? (
          <EmptyState title={all.length ? 'No deployments match' : 'No deployments yet'}
            body={all.length ? 'Try a different environment or status filter.' : 'Deploy from the Overview tab to create the first deployment.'} />
        ) : (
          <ul className="divide-y divide-border overflow-hidden rounded-md border bg-card" aria-label="Deployments">
            {shown.map((d) => <DeploymentRow key={d.id} d={d} />)}
          </ul>
        )}
    </div>
  );
}
