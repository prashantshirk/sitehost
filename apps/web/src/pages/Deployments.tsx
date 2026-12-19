import { Link } from 'react-router-dom';
import { endpoints } from '../lib/api';
import { btnPrimary, DeploymentRow, EmptyState, ErrorState, PageHeader, Spinner, useAsync } from '../components/shared';

export default function Deployments() {
  const { data, error, loading, reload } = useAsync(async () => {
    const projects = await endpoints.projects();
    const lists = await Promise.all(projects.map((p) => endpoints.projectDeployments(p.id).catch(() => [])));
    return lists.flat().sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  });
  return (
    <>
      <PageHeader title="Deployments" description="Every deployment across your projects." />
      {loading ? <Spinner label="Loading deployments…" />
        : error ? <ErrorState message={error} onRetry={reload} />
        : !data?.length ? (
          <EmptyState title="No deployments yet" body="Create a project and deploy your first site."
            action={<Link to="/projects/new" className={btnPrimary}>New project</Link>} />
        ) : (
          <ul className="divide-y divide-border rounded-md border bg-card">
            {data.map((d) => <DeploymentRow key={d.id} d={d} showProject />)}
          </ul>
        )}
    </>
  );
}
