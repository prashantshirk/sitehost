import { endpoints, errorMessage } from '../lib/api';
import { formatDate } from '../lib/format';
import { btnSecondary, EmptyState, ErrorState, PageHeader, Spinner, useAsync } from '../components/shared';
import { useState } from 'react';
import { toast } from '../components/ui/sonner';
import { NOTIFICATIONS_CHANGED } from '../components/shell/events';

export default function Notifications() {
  const { data, error, reload, setData } = useAsync(() => endpoints.notifications());
  const [actionError, setActionError] = useState<string | null>(null);
  const unread = data?.filter((n) => !n.read).length ?? 0;
  const [busy, setBusy] = useState(false);

  const markRead = async (ids: string[]) => {
    setActionError(null);
    setBusy(true);
    const results = await Promise.allSettled(ids.map((id) => endpoints.markNotificationRead(id)));
    const done = new Set(ids.filter((_, i) => results[i].status === 'fulfilled'));
    const failures = results.filter((r) => r.status === 'rejected');
    setBusy(false);
    if (done.size) {
      setData((prev) => prev?.map((n) => (done.has(n.id) ? { ...n, read: true } : n)) ?? prev);
      window.dispatchEvent(new Event(NOTIFICATIONS_CHANGED));
    }
    if (!failures.length) toast(ids.length === 1 ? 'Notification marked read' : 'All notifications marked read');
    else {
      const reason = errorMessage(failures[0].reason);
      setActionError(ids.length === 1 ? reason : `${failures.length} of ${ids.length} could not be marked as read: ${reason}`);
    }
  };
  const markAll = () => markRead(data?.filter((n) => !n.read).map((n) => n.id) ?? []);

  return (
    <>
      <PageHeader title="Notifications" description={data ? (unread ? `${unread} unread` : 'All caught up.') : undefined}
        action={unread > 0 ? <button type="button" className={btnSecondary} disabled={busy} onClick={markAll}>Mark all as read</button> : undefined} />
      {actionError && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">{actionError}</p>}
      {!data ? (error ? <ErrorState message={error} onRetry={reload} /> : <Spinner label="Loading notifications…" />)
        : !data.length ? <EmptyState title="No notifications" body="Deployment results and account notices will appear here." />
        : (
          <ul className="divide-y divide-border rounded-md border border-border bg-card">
            {data.map((n) => (
              <li key={n.id} className={`px-5 py-4 ${n.read ? '' : 'bg-green-500/10'}`}>
                <div className="flex flex-wrap items-start gap-3">
                  {!n.read && <span className="mt-1.5 h-2 w-2 shrink-0 rounded-full bg-foreground" aria-label="Unread" />}
                  <div className="min-w-0 flex-1">
                    <p className="font-medium">{n.title}</p>
                    {n.body && <p className="mt-0.5 text-sm text-muted-foreground">{n.body}</p>}
                    <p className="mt-1 text-xs text-muted-foreground">{n.type} · {formatDate(n.createdAt)}</p>
                  </div>
                  {!n.read && (
                    <button type="button" className={btnSecondary} disabled={busy} onClick={() => markRead([n.id])}>Mark read</button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}
    </>
  );
}
