import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { errorMessage } from '../lib/api';
import type { DeploymentEnvironment, DeploymentStatus, ProjectStatus } from '../lib/types';
import { Badge } from './ui/badge';
import { Skeleton } from './ui/skeleton';
import { formatDuration, timeAgo } from '../lib/format';
import { ExternalLink, GitBranch } from 'lucide-react';

export function useAsync<T>(fn: () => Promise<T>, deps: unknown[] = []) {
  // Result is tagged with the request key it belongs to; loading/error are
  // derived, so the effect never setStates synchronously.
  const [result, setResult] = useState<{ key: unknown[]; data: T | null; error: string | null }>(
    { key: [], data: null, error: null });
  const [nonce, setNonce] = useState(0);
  const fnRef = useRef(fn);
  useEffect(() => { fnRef.current = fn; });
  const key = [nonce, ...deps];
  const settled = result.key.length === key.length && result.key.every((v, i) => Object.is(v, key[i]));
  useEffect(() => {
    let cancelled = false;
    const requestKey = [nonce, ...deps];
    fnRef.current()
      .then((d) => { if (!cancelled) setResult({ key: requestKey, data: d, error: null }); })
      .catch((e) => { if (!cancelled) setResult((prev) => ({ key: requestKey, data: prev.data, error: errorMessage(e) })); });
    return () => { cancelled = true; };
    // deps is caller-supplied and spread by design; fn is read via ref.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [nonce, ...deps]);
  const reload = useCallback(() => setNonce((n) => n + 1), []);
  const setData = useCallback((d: T | null | ((prev: T | null) => T | null)) => {
    setResult((prev) => ({ ...prev, data: typeof d === 'function' ? (d as (p: T | null) => T | null)(prev.data) : d }));
  }, []);
  return {
    data: result.data,
    error: settled ? result.error : null,
    loading: !settled,
    reload,
    setData,
  };
}

const IDLE_MS = 60_000;

export function useIdleRefresh(busy: boolean, reload: () => void) {
  useEffect(() => {
    if (busy) return;
    const t = setInterval(() => { if (document.visibilityState !== 'hidden') reload(); }, IDLE_MS);
    return () => clearInterval(t);
  }, [busy, reload]);
}

export function useMounted() {
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  return mounted;
}

export const btnPrimary = 'inline-flex items-center justify-center gap-2 rounded-md bg-primary h-9 px-4 text-sm font-medium text-primary-foreground transition hover:bg-primary/90 disabled:cursor-not-allowed disabled:opacity-50';
export const btnSecondary = 'inline-flex items-center justify-center gap-2 rounded-md border border-input bg-background h-9 px-4 text-sm font-medium text-foreground transition hover:bg-accent disabled:cursor-not-allowed disabled:opacity-50';
export const btnDanger = 'inline-flex items-center justify-center gap-2 rounded-md border border-input bg-background h-9 px-4 text-sm font-medium text-red-600 dark:text-red-400 transition hover:bg-red-500/10 disabled:cursor-not-allowed disabled:opacity-50';
export const inputCls = 'flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm text-foreground placeholder:text-muted-foreground focus:border-ring';
export const labelCls = 'block text-sm font-medium text-foreground mb-1.5';
export const cardCls = 'rounded-md border bg-card text-card-foreground p-5 transition-colors hover:border-foreground/30';

export function PageHeader({ title, description, action }: { title: string; description?: string; action?: ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
        {description && <p className="mt-1 text-sm text-muted-foreground">{description}</p>}
      </div>
      {action}
    </div>
  );
}

export function Spinner({ label = 'Loading…' }: { label?: string }) {
  return (
    <div className="space-y-3 py-4" role="status" aria-label={label}>
      <Skeleton className="h-8 w-48" />
      <Skeleton className="h-24 w-full" />
      <Skeleton className="h-24 w-full" />
      <span className="sr-only">{label}</span>
    </div>
  );
}

export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div className="rounded-md border border-red-600/30 bg-red-500/10 p-5" role="alert">
      <p className="text-sm font-medium text-red-600 dark:text-red-400 dark:text-red-400">Could not load this.</p>
      <p className="mt-1 text-sm text-red-600 dark:text-red-400">{message}</p>
      {onRetry && <button type="button" onClick={onRetry} className={`${btnSecondary} mt-3`}>Try again</button>}
    </div>
  );
}

export function EmptyState({ title, body, action }: { title: string; body?: string; action?: ReactNode }) {
  return (
    <div className="rounded-md border border-dashed border-input bg-card px-5 py-10 text-center">
      <p className="font-medium">{title}</p>
      {body && <p className="mx-auto mt-1 max-w-md text-sm text-muted-foreground">{body}</p>}
      {action && <div className="mt-4">{action}</div>}
    </div>
  );
}

