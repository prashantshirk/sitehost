import { useCallback, useEffect } from 'react';
import { endpoints } from '../../lib/api';
import { useAsync, useIdleRefresh } from '../shared';

const POLL_MS = 5000;

export function useProjectFeed(extra?: { loading: boolean; reload: () => void }) {
  const projects = useAsync(() => endpoints.projects());
  const deployments = useAsync(() => endpoints.deployments());
  const active = deployments.data?.some((d) => d.status === 'queued' || d.status === 'building' || d.status === 'publishing') ?? false;
  const busy = projects.loading || deployments.loading || !!extra?.loading;

  const reloadProjects = projects.reload;
  const reloadDeployments = deployments.reload;
  const reloadExtra = extra?.reload;
  const reload = useCallback(() => {
    reloadProjects();
    reloadDeployments();
    reloadExtra?.();
  }, [reloadProjects, reloadDeployments, reloadExtra]);

  useEffect(() => {
    if (!active || busy) return;
    const timer = setTimeout(reload, POLL_MS);
    return () => clearTimeout(timer);
  }, [active, busy, reload]);

  useIdleRefresh(active || busy, reload);

  return { projects, deployments, reload };
}
