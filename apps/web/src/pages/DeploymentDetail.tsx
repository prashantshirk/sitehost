import { useEffect, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { ExternalLink } from 'lucide-react';
import { endpoints, errorMessage } from '../lib/api';
import { formatBytes, formatDate } from '../lib/format';
import type { Deployment } from '../lib/types';
import {
  btnDanger, btnPrimary, btnSecondary, cardCls, ConfirmButton, DeploymentChip, EnvironmentBadge, ErrorState, Spinner, useAsync, useMounted,
} from '../components/shared';
import { LiveDuration } from '../components/deployment/LiveDuration';
import { LogViewer } from '../components/deployment/LogViewer';
import { Timeline } from '../components/deployment/Timeline';
import { useDeploymentLogs } from '../components/deployment/useDeploymentLogs';

export default function DeploymentDetail() {
  const { id = '' } = useParams();
  return <Detail key={id} id={id} />;
}

function Detail({ id }: { id: string }) {
  const navigate = useNavigate();
  const mounted = useMounted();
  const [actionError, setActionError] = useState<string | null>(null);
  const [actionBusy, setActionBusy] = useState(false);

  const deployment = useAsync(() => endpoints.deployment(id), [id]);
  const { reload, loading } = deployment;
  const status = deployment.data?.status;
  const active = status === 'queued' || status === 'building' || status === 'publishing';
  const logs = useDeploymentLogs(id, active, reload);

  useEffect(() => {
    if (!active || loading) return;
    const t = setTimeout(reload, 3000);
    return () => clearTimeout(t);
  }, [active, loading, reload]);

  const d = deployment.data;
  if (!d) {
    return loading
      ? <Spinner label="Loading deployment…" />
      : <ErrorState message={deployment.error ?? 'Deployment not found.'} onRetry={reload} />;
  }

  const act = async (fn: () => Promise<Deployment>, goToNew = true) => {
    if (actionBusy) return;
    setActionBusy(true);
    setActionError(null);
    try {
      const next = await fn();
      if (!mounted.current) return;
      if (goToNew && next.id !== d.id) {
        navigate(`/deployments/${next.id}`);
        return;
      }
      deployment.setData(next);
      reload();
    } catch (e) {
      setActionError(errorMessage(e));
    }
    setActionBusy(false);
  };

  const preview = d.environment === 'preview';
  const environment = preview ? 'Preview' : 'Production';
  const shortId = d.id.slice(0, 8);
  const title = d.commitMessage?.split('\n')[0];
  const canPromote = preview && d.source === 'github' && d.status === 'success';
  const canRedeploy = !active && (d.source === 'github' || (!preview && (d.status !== 'success' || !!d.rollbackable)));

  return (
    <>
      <Link to={`/projects/${d.projectId}`} className="text-sm text-muted-foreground underline-offset-2 hover:underline">← {d.projectName || 'Project'}</Link>
      <div className="mb-6 mt-2 flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-3">
            <h1 className={`min-w-0 break-words text-2xl font-semibold tracking-tight ${title ? '' : 'font-mono'}`}>{title || shortId}</h1>
            <DeploymentChip status={d.status} />
            <EnvironmentBadge environment={d.environment} />
          </div>
          <p className="mt-1 break-words text-sm text-muted-foreground">
            {title && <><span className="font-mono">{shortId}</span> · </>}
            <span className="capitalize">{d.source}</span> · {d.framework}
            {d.branch && <> · <span className="font-mono">{d.branch}{d.commitSha ? ` @ ${d.commitSha.slice(0, 7)}` : ''}</span></>}
            {d.commitAuthor && <> · {d.commitAuthor}</>}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {d.url && (
            <a href={d.url} target="_blank" rel="noreferrer" className={btnPrimary}>
              Visit <ExternalLink className="h-3.5 w-3.5" aria-hidden />
            </a>
          )}
          {canPromote && (
            <ConfirmButton label="Promote to production" confirmLabel="Yes, promote" className={btnSecondary} disabled={actionBusy}
              onConfirm={() => act(() => endpoints.promoteDeployment(id))} />
          )}
          {d.rollbackable && !d.url && (
            <ConfirmButton label="Instant rollback" confirmLabel="Yes, roll back" className={btnSecondary} disabled={actionBusy}
              onConfirm={() => act(() => endpoints.rollback(id))} />
          )}
          {canRedeploy && (d.status === 'success' ? (
            <button type="button" disabled={actionBusy} className={btnSecondary} onClick={() => act(() => endpoints.redeploy(id))}>
              {actionBusy ? 'Working…' : 'Redeploy'}
            </button>
          ) : (
            <button type="button" disabled={actionBusy} className={btnSecondary} onClick={() => {
              if (d.source === 'github') act(() => endpoints.redeploy(id));
              else navigate(`/projects/${d.projectId}`, { state: { notice: 'Upload your ZIP file to retry this deployment.' } });
            }}>{actionBusy ? 'Retrying…' : 'Retry'}</button>
          ))}
          {(d.status === 'queued' || d.status === 'building') && (
            <ConfirmButton label="Cancel" confirmLabel="Yes, cancel" className={btnDanger} disabled={actionBusy}
              onConfirm={() => act(() => endpoints.cancelDeployment(id), false)} />
          )}
        </div>
      </div>

      {actionError && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">{actionError}</p>}
      {deployment.error && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">Could not refresh: {deployment.error}</p>}
      {d.errorSummary && (
        <p className="mb-4 break-words rounded-md bg-red-500/10 px-3 py-2 text-sm text-red-600 ring-1 ring-inset ring-red-600/20 dark:text-red-400" role="alert">{d.errorSummary}</p>
      )}

      <section className={cardCls} aria-label="Status">
        <Timeline d={d} />
        <dl className="mt-5 grid grid-cols-2 gap-4 text-sm sm:grid-cols-4">
          {([['Status', d.status === 'success' ? 'Ready' : d.status], ['Environment', environment],
            ['Branch', d.branch ?? '—'], ['Commit', d.commitSha ? d.commitSha.slice(0, 7) : '—'],
            ['Duration', <LiveDuration key="duration" start={d.startedAt ?? d.queuedAt} end={d.finishedAt} live={active} />],
            ['Queued', formatDate(d.queuedAt)], ['Finished', formatDate(d.finishedAt)],
            ['Output size', formatBytes(d.outputBytes)]] as const).map(([k, v]) => (
            <div key={k} className="min-w-0">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className={`mt-0.5 break-words font-medium ${k === 'Status' ? 'capitalize' : ''}`}>{v}</dd>
            </div>
          ))}
        </dl>
      </section>

      <LogViewer deploymentId={d.id} lines={logs.lines} error={logs.error} failed={d.status === 'failed'}
        status={logs.streaming ? 'Streaming…' : active ? 'Waiting…' : 'Complete'} />
    </>
  );
}
