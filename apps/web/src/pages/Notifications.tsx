import { endpoints, errorMessage } from '../lib/api';
import { formatDate } from '../lib/format';
import { btnSecondary, EmptyState, ErrorState, PageHeader, Spinner, useAsync } from '../components/shared';
import { useState } from 'react';
import { toast } from '../components/ui/sonner';

export default function Notifications() {
  const { data, error, loading, reload, setData } = useAsync(() => endpoints.notifications());
  const [actionError, setActionError] = useState<string | null>(null);
  const unread = data?.filter((n) => !n.read).length ?? 0;

  const markRead = async (id: string) => {
    setActionError(null);
    try {
      await endpoints.markNotificationRead(id);
      setData((prev) => prev?.map((n) => (n.id === id ? { ...n, read: true } : n)) ?? prev); toast('Notification marked read');
    } catch (e) { setActionError(errorMessage(e)); }
  };
  const markAll = async () => {
    for (const n of data?.filter((x) => !x.read) ?? []) await markRead(n.id);
  };

  return (
    <>
      <PageHeader title="Notifications" description={unread ? `${unread} unread` : 'All caught up.'}
        action={unread > 0 ? <button type="button" className={btnSecondary} onClick={markAll}>Mark all read</button> : undefined} />
      {actionError && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">{actionError}</p>}
      {loading ? <Spinner label="Loading notifications…" />
        : error ? <ErrorState message={error} onRetry={reload} />
        : !data?.length ? <EmptyState title="No notifications" body="Deployment results and account notices will appear here." />
        : (
          <ul className="divide-y divide-border rounded-md border border-border bg-card">
            {data.map((n) => (
              <li key={n.id} className={`px-5 py-4 ${n.read ? '' : 'bg-green-500/10/40'}`}>
                <div className="flex flex-wrap items-start gap-3">
                  {!n.read && <span className="mt-1.5 h-2 w-2 shrink-0 rounded-full bg-foreground" aria-label="Unread" />}
                  <div className="min-w-0 flex-1">
                    <p className="font-medium">{n.title}</p>
                    {n.body && <p className="mt-0.5 text-sm text-muted-foreground">{n.body}</p>}
                    <p className="mt-1 text-xs text-muted-foreground">{n.type} · {formatDate(n.createdAt)}</p>
                  </div>
                  {!n.read && (
                    <button type="button" className={btnSecondary} onClick={() => markRead(n.id)}>Mark read</button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}
    </>
  );
}
