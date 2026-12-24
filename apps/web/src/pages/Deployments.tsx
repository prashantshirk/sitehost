import { useEffect, useMemo, useRef } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { endpoints } from '../lib/api';
import {
  btnPrimary, btnSecondary, DeploymentRow, EmptyState, ErrorState, inputCls, PageHeader, Spinner, useAsync, useIdleRefresh,
} from '../components/shared';

const STATUSES = [
  ['queued', 'Queued'], ['building', 'Building'], ['publishing', 'Publishing'],
  ['success', 'Ready'], ['failed', 'Failed'], ['cancelled', 'Cancelled'],
] as const;

export default function Deployments() {
  const { data, error, loading, reload } = useAsync(() => endpoints.deployments());
  const [params, setParams] = useSearchParams();
  const searchRef = useRef<HTMLInputElement>(null);
  const q = params.get('q') ?? '';
  const status = params.get('status') ?? '';
  const environment = params.get('environment') ?? '';
  const project = params.get('project') ?? '';

  const active = data?.some((d) => d.status === 'queued' || d.status === 'building' || d.status === 'publishing');
  useEffect(() => {
    if (!active || loading) return;
    const t = setTimeout(reload, 4000);
    return () => clearTimeout(t);
  }, [active, loading, reload]);

  useIdleRefresh(loading || !!active, reload);

  useEffect(() => {
    const el = searchRef.current;
    if (el && el !== document.activeElement) el.value = q;
  }, [q]);

  const projects = useMemo(
    () => [...new Map((data ?? []).map((d) => [d.projectId, d.projectName || d.projectId.slice(0, 8)]))]
      .sort((a, b) => a[1].localeCompare(b[1])),
    [data]);

  const needle = q.trim().toLowerCase();
  const shown = (data ?? []).filter((d) =>
    (!status || d.status === status)
    && (!environment || (d.environment ?? 'production') === environment)
    && (!project || d.projectId === project)
    && (!needle || [d.commitMessage, d.branch, d.commitSha, d.projectName].some((v) => v?.toLowerCase().includes(needle))));

  const set = (key: string, value: string) => setParams((prev) => {
    const next = new URLSearchParams(prev);
    if (value) next.set(key, value); else next.delete(key);
    return next;
  }, { replace: true });

  return (
    <>
      <PageHeader title="Deployments" description="The latest 100 deployments across your projects." />
      {!data ? (loading ? <Spinner label="Loading deployments…" /> : <ErrorState message={error ?? 'No data.'} onRetry={reload} />)
        : !data.length ? (
          <EmptyState title="No deployments yet" body="Create a project and deploy your first site."
            action={<Link to="/projects/new" className={btnPrimary}>New project</Link>} />
        ) : (
          <>
            {error && <p className="mb-3 text-sm text-red-600 dark:text-red-400" role="alert">Could not refresh: {error}</p>}
            <div className="mb-4 grid gap-2 sm:grid-cols-2 lg:grid-cols-[minmax(0,1fr)_repeat(3,11rem)]">
              <input ref={searchRef} type="search" defaultValue={q} onChange={(e) => set('q', e.target.value)}
                aria-label="Search deployments" placeholder="Search commit, branch, SHA, project…" className={inputCls} />
              <select value={status} onChange={(e) => set('status', e.target.value)} aria-label="Filter by status" className={inputCls}>
                <option value="">All statuses</option>
                {STATUSES.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
              </select>
              <select value={environment} onChange={(e) => set('environment', e.target.value)} aria-label="Filter by environment" className={inputCls}>
                <option value="">All environments</option>
                <option value="production">Production</option>
                <option value="preview">Preview</option>
              </select>
              <select value={project} onChange={(e) => set('project', e.target.value)} aria-label="Filter by project" className={inputCls}>
                <option value="">All projects</option>
                {projects.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
                {project && !projects.some(([id]) => id === project) && <option value={project}>{project.slice(0, 8)}</option>}
              </select>
            </div>
            {shown.length ? (
              <ul className="divide-y divide-border rounded-md border bg-card">
                {shown.map((d) => <DeploymentRow key={d.id} d={d} showProject />)}
              </ul>
            ) : (
              <EmptyState title="No deployments match" body="Try a different search or filter."
                action={<button type="button" className={btnSecondary} onClick={() => setParams({}, { replace: true })}>Clear filters</button>} />
            )}
          </>
        )}
    </>
  );
}
