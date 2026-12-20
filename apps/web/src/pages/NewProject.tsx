import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { endpoints, errorMessage, uploadZip } from '../lib/api';
import { FRAMEWORKS, formatBytes, slugError, slugify } from '../lib/format';
import type { Framework, PackageManager } from '../lib/types';
import { btnPrimary, cardCls, inputCls, labelCls, PageHeader, useAsync } from '../components/shared';
import { MAX_ZIP_BYTES, validateZip } from '../components/ZipUpload';
import { GithubIcon } from '../components/Logo';
import { FileArchive } from 'lucide-react';
import { Switch } from '../components/ui/switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select';

export default function NewProject() {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const [error, setError] = useState<string | null>(null);
  // GitHub App setup callback: ?installation_id=…&state=… (signed, user-bound)
  useEffect(() => {
    const installationId = searchParams.get('installation_id');
    const state = searchParams.get('state');
    if (installationId && state) {
      endpoints.registerGithubInstallation(Number(installationId), state)
        .then(() => window.location.replace('/projects/new'))
        .catch((err) => setError(errorMessage(err)));
    }
  }, [searchParams]);
  const [tab, setTab] = useState<'zip' | 'github'>('zip');
  const [name, setName] = useState('');
  const [slug, setSlug] = useState('');
  const [slugTouched, setSlugTouched] = useState(false);
  const [framework, setFramework] = useState<Framework>('plain');
  const [rootDir, setRootDir] = useState('.');
  const [packageManager, setPackageManager] = useState<PackageManager>('npm');
  const [nodeVersion, setNodeVersion] = useState('22');
  const [spaFallback, setSpaFallback] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [repoId, setRepoId] = useState('');
  const [branch, setBranch] = useState('');
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<number | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  const github = useAsync(async () => {
    const status = await endpoints.githubStatus().catch(() => ({ configured: false, installUrl: undefined }));
    const repos = status.configured ? await endpoints.githubRepositories().catch(() => []) : [];
    return { status, repos };
  });

  const effectiveSlug = slugTouched ? slug : slugify(name);
  const sErr = name || slugTouched ? slugError(effectiveSlug) : null;
  const selectedRepo = github.data?.repos.find((r) => r.id === repoId);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    if (slugError(effectiveSlug)) { setError(slugError(effectiveSlug)); return; }
    if (tab === 'zip' && file && validateZip(file)) { setError(validateZip(file)); return; }
    if (tab === 'github' && !selectedRepo) { setError('Choose a GitHub repository to import.'); return; }
    setBusy(true);
    try {
      const project = await endpoints.createProject({
        name: name.trim(), slug: effectiveSlug, framework,
        rootDir: rootDir.trim() || '.', packageManager, nodeVersion, spaFallback,
      });
      if (tab === 'github' && selectedRepo) {
        try {
          await endpoints.linkGithubRepository({
            repositoryId: selectedRepo.id, projectId: project.id,
            productionBranch: branch.trim() || selectedRepo.productionBranch || selectedRepo.defaultBranch,
          });
          const deployment = await endpoints.createDeployment(project.id, selectedRepo.id);
          navigate(`/deployments/${deployment.id}`);
        } catch (linkErr) {
          navigate(`/projects/${project.id}`, {
            state: { notice: `Project created, but GitHub linking/deployment failed: ${errorMessage(linkErr)}` },
          });
        }
        return;
      }
      if (tab === 'zip' && file) {
        setProgress(0);
        try {
          const deployment = await uploadZip(project.id, file, setProgress);
          navigate(`/deployments/${deployment.id}`);
          return;
        } catch (uploadErr) {
          navigate(`/projects/${project.id}`, {
            state: { notice: `Project created, but the upload failed: ${errorMessage(uploadErr)} You can retry from the project page.` },
          });
          return;
        }
      }
      navigate(`/projects/${project.id}`);
    } catch (err) {
      setError(errorMessage(err));
      setProgress(null);
    } finally { setBusy(false); }
  };

  return (
    <>
      <PageHeader title="New project" description="Upload a ZIP of your site, or import a GitHub repository." />
      <div className="mb-6 grid max-w-2xl gap-3 sm:grid-cols-2" role="tablist" aria-label="Import method">
        <button type="button" role="tab" aria-selected={tab === 'github'} onClick={() => setTab('github')}
          className={`rounded-md border bg-card p-5 text-left transition-colors hover:border-foreground/40 ${tab === 'github' ? 'border-foreground ring-1 ring-foreground' : ''}`}>
          <GithubIcon className="h-6 w-6" />
          <span className="mt-3 block font-medium">Import Git Repository</span>
          <span className="mt-1 block text-sm text-muted-foreground">Deploy automatically on every push.</span>
        </button>
        <button type="button" role="tab" aria-selected={tab === 'zip'} onClick={() => setTab('zip')}
          className={`rounded-md border bg-card p-5 text-left transition-colors hover:border-foreground/40 ${tab === 'zip' ? 'border-foreground ring-1 ring-foreground' : ''}`}>
          <FileArchive className="h-6 w-6" aria-hidden />
          <span className="mt-3 block font-medium">Upload ZIP</span>
          <span className="mt-1 block text-sm text-muted-foreground">Deploy a ZIP archive of your site.</span>
        </button>
      </div>

      <form onSubmit={submit} className={`${cardCls} max-w-2xl space-y-5`}>
        <div className="grid gap-5 sm:grid-cols-2">
          <div>
            <label htmlFor="name" className={labelCls}>Project name</label>
            <input id="name" className={inputCls} value={name} required placeholder="My portfolio"
              onChange={(e) => setName(e.target.value)} />
          </div>
          <div>
            <label htmlFor="slug" className={labelCls}>Slug</label>
            <input id="slug" className={`${inputCls} font-mono`} value={effectiveSlug} required
              aria-invalid={!!sErr} aria-describedby="slug-help"
              onChange={(e) => { setSlugTouched(true); setSlug(e.target.value.toLowerCase()); }} />
            <p id="slug-help" className={`mt-1.5 text-xs ${sErr ? 'text-red-600 dark:text-red-400' : 'text-muted-foreground'}`}>
              {sErr ?? <span className="font-mono">{effectiveSlug || 'your-project'}.{import.meta.env.VITE_PLATFORM_DOMAIN ?? 'yourdomain'}</span>}
            </p>
          </div>
        </div>

        <div className="grid gap-5 sm:grid-cols-2">
          <div className="sm:col-span-2">
            <span className={labelCls} id="framework-label">Framework preset</span>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-3" role="radiogroup" aria-labelledby="framework-label">
              {FRAMEWORKS.map((f) => (
                <button key={f.value} type="button" role="radio" aria-checked={framework === f.value}
                  onClick={() => setFramework(f.value)}
                  className={`rounded-md border px-3 py-2.5 text-left text-sm transition-colors hover:border-foreground/40 ${framework === f.value ? 'border-foreground bg-muted/60 font-medium ring-1 ring-foreground' : 'bg-background'}`}>
                  {f.label}
                </button>
              ))}
            </div>
          </div>
          <div>
            <label htmlFor="rootDir" className={labelCls}>Root directory</label>
            <input id="rootDir" className={`${inputCls} font-mono`} value={rootDir} onChange={(e) => setRootDir(e.target.value)} placeholder="." />
          </div>
          <div>
            <label htmlFor="pm" className={labelCls}>Package manager</label>
            <Select value={packageManager} onValueChange={(v) => setPackageManager(v as PackageManager)}>
              <SelectTrigger id="pm" aria-label="Package manager"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="npm">npm</SelectItem><SelectItem value="pnpm">pnpm</SelectItem><SelectItem value="yarn">yarn</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div>
            <label htmlFor="node" className={labelCls}>Node version</label>
            <Select value={nodeVersion} onValueChange={setNodeVersion}>
              <SelectTrigger id="node" aria-label="Node version"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="20">20</SelectItem><SelectItem value="22">22</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="flex items-start justify-between gap-4">
          <div>
            <label htmlFor="spa" className="text-sm font-medium">SPA fallback</label>
            <p className="text-sm text-muted-foreground">Serve index.html for unknown paths (client-side routing).</p>
          </div>
          <Switch id="spa" checked={spaFallback} onCheckedChange={setSpaFallback} />
        </div>

        {tab === 'zip' ? (
          <div className="border-t border-border pt-5">
            <label htmlFor="zip" className={labelCls}>Site archive (optional — you can upload later)</label>
            <input ref={fileRef} id="zip" type="file" accept=".zip,application/zip"
              className="block w-full text-sm text-muted-foreground file:mr-3 file:rounded-md file:border file:border-input file:bg-card file:px-3 file:py-1.5 file:text-sm file:font-medium hover:file:bg-muted/60"
              onChange={(e) => { const f = e.target.files?.[0] ?? null; setFile(f); setError(f ? validateZip(f) : null); }} />
            <p className="mt-1.5 text-xs text-muted-foreground">.zip up to {formatBytes(MAX_ZIP_BYTES)}.</p>
            {file && !error && <p className="mt-1 text-sm text-muted-foreground">{file.name} · {formatBytes(file.size)}</p>}
            {progress !== null && (
              <div className="mt-3">
                <div className="h-2 overflow-hidden rounded-full bg-muted" role="progressbar" aria-label="Upload progress" aria-valuenow={progress} aria-valuemin={0} aria-valuemax={100}>
                  <div className="h-full bg-green-600 transition-all" style={{ width: `${progress}%` }} />
                </div>
                <p className="mt-1.5 text-xs text-muted-foreground">Uploading… {progress}%</p>
              </div>
            )}
          </div>
        ) : (
          <div className="space-y-4 border-t border-border pt-5">
            {github.loading ? <p className="text-sm text-muted-foreground">Checking GitHub connection…</p>
              : !github.data?.status.configured ? (
                <p className="rounded-md bg-muted/60 px-3 py-2 text-sm text-muted-foreground ring-1 ring-inset ring-border">
                  GitHub is not configured on this SiteHost instance.
                  {github.data?.status.installUrl && <> <a className="font-medium underline" href={github.data.status.installUrl}>Install the GitHub App</a> to import repositories.</>}
                </p>
              ) : github.data.repos.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  No repositories are available yet.{' '}
                  {github.data.status.installUrl
                    ? <a className="font-medium underline" href={github.data.status.installUrl}>Install the GitHub App</a>
                    : 'Install the GitHub App'}{' '}
                  on a repository, then come back.
                </p>
              ) : (
                <>
                  <div>
                    <label htmlFor="repo" className={labelCls}>Repository</label>
                    <select id="repo" className={inputCls} value={repoId} required
                      onChange={(e) => {
                        setRepoId(e.target.value);
                        const r = github.data?.repos.find((x) => x.id === e.target.value);
                        if (r) { setBranch(r.productionBranch || r.defaultBranch); if (!name) setName(r.fullName.split('/').pop() ?? ''); }
                      }}>
                      <option value="">Choose a repository…</option>
                      {github.data.repos.map((r) => (
                        <option key={r.id} value={r.id} disabled={!!r.projectId}>
                          {r.fullName}{r.projectId ? ' (already linked)' : ''}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label htmlFor="branch" className={labelCls}>Production branch</label>
                    <input id="branch" className={`${inputCls} font-mono`} value={branch} onChange={(e) => setBranch(e.target.value)} placeholder="main" />
                  </div>
                </>
              )}
          </div>
        )}

        {error && <p className="text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
        <button type="submit" disabled={busy || !!sErr || (tab === 'github' && !selectedRepo)} className={btnPrimary}>
          {busy ? (progress !== null ? 'Uploading…' : 'Creating…') : tab === 'github' ? 'Import repository' : file ? 'Create and deploy' : 'Create project'}
        </button>
      </form>
    </>
  );
}
