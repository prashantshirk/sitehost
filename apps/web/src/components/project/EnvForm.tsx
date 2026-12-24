import { useState, type ChangeEvent, type ClipboardEvent, type FormEvent } from 'react';
import { X } from 'lucide-react';
import { endpoints, errorMessage } from '../../lib/api';
import { parseEnv } from '../../lib/envParse';
import { btnPrimary, btnSecondary, inputCls, labelCls } from '../shared';

interface Row { uid: number; key: string; value: string; error?: string; }

let nextUid = 0;
const newRow = (key = '', value = ''): Row => ({ uid: nextUid++, key, value });

export function EnvForm({ projectId, onSaved }: { projectId: string; onSaved: (count: number) => Promise<void> }) {
  const [rows, setRows] = useState<Row[]>(() => [newRow()]);
  const [skipped, setSkipped] = useState<string[]>([]);
  const [failed, setFailed] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);

  const update = (uid: number, patch: Partial<Row>) =>
    setRows((prev) => prev.map((r) => (r.uid === uid ? { ...r, ...patch, error: undefined } : r)));

  const fill = (text: string, replacedUid?: number) => {
    const parsed = parseEnv(text);
    setSkipped(parsed.skipped);
    if (!parsed.entries.length) return;
    setRows((prev) => {
      const next = prev.filter((r) => (r.value || (r.key && r.uid !== replacedUid)));
      for (const { key, value } of parsed.entries) {
        const at = next.findIndex((r) => r.key.trim() === key);
        if (at >= 0) next[at] = { ...next[at], value, error: undefined };
        else next.push(newRow(key, value));
      }
      return next;
    });
  };

  const paste = (uid: number) => (e: ClipboardEvent<HTMLInputElement>) => {
    const text = e.clipboardData.getData('text');
    if (!text.includes('=')) return;
    e.preventDefault();
    fill(text, uid);
  };

  const importFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const input = e.target;
    const file = input.files?.[0];
    if (!file) return;
    fill(await file.text());
    input.value = '';
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const batch = [...new Map(rows.filter((r) => r.key.trim()).map((r) => [r.key.trim(), r])).entries()];
    if (!batch.length) return;
    setBusy(true);
    setFailed([]);
    const errors: Row[] = [];
    for (const [key, row] of batch) {
      try { await endpoints.putEnvVar(projectId, key, row.value); }
      catch (err) { errors.push({ ...row, error: errorMessage(err) }); }
    }
    setRows(errors.length ? errors : [newRow()]);
    setFailed(errors.map((r) => r.key.trim()));
    setSkipped([]);
    if (errors.length < batch.length) await onSaved(batch.length - errors.length);
    setBusy(false);
  };

  return (
    <form onSubmit={submit} className="space-y-3 border-t p-5" aria-label="Add environment variables">
      {rows.map((row, i) => {
        const suffix = i ? ` ${i + 1}` : '';
        return (
          <div key={row.uid}>
            <div className="grid grid-cols-[minmax(0,1fr)_auto] gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end">
              <div>
                <label htmlFor={`env-key-${row.uid}`} className={i ? 'sr-only' : labelCls}>Key{suffix}</label>
                <input id={`env-key-${row.uid}`} className={`${inputCls} font-mono`} value={row.key} disabled={busy}
                  required={rows.length === 1 || row.value !== ''} maxLength={128}
                  pattern="\s*[A-Z_][A-Z0-9_]*\s*" title="Uppercase letters, numbers and underscores; must not start with a number."
                  placeholder="API_URL" autoComplete="off" spellCheck={false}
                  onPaste={paste(row.uid)} onChange={(e) => update(row.uid, { key: e.target.value })} />
              </div>
              <div className="col-start-1 row-start-2 sm:col-start-2 sm:row-start-1">
                <label htmlFor={`env-value-${row.uid}`} className={i ? 'sr-only' : labelCls}>Value{suffix}</label>
                <input id={`env-value-${row.uid}`} type="password" className={inputCls} value={row.value} disabled={busy}
                  autoComplete="off" placeholder="••••••••" onChange={(e) => update(row.uid, { value: e.target.value })} />
              </div>
              <button type="button" className={`${btnSecondary} col-start-2 row-start-1 w-9 px-0 sm:col-start-3`}
                aria-label={`Discard row ${i + 1}`} disabled={busy || rows.length === 1}
                onClick={() => setRows((prev) => prev.filter((r) => r.uid !== row.uid))}>
                <X className="h-4 w-4" aria-hidden />
              </button>
            </div>
            {row.error && <p className="mt-1 text-sm text-red-600 dark:text-red-400">{row.error}</p>}
          </div>
        );
      })}
      {skipped.length > 0 && (
        <p className="text-sm text-amber-700 dark:text-amber-400" role="status">
          Skipped invalid keys: <span className="break-all font-mono">{skipped.join(', ')}</span>
        </p>
      )}
      {failed.length > 0 && (
        <p className="text-sm text-red-600 dark:text-red-400" role="alert">
          Could not save: <span className="break-all font-mono">{failed.join(', ')}</span>
        </p>
      )}
      <p className="text-xs text-muted-foreground">Paste the contents of a .env file into a key field to fill several rows.</p>
      <div>
        <label htmlFor="env-import" className={labelCls}>Import .env file</label>
        <input id="env-import" type="file" disabled={busy} onChange={importFile}
          className="block w-full text-sm text-muted-foreground file:mr-3 file:rounded-md file:border file:border-input file:bg-card file:px-3 file:py-1.5 file:text-sm file:font-medium hover:file:bg-muted/60" />
      </div>
      <div className="flex flex-wrap justify-between gap-2">
        <button type="button" className={btnSecondary} disabled={busy} onClick={() => setRows((prev) => [...prev, newRow()])}>Add another</button>
        <button type="submit" className={btnPrimary} disabled={busy}>{busy ? 'Saving…' : 'Save'}</button>
      </div>
    </form>
  );
}
