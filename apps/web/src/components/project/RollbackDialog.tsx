import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { endpoints, errorMessage } from '../../lib/api';
import { timeAgo } from '../../lib/format';
import type { Deployment } from '../../lib/types';
import { btnPrimary, btnSecondary, useMounted } from '../shared';
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '../ui/dialog';

type Released = Deployment & { releaseId?: string };

export function RollbackDialog({ deployments, currentId }: { deployments: Released[]; currentId: string }) {
  const navigate = useNavigate();
  const mounted = useMounted();
  const [open, setOpen] = useState(false);
  const [selected, setSelected] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const candidates = deployments.filter((d) => d.rollbackable === true && d.id !== currentId && (!d.releaseId || d.releaseId === d.id));

  const change = (next: boolean) => {
    setOpen(next);
    setSelected(null);
    setError(null);
  };

  const confirm = async () => {
    if (!selected) return;
    setBusy(true);
    setError(null);
    try {
      const next = await endpoints.rollback(selected);
      if (mounted.current) navigate(`/deployments/${next.id}`);
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={change}>
      <DialogTrigger asChild>
        <button type="button" className={btnSecondary}>Instant rollback</button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] w-[calc(100%-2rem)] grid-cols-[minmax(0,1fr)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Instant rollback</DialogTitle>
          <DialogDescription>Choose an earlier deployment to serve in production.</DialogDescription>
        </DialogHeader>
        {candidates.length === 0
          ? <p className="text-sm text-muted-foreground">No earlier deployments are available to roll back to.</p>
          : (
            <fieldset className="max-h-72 divide-y divide-border overflow-y-auto rounded-md border" disabled={busy}>
              <legend className="sr-only">Deployment to roll back to</legend>
              {candidates.map((d) => (
                <label key={d.id} className="flex cursor-pointer items-start gap-3 px-3 py-2.5 text-sm hover:bg-muted/40">
                  <input type="radio" name="rollback-target" className="mt-1 accent-foreground"
                    checked={selected === d.id} onChange={() => setSelected(d.id)} />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium">{d.commitMessage?.split('\n')[0] || `${d.source} deployment`}</span>
                    <span className="block truncate font-mono text-xs text-muted-foreground">
                      {[d.commitSha?.slice(0, 7) ?? d.id.slice(0, 8), d.branch].filter(Boolean).join(' · ')}
                    </span>
                  </span>
                  <span className="shrink-0 text-xs text-muted-foreground">{timeAgo(d.createdAt)}</span>
                </label>
              ))}
            </fieldset>
          )}
        {error && <p className="text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
        <div className="flex justify-end gap-2">
          <DialogClose asChild><button type="button" className={btnSecondary}>Cancel</button></DialogClose>
          <button type="button" className={btnPrimary} disabled={!selected || busy} onClick={confirm}>
            {busy ? 'Rolling back…' : 'Confirm rollback'}
          </button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
