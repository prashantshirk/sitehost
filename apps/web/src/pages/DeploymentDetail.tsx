import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { endpoints, errorMessage, streamLogs } from '../lib/api';
import { formatBytes, formatDate, formatDuration } from '../lib/format';
import type { Deployment } from '../lib/types';
import {
  btnDanger, btnSecondary, cardCls, ConfirmButton, DeploymentChip, ErrorState, Spinner, useAsync,
} from '../components/shared';

const STEPS = ['queued', 'building', 'publishing', 'success'] as const;

function Timeline({ d }: { d: Deployment }) {
  if (d.status === 'failed' || d.status === 'cancelled') {
    return (
      <ol className="flex flex-wrap items-center gap-2 text-sm" aria-label="Deployment progress">
        <li className="font-medium">Queued</li><li aria-hidden className="text-muted-foreground/50">→</li>
        <li className={`font-medium ${d.status === 'failed' ? 'text-red-600 dark:text-red-400' : 'text-muted-foreground'}`}>{d.status === 'failed' ? 'Failed' : 'Cancelled'}</li>
      </ol>
    );
  }
  const current = STEPS.indexOf(d.status);
  return (
    <ol className="flex flex-wrap items-center gap-2 text-sm" aria-label="Deployment progress">
      {STEPS.map((step, i) => (
        <li key={step} className="flex items-center gap-2">
          <span className={`flex items-center gap-1.5 capitalize ${i < current ? 'text-green-700 dark:text-green-400' : i === current ? 'font-semibold' : 'text-muted-foreground'}`}>
            <span aria-hidden className={`flex h-5 w-5 items-center justify-center rounded-full text-[11px] ring-1 ring-inset ${i < current ? 'bg-green-500/10 ring-green-600/20' : i === current ? 'bg-primary text-primary-foreground ring-foreground' : 'ring-border'}`}>
              {i < current ? '✓' : i + 1}
            </span>
            {step}
          </span>
          {i < STEPS.length - 1 && <span aria-hidden className="text-muted-foreground/50">→</span>}
        </li>
      ))}
    </ol>
  );
}

