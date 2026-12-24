import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { LayoutGrid, List } from 'lucide-react';
import { btnPrimary, EmptyState, ErrorState, inputCls, PageHeader, Spinner } from '../components/shared';
import { ProjectCard, type ProjectView } from '../components/ProjectCard';
import { useProjectFeed } from '../components/shell/useProjectFeed';

const VIEW_KEY = 'shp_projects_view';

function storedView(): ProjectView {
  try { return localStorage.getItem(VIEW_KEY) === 'list' ? 'list' : 'grid'; }
  catch { return 'grid'; }
}

export default function Projects() {
  const { projects, deployments, reload } = useProjectFeed();
  const [query, setQuery] = useState('');
  const [status, setStatus] = useState('all');
  const [sort, setSort] = useState('activity');
  const [view, setView] = useState(storedView);
  const data = projects.data;
  const recent = useMemo(() => deployments.data ?? [], [deployments.data]);

  const filtered = useMemo(() => {
    const activity = (id: string, updatedAt: string) => {
      const last = recent.find((d) => d.projectId === id)?.createdAt;
      return last && last > updatedAt ? last : updatedAt;
    };
    return (data ?? [])
      .filter((p) =>
        p.status !== 'deleted' &&
        (status === 'all' || p.status === status) &&
        (`${p.name} ${p.slug} ${p.framework}`.toLowerCase().includes(query.toLowerCase())))
      .sort((a, b) => sort === 'name'
        ? a.name.localeCompare(b.name)
        : activity(b.id, b.updatedAt).localeCompare(activity(a.id, a.updatedAt)));
  }, [data, recent, query, status, sort]);

  const chooseView = (next: ProjectView) => {
    setView(next);
    try { localStorage.setItem(VIEW_KEY, next); }
    catch { return; }
  };

  const [seen, setSeen] = useState(false);
  if (!seen && (deployments.data || deployments.error)) setSeen(true);
  const ready = data && (seen || deployments.data || deployments.error);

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
        <div className="flex gap-3">
          <div className="flex-1">
            <label htmlFor="project-status" className="sr-only">Filter by status</label>
            <select id="project-status" className={inputCls} value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="all">All statuses</option>
              <option value="active">Active</option>
              <option value="paused">Paused</option>
              <option value="suspended">Suspended</option>
            </select>
          </div>
          <div className="flex-1">
            <label htmlFor="project-sort" className="sr-only">Sort projects</label>
            <select id="project-sort" className={inputCls} value={sort} onChange={(e) => setSort(e.target.value)}>
              <option value="activity">Last activity</option>
              <option value="name">Name</option>
            </select>
          </div>
          <div className="flex shrink-0 gap-0.5 rounded-md border p-0.5" role="group" aria-label="Layout">
            {([['grid', 'Grid view', LayoutGrid], ['list', 'List view', List]] as const).map(([value, label, Icon]) => (
              <button key={value} type="button" aria-label={label} aria-pressed={view === value} onClick={() => chooseView(value)}
                className="flex w-8 items-center justify-center rounded-sm text-muted-foreground aria-pressed:bg-accent aria-pressed:text-foreground">
                <Icon className="h-4 w-4" aria-hidden />
              </button>
            ))}
          </div>
        </div>
      </div>
      {ready && (projects.error || deployments.error) && (
        <p className="mb-4 text-sm text-muted-foreground" role="status">
          {deployments.data ? 'Could not refresh. Showing the last loaded data.' : 'Deployment activity could not be loaded.'}
        </p>
      )}
      {!ready ? (projects.error ? <ErrorState message={projects.error} onRetry={reload} /> : <Spinner label="Loading projects…" />)
        : filtered.length === 0 ? (
          <EmptyState title={data.length ? 'No projects match' : 'No projects yet'}
            body={data.length ? 'Try a different search or status filter.' : 'Create a project to deploy your first static site.'}
            action={!data.length ? <Link to="/projects/new" className={btnPrimary}>New project</Link> : undefined} />
        ) : (
          <ul className={view === 'list' ? 'grid gap-3' : 'grid gap-4 sm:grid-cols-2 lg:grid-cols-3'}>
            {filtered.map((p) => <ProjectCard key={p.id} project={p} deployments={deployments.data} view={view} />)}
          </ul>
        )}
    </>
  );
}
