import { useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { errorMessage, uploadZip } from '../lib/api';
import { formatBytes } from '../lib/format';
import type { DeploymentEnvironment } from '../lib/types';
import { btnPrimary, useMounted } from './shared';

export const MAX_ZIP_BYTES = 25 * 1024 * 1024;

export function validateZip(file: File): string | null {
  if (!file.name.toLowerCase().endsWith('.zip')) return 'Choose a .zip file.';
  if (file.size === 0) return 'That file is empty.';
  if (file.size > MAX_ZIP_BYTES) return `File is ${formatBytes(file.size)} — the limit is 25 MB.`;
  return null;
}

export function ZipUpload({ projectId, onDone }: { projectId: string; onDone?: () => void }) {
  const navigate = useNavigate();
  const mounted = useMounted();
  const inputRef = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [progress, setProgress] = useState<number | null>(null);
  const [environment, setEnvironment] = useState<DeploymentEnvironment>('production');

  const pick = (f: File | null) => {
    setError(f ? validateZip(f) : null);
    setFile(f);
    setProgress(null);
  };

  const submit = async () => {
    if (!file || validateZip(file)) { setError(file ? validateZip(file) : 'Choose a .zip file first.'); return; }
    setError(null); setProgress(0);
    try {
      const deployment = await uploadZip(projectId, file, setProgress, environment);
      setProgress(null); setFile(null);
      if (inputRef.current) inputRef.current.value = '';
      onDone?.();
      if (mounted.current) navigate(`/deployments/${deployment.id}`);
    } catch (e) {
      setProgress(null);
      setError(errorMessage(e));
    }
  };

  return (
    <div>
      <fieldset className="mb-4" disabled={progress !== null}>
        <legend className="mb-1.5 text-sm font-medium text-foreground">Environment</legend>
        <div className="flex flex-wrap gap-x-5 gap-y-2 text-sm">
          {(['production', 'preview'] as const).map((value) => (
            <label key={value} className="flex items-center gap-2 capitalize">
              <input type="radio" name={`environment-${projectId}`} value={value} className="accent-foreground"
                checked={environment === value} onChange={() => setEnvironment(value)} />
              {value}
            </label>
          ))}
        </div>
      </fieldset>
      <label htmlFor={`zip-${projectId}`} className="block text-sm font-medium text-foreground">
        Site archive (.zip, up to 25 MB)
      </label>
      <input
        ref={inputRef} id={`zip-${projectId}`} type="file" accept=".zip,application/zip"
        className="mt-2 block w-full text-sm text-muted-foreground file:mr-3 file:rounded-md file:border file:border-input file:bg-card file:px-3 file:py-1.5 file:text-sm file:font-medium hover:file:bg-muted/60"
        onChange={(e) => pick(e.target.files?.[0] ?? null)}
      />
      {file && !error && <p className="mt-2 text-sm text-muted-foreground">{file.name} · {formatBytes(file.size)}</p>}
      {progress !== null && (
        <div className="mt-3">
          <div className="h-2 overflow-hidden rounded-full bg-muted" role="progressbar" aria-label="Upload progress" aria-valuenow={progress} aria-valuemin={0} aria-valuemax={100}>
            <div className="h-full bg-foreground transition-all" style={{ width: `${progress}%` }} />
          </div>
          <p className="mt-1.5 text-xs text-muted-foreground">Uploading… {progress}%</p>
        </div>
      )}
      {error && <p className="mt-2 text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
      <button type="button" className={`${btnPrimary} mt-4`} disabled={!file || !!error || progress !== null} onClick={submit}>
        {progress !== null ? 'Uploading…' : 'Upload and deploy'}
      </button>
    </div>
  );
}