export default function DeploymentDetail() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  // Log state tagged with deployment id; switching deployments derives
  // empty lines instead of resetting state inside the effect.
  const [logState, setLogState] = useState<{ id: string; lines: string[]; error: string | null }>(
    { id: '', lines: [], error: null });
  const lines = useMemo(() => (logState.id === id ? logState.lines : []), [logState, id]);
  const logError = logState.id === id ? logState.error : null;
  const [streaming, setStreaming] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [actionBusy, setActionBusy] = useState(false);
  const logRef = useRef<HTMLPreElement>(null);

  useEffect(() => { setActionBusy(false); }, [id]);

  const deployment = useAsync(() => endpoints.deployment(id), [id]);
  const reloadDeployment = deployment.reload;
  const status = deployment.data?.status;
  const active = status === 'queued' || status === 'building' || status === 'publishing';

  // Poll while the deployment is in flight.
  useEffect(() => {
    if (!active) return;
    const t = setInterval(reloadDeployment, 3000);
    return () => clearInterval(t);
  }, [active, reloadDeployment]);

  // Load existing logs, then follow the SSE stream while active (or until done).
  useEffect(() => {
    const controller = new AbortController();
    let cancelled = false;
    (async () => {
      try {
        const { lines: existing } = await endpoints.deploymentLogs(id);
        if (!cancelled) setLogState({ id, lines: existing, error: null });
      } catch { /* stream may still deliver; surface only if both fail */ }
      if (cancelled) return;
      setStreaming(true);
      try {
        await streamLogs(id, (line) => {
          if (!cancelled) setLogState((prev) => {
            const cur = prev.id === id ? prev.lines : [];
            return cur[cur.length - 1] === line ? prev : { id, lines: [...cur, line], error: null };
          });
        }, controller.signal);
      } catch (e) {
        if (!cancelled && !(e instanceof DOMException && e.name === 'AbortError')) setLogState((prev) => ({ id, lines: prev.id === id ? prev.lines : [], error: errorMessage(e) }));
      } finally {
        if (!cancelled) { setStreaming(false); reloadDeployment(); }
      }
    })();
    return () => { cancelled = true; controller.abort(); };
  }, [id, reloadDeployment]);

  useEffect(() => {
    const el = logRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [lines]);

  if (deployment.loading && !deployment.data) return <Spinner label="Loading deployment…" />;
  if (deployment.error || !deployment.data) return <ErrorState message={deployment.error ?? 'Deployment not found.'} onRetry={deployment.reload} />;
  const d = deployment.data;

  const act = async (fn: () => Promise<Deployment>, goToNew = true) => {
    if (actionBusy) return;
    setActionBusy(true);
    setActionError(null);
    try {
      const next = await fn();
      if (goToNew && next.id !== d.id) {
        navigate(`/deployments/${next.id}`);
        return;
      }
      deployment.setData(next);
      setActionBusy(false);
    } catch (e) {
      setActionError(errorMessage(e));
      setActionBusy(false);
    }
  };

  return (
    <>
      <Link to={`/projects/${d.projectId}`} className="text-sm text-muted-foreground underline-offset-2 hover:underline">← Project</Link>
      <div className="mb-6 mt-2 flex flex-wrap items-start justify-between gap-4">
        <div>
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="font-mono text-2xl font-semibold tracking-tight">{d.id.slice(0, 8)}</h1>
            <DeploymentChip status={d.status} />
          </div>
          <p className="mt-1 text-sm capitalize text-muted-foreground">
            {d.source} · {d.framework}
            {d.branch && <> · <span className="font-mono normal-case">{d.branch}{d.commitSha ? ` @ ${d.commitSha.slice(0, 7)}` : ''}</span></>}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {active && (
            <ConfirmButton label="Cancel" confirmLabel="Yes, cancel" className={btnDanger}
              onConfirm={() => act(() => endpoints.cancelDeployment(id), false)} />
          )}
          {!active && (
            <>
              {d.status === 'success' ? (
                <>
                  <button type="button" disabled={actionBusy} className={btnSecondary} onClick={() => act(() => endpoints.redeploy(id))}>
                    {actionBusy ? 'Redeploying…' : 'Redeploy'}
                  </button>
                  <ConfirmButton label="Roll back to this" confirmLabel="Yes, roll back" className={btnSecondary} disabled={actionBusy}
                    onConfirm={() => act(() => endpoints.rollback(id))} />
                </>
              ) : (
                <button type="button" disabled={actionBusy} className={btnSecondary} onClick={() => {
                  if (d.source === 'github') {
                    act(() => endpoints.redeploy(id));
                  } else {
                    navigate(`/projects/${d.projectId}`, { state: { notice: 'Upload your ZIP file to retry this deployment.' } });
                  }
                }}>{actionBusy ? 'Retrying…' : 'Retry'}</button>
              )}
            </>
          )}
        </div>
      </div>

      {actionError && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">{actionError}</p>}
      {d.errorSummary && (
        <p className="mb-4 rounded-md bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-400 ring-1 ring-inset ring-red-600/20" role="alert">{d.errorSummary}</p>
      )}

      <section className={cardCls} aria-label="Status">
        <Timeline d={d} />
        <dl className="mt-5 grid gap-4 text-sm sm:grid-cols-4">
          {[['Status', d.status === 'success' ? 'Ready' : d.status], ['Environment', 'Production'],
            ['Branch', d.branch ?? '—'], ['Commit', d.commitSha ? d.commitSha.slice(0, 7) : '—'],
            ['Duration', formatDuration(d.startedAt ?? d.queuedAt, d.finishedAt)],
            ['Queued', formatDate(d.queuedAt)], ['Finished', formatDate(d.finishedAt)],
            ['Output size', formatBytes(d.outputBytes)]].map(([k, v]) => (
            <div key={k}><dt className="text-muted-foreground">{k}</dt><dd className="mt-0.5 font-medium capitalize">{v}</dd></div>
          ))}
        </dl>
      </section>

      <section className="mt-4 overflow-hidden rounded-md border border-neutral-800 bg-black" aria-label="Build logs">
        <div className="flex items-center justify-between border-b border-neutral-800 px-4 py-2.5">
          <h2 className="text-sm font-medium text-neutral-200">Logs</h2>
          <span className="text-xs text-muted-foreground" role="status">
            {streaming ? 'Streaming…' : active ? 'Waiting…' : 'Complete'}
          </span>
        </div>
        <pre ref={logRef}
          // Scrollable log region must be keyboard-focusable (WCAG 2.1.1).
          // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
          tabIndex={0} role="log" aria-label="Deployment log output"
          className="max-h-[480px] overflow-auto whitespace-pre-wrap break-words px-4 py-3 font-mono text-[13px] leading-relaxed text-neutral-200">
          {lines.length ? lines.join('\n') : logError ? '' : 'No log output yet.'}
        </pre>
        {logError && <p className="border-t border-neutral-800 px-4 py-2.5 text-sm text-red-300" role="alert">Log stream: {logError}</p>}
      </section>
    </>
  );
}
