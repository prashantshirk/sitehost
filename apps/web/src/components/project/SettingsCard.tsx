import { useState, type FormEvent, type ReactNode } from 'react';
import { endpoints, errorMessage } from '../../lib/api';
import type { CreateProjectInput, Project } from '../../lib/types';
import { btnPrimary } from '../shared';
import { toast } from '../ui/sonner';

export function useProjectSave(projectId: string, onSaved: (p: Project) => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const save = async (patch: Partial<CreateProjectInput>) => {
    setBusy(true);
    setError(null);
    try {
      onSaved(await endpoints.updateProject(projectId, patch));
      toast('Settings saved');
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  return { busy, error, save };
}

export function SettingsCard({ title, description, error, busy, onSubmit, children }: {
  title: string; description: string; error?: string | null; busy?: boolean;
  onSubmit?: (data: FormData) => void; children: ReactNode;
}) {
  const body = (
    <>
      <div className="p-5">
        <h2 className="font-semibold">{title}</h2>
        <p className="mb-4 mt-1 text-sm text-muted-foreground">{description}</p>
        {children}
        {error && <p className="mt-3 text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
      </div>
      {onSubmit && (
        <div className="flex justify-end border-t bg-muted/40 px-5 py-3">
          <button type="submit" disabled={busy} className={btnPrimary} aria-label={`Save ${title.toLowerCase()}`}>{busy ? 'Saving…' : 'Save'}</button>
        </div>
      )}
    </>
  );
  return (
    <section className="overflow-hidden rounded-md border bg-card" aria-label={title}>
      {onSubmit
        ? <form onSubmit={(e: FormEvent<HTMLFormElement>) => { e.preventDefault(); onSubmit(new FormData(e.currentTarget)); }}>{body}</form>
        : body}
    </section>
  );
}