const deploymentVariant: Record<DeploymentStatus, 'secondary' | 'warning' | 'info' | 'success' | 'error'> = {
  queued: 'secondary', building: 'warning', publishing: 'info',
  success: 'success', failed: 'error', cancelled: 'secondary',
};
const deploymentDot: Record<DeploymentStatus, string> = {
  queued: 'bg-neutral-400', building: 'bg-amber-500 animate-pulse', publishing: 'bg-blue-500 animate-pulse',
  success: 'bg-green-500', failed: 'bg-red-500', cancelled: 'bg-neutral-400',
};
export function StatusDot({ status }: { status: DeploymentStatus }) {
  return <span className={`h-2 w-2 shrink-0 rounded-full ${deploymentDot[status] ?? deploymentDot.queued}`} aria-hidden />;
}
export function DeploymentChip({ status }: { status: DeploymentStatus }) {
  const label = status === 'success' ? 'Ready' : status;
  return <Badge variant={deploymentVariant[status] ?? 'secondary'}><StatusDot status={status} />{label}</Badge>;
}
const projectVariant: Record<ProjectStatus, 'success' | 'warning' | 'secondary' | 'error'> = {
  active: 'success', paused: 'warning', deleted: 'secondary', suspended: 'error',
};
export function ProjectChip({ status }: { status: ProjectStatus }) {
  return <Badge variant={projectVariant[status] ?? 'secondary'}>{status}</Badge>;
}

export function UsageBar({ used, limit, label }: { used: number; limit: number; label: string }) {
  const pct = limit > 0 ? Math.min(100, Math.round((used / limit) * 100)) : 0;
  return (
    <div>
      <div className="h-2 overflow-hidden rounded-full bg-muted" role="progressbar" aria-label={label} aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
        <div className={`h-full rounded-full ${pct >= 90 ? 'bg-red-500' : pct >= 70 ? 'bg-amber-500' : 'bg-foreground'}`} style={{ width: `${pct}%` }} />
      </div>
      <p className="mt-1.5 text-xs text-muted-foreground">{pct}% used</p>
    </div>
  );
}

export function ConfirmButton({ label, confirmLabel, onConfirm, className = btnDanger, disabled }: {
  label: string; confirmLabel: string; onConfirm: () => Promise<void> | void; className?: string; disabled?: boolean;
}) {
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  if (!confirming) {
    return <button type="button" disabled={disabled} className={className} onClick={() => setConfirming(true)}>{label}</button>;
  }
  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <button type="button" disabled={busy || disabled} className={className}
        onClick={async () => { setBusy(true); try { await onConfirm(); } finally { setBusy(false); setConfirming(false); } }}>
        {busy ? 'Working…' : confirmLabel}
      </button>
      <button type="button" disabled={busy} className={btnSecondary} onClick={() => setConfirming(false)}>Keep</button>
    </span>
  );
}

export function EnvironmentBadge({ environment }: { environment?: DeploymentEnvironment }) {
  return environment === 'preview'
    ? <Badge variant="secondary">Preview</Badge>
    : <Badge variant="outline">Production</Badge>;
}

export function DeploymentRow({ d, showProject }: { d: import('../lib/types').Deployment; showProject?: boolean }) {
  const message = d.commitMessage?.split('\n')[0];
  const sha = d.commitSha?.slice(0, 7);
  return (
    <li className="group flex flex-wrap items-center gap-x-4 gap-y-1 px-5 py-3.5 transition-colors hover:bg-muted/40">
      <StatusDot status={d.status} />
      <div className="min-w-0 flex-1">
        <Link to={`/deployments/${d.id}`} className="block truncate text-sm font-medium hover:underline">
          {message || (sha ? <span className="font-mono">{sha}</span> : <span className="capitalize">{d.source} deployment</span>)}
          <span className="ml-2 font-mono text-xs font-normal text-muted-foreground">{d.id.slice(0, 8)}</span>
        </Link>
        <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
          <span className="capitalize">{d.status === 'success' ? 'Ready' : d.status}</span>
          <EnvironmentBadge environment={d.environment} />
          {message && sha && <span className="font-mono">{sha}</span>}
          {d.branch && (
            <span className="flex min-w-0 items-center gap-1">
              <GitBranch className="h-3 w-3 shrink-0" aria-hidden /><span className="truncate font-mono">{d.branch}</span>
            </span>
          )}
          {showProject && <Link to={`/projects/${d.projectId}`} className="max-w-full truncate hover:underline">{d.projectName || 'Project'}</Link>}
          {d.url && (
            <a href={d.url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-medium text-foreground hover:underline">
              Visit <ExternalLink className="h-3 w-3" aria-hidden />
            </a>
          )}
        </div>
      </div>
      <div className="ml-auto text-right text-xs text-muted-foreground">
        <p>{timeAgo(d.createdAt)}</p>
        <p className="font-mono">{formatDuration(d.startedAt ?? d.queuedAt, d.finishedAt)}</p>
      </div>
      {d.errorSummary && <p className="w-full break-words text-sm text-red-600 dark:text-red-400">{d.errorSummary}</p>}
    </li>
  );
}
