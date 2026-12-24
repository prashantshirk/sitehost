import { useCallback, useEffect, useRef } from 'react';
import { useLocation, useParams, useSearchParams } from 'react-router-dom';
import { endpoints } from '../lib/api';
import type { Deployment } from '../lib/types';
import { ErrorState, Spinner, useAsync, useIdleRefresh } from '../components/shared';
import { DeploymentsTab } from '../components/project/DeploymentsTab';
import { EnvTab } from '../components/project/EnvTab';
import { OverviewTab } from '../components/project/OverviewTab';
import { ProjectBanners } from '../components/project/ProjectBanners';
import { ProjectHeader } from '../components/project/ProjectHeader';
import { SettingsTab } from '../components/project/SettingsTab';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../components/ui/tabs';

const TABS = [
  ['overview', 'Overview'],
  ['deployments', 'Deployments'],
  ['env', 'Environment variables'],
  ['settings', 'Settings'],
] as const;
const POLL_MS = 4000;
const PANEL = 'rounded-md focus-visible:ring-2 focus-visible:ring-ring';
const inFlight = (d: Deployment) => d.status === 'queued' || d.status === 'building' || d.status === 'publishing';

export default function ProjectDetail() {
  const { id = '' } = useParams();
  return <ProjectView key={id} id={id} />;
}

function ProjectView({ id }: { id: string }) {
  const location = useLocation();
  const [params, setParams] = useSearchParams();
  const notice = (location.state as { notice?: string } | null)?.notice;
  const tab = TABS.find(([value]) => value === params.get('tab'))?.[0] ?? 'overview';

  const project = useAsync(() => endpoints.project(id), [id]);
  const deployments = useAsync(() => endpoints.projectDeployments(id), [id]);
  const { reload: reloadProject } = project;
  const { reload: reloadDeployments, loading: deploymentsLoading } = deployments;
  const pending = (deployments.data ?? []).filter(inFlight).map((d) => d.id).join(',');
  const previousPending = useRef('');

  useEffect(() => {
    if (!pending || deploymentsLoading) return;
    const timer = setTimeout(reloadDeployments, POLL_MS);
    return () => clearTimeout(timer);
  }, [pending, deploymentsLoading, reloadDeployments]);

  useEffect(() => {
    const still = pending.split(',');
    const finished = previousPending.current.split(',').some((d) => d && !still.includes(d));
    previousPending.current = pending;
    if (finished) reloadProject();
  }, [pending, reloadProject]);

  const refresh = useCallback(() => { reloadProject(); reloadDeployments(); }, [reloadProject, reloadDeployments]);
  useIdleRefresh(!!pending || project.loading || deploymentsLoading, refresh);

  const p = project.data;
  if (!p) {
    return project.loading
      ? <Spinner label="Loading project…" />
      : <ErrorState message={project.error ?? 'Project not found.'} onRetry={project.reload} />;
  }

  return (
    <>
      <ProjectHeader project={p} />
      <ProjectBanners status={p.status} notice={notice} />
      {(project.error || (deployments.data && deployments.error)) && (
        <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">Could not refresh: {project.error || deployments.error}</p>
      )}
      <Tabs value={tab} activationMode="manual"
        onValueChange={(value) => setParams(value === 'overview' ? {} : { tab: value }, { state: location.state })}>
        <TabsList aria-label="Project sections" className="mb-4 flex h-auto w-full justify-start overflow-x-auto rounded-none border-b bg-transparent p-0">
          {TABS.map(([value, label]) => (
            <TabsTrigger key={value} value={value}
              className="shrink-0 rounded-none border-b-2 border-transparent py-2.5 focus-visible:ring-inset data-[state=active]:border-foreground data-[state=active]:bg-transparent data-[state=active]:shadow-none">
              {label}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="overview" className={PANEL}><OverviewTab project={p} deployments={deployments} /></TabsContent>
        <TabsContent value="deployments" className={PANEL}><DeploymentsTab project={p} deployments={deployments} /></TabsContent>
        <TabsContent value="env" className={PANEL}><EnvTab project={p} onRedeployed={reloadDeployments} /></TabsContent>
        <TabsContent value="settings" className={PANEL}><SettingsTab project={p} onSaved={(next) => { project.setData(next); reloadProject(); }} /></TabsContent>
      </Tabs>
    </>
  );
}
