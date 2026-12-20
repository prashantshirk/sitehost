import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { endpoints, errorMessage, uploadZip } from '../lib/api';
import { FRAMEWORKS, formatBytes, slugError, slugify } from '../lib/format';
import type { Framework, PackageManager } from '../lib/types';
import { btnPrimary, btnSecondary, cardCls, inputCls, labelCls, PageHeader, useAsync } from '../components/shared';
import { MAX_ZIP_BYTES, validateZip } from '../components/ZipUpload';
import { GithubIcon } from '../components/Logo';
import { ChevronDown, ChevronRight, FileArchive, RefreshCw } from 'lucide-react';
import { Switch } from '../components/ui/switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select';

export default function NewProject() {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const [error, setError] = useState<string | null>(null);
  // GitHub App setup callback: OAuth ?code=... (org/personal) or ?installation_id=...&state=...
  useEffect(() => {
    const code = searchParams.get('code');
    const installationId = searchParams.get('installation_id');
    const state = searchParams.get('state');
    if (code) {
      endpoints.claimGithubInstallationsOAuth(code)
        .then(() => window.location.replace('/projects/new'))
        .catch((err) => setError(errorMessage(err)));
      return;
    }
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
  const [showBuildSettings, setShowBuildSettings] = useState(true);
  const [file, setFile] = useState<File | null>(null);
  const [repoId, setRepoId] = useState('');
  const [repoQuery, setRepoQuery] = useState('');
  const [branch, setBranch] = useState('');
  const [branches, setBranches] = useState<string[]>([]);
  const [branchesLoading, setBranchesLoading] = useState(false);
  const [detectNote, setDetectNote] = useState<string | null>(null);
  const [envVars, setEnvVars] = useState<Array<{ key: string; value: string }>>([]);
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

  const switchTab = (next: 'zip' | 'github') => {
    setTab(next);
    if (next === 'zip') setShowBuildSettings(true);
    else if (selectedRepo && detectNote) setShowBuildSettings(false);
  };

  const runDetect = (id: string, targetBranch: string, dir = '.') => {
    setDetectNote('Detecting framework…');
    endpoints.detectGithubRepository?.(id, { branch: targetBranch, rootDir: dir })
      .then((cfg) => {
        if (cfg?.detected) {
          setFramework(cfg.framework);
          setPackageManager(cfg.packageManager);
          if (cfg.rootDir) setRootDir(cfg.rootDir);
          setSpaFallback(cfg.spaFallback);
          setShowBuildSettings(false);
          const dirNote = cfg.rootDir && cfg.rootDir !== '.' ? ` · root: ${cfg.rootDir}` : '';
          if (cfg.framework === 'plain') {
            setDetectNote(`Detected: Static HTML / CSS / JS — no build step required${dirNote}`);
          } else {
            const label = FRAMEWORKS.find((f) => f.value === cfg.framework)?.label ?? cfg.framework;
            setDetectNote(`Auto-detected: ${label} · ${cfg.packageManager}${dirNote}`);
          }
        } else {
          setDetectNote(null);
        }
      })
      .catch(() => setDetectNote(null));
  };

  const selectRepo = (r: { id: string; fullName: string; defaultBranch: string; productionBranch?: string }) => {
    setRepoId(r.id);
    const targetBranch = r.productionBranch || r.defaultBranch;
    setBranch(targetBranch);
    setBranches([targetBranch]);
    setBranchesLoading(true);
    endpoints.githubRepositoryBranches?.(r.id)
      .then((res) => {
        const list = res?.branches?.length ? res.branches : [targetBranch];
        setBranches(list.includes(targetBranch) ? list : [targetBranch, ...list]);
      })
      .catch(() => setBranches([targetBranch]))
      .finally(() => setBranchesLoading(false));
    if (!name) setName(r.fullName.split('/').pop() ?? '');
    runDetect(r.id, targetBranch, '.');
  };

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
      for (const v of envVars) {
        const k = v.key.trim();
        if (k) await endpoints.putEnvVar(project.id, k, v.value);
      }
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
        <button type="button" role="tab" aria-selected={tab === 'github'} onClick={() => switchTab('github')}
          className={`rounded-md border bg-card p-5 text-left transition-colors hover:border-foreground/40 ${tab === 'github' ? 'border-foreground ring-1 ring-foreground' : ''}`}>
          <GithubIcon className="h-6 w-6" />
          <span className="mt-3 block font-medium">Import Git Repository</span>
          <span className="mt-1 block text-sm text-muted-foreground">Deploy automatically on every push.</span>
        </button>
        <button type="button" role="tab" aria-selected={tab === 'zip'} onClick={() => switchTab('zip')}
          className={`rounded-md border bg-card p-5 text-left transition-colors hover:border-foreground/40 ${tab === 'zip' ? 'border-foreground ring-1 ring-foreground' : ''}`}>
          <FileArchive className="h-6 w-6" aria-hidden />
          <span className="mt-3 block font-medium">Upload ZIP</span>
          <span className="mt-1 block text-sm text-muted-foreground">Deploy a ZIP archive of your site.</span>
        </button>
      </div>

      <form onSubmit={submit} className={`${cardCls} max-w-2xl space-y-5`}>
        {tab === 'github' ? (
          <div className="space-y-4 border-b border-border pb-5">
            {github.loading ? <p className="text-sm text-muted-foreground">Checking GitHub connection…</p>
              : !github.data?.status.configured ? (
                <p className="rounded-md bg-muted/60 px-3 py-2 text-sm text-muted-foreground ring-1 ring-inset ring-border">
                  GitHub is not configured on this SiteHost instance.
                  {github.data?.status.installUrl && <> <a className="font-medium underline" href={github.data.status.installUrl}>Connect GitHub</a> to import repositories.</>}
                </p>
              ) : github.data.repos.length === 0 ? (
                <div className="rounded-md border border-dashed border-border p-5 text-center">
                  <p className="text-sm font-medium">Connect your GitHub account</p>
                  <p className="mt-1 text-sm text-muted-foreground">Authorize SiteHost to access the repositories you want to deploy.</p>
                  {github.data.status.installUrl && (
                    <a className={`${btnPrimary} mt-4 inline-flex`} href={github.data.status.installUrl}>
                      <GithubIcon className="h-4 w-4" /> Connect GitHub &amp; select repos
                    </a>
                  )}
                </div>
              ) : (
                <>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <label htmlFor="repo-search" className="text-sm font-medium">Import a Git Repository</label>
                    <div className="flex flex-wrap items-center gap-2">
                      <button type="button" className={btnSecondary} disabled={github.loading} onClick={github.reload}>
                        <RefreshCw className={`h-3.5 w-3.5 ${github.loading ? 'animate-spin' : ''}`} aria-hidden />
                        Refresh
                      </button>
                      {github.data.status.installUrl && (
                        <a className={btnSecondary} href={github.data.status.installUrl}>Manage GitHub access</a>
                      )}
                    </div>
                  </div>
                  <input id="repo-search" className={inputCls} value={repoQuery} onChange={(e) => setRepoQuery(e.target.value)}
                    placeholder="Filter repositories by name…" aria-label="Filter repositories" />
                  <ul className="max-h-52 divide-y divide-border overflow-auto rounded-md border border-border">
                    {github.data.repos
                      .filter((r) => r.fullName.toLowerCase().includes(repoQuery.toLowerCase()))
                      .map((r) => (
                        <li key={r.id} className="flex items-center justify-between gap-3 px-3 py-2.5 text-sm">
                          <div className="min-w-0">
                            <p className="truncate font-mono font-medium">{r.fullName}</p>
                            <p className="text-xs text-muted-foreground">branch: {r.productionBranch || r.defaultBranch}</p>
                          </div>
                          {r.projectId ? (
                            <span className="text-xs text-muted-foreground">Already linked</span>
                          ) : (
                            <button type="button" className={repoId === r.id ? btnPrimary : btnSecondary}
                              onClick={() => selectRepo(r)}>
                              {repoId === r.id ? 'Selected' : 'Select'}
                            </button>
                          )}
                        </li>
                      ))}
                  </ul>
                  <div>
                    <label htmlFor="repo" className={labelCls}>Repository</label>
                    <select id="repo" className={inputCls} value={repoId} required
                      onChange={(e) => {
                        const r = github.data?.repos.find((x) => x.id === e.target.value);
                        if (r) selectRepo(r);
                        else { setRepoId(''); setBranches([]); setDetectNote(null); setShowBuildSettings(true); }
                      }}>
                      <option value="">Choose a repository…</option>
                      {github.data.repos.map((r) => (
                        <option key={r.id} value={r.id} disabled={!!r.projectId}>
                          {r.fullName}{r.projectId ? ' (already linked)' : ''}
                        </option>
                      ))}
                    </select>
                  </div>
                  {detectNote && (
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-md bg-green-500/10 px-3 py-2 text-xs text-green-700 dark:text-green-400 ring-1 ring-inset ring-green-600/20" role="status">
                      <span>{detectNote}</span>
                      <button type="button" className="inline-flex items-center gap-1 font-medium underline underline-offset-2"
                        onClick={() => setShowBuildSettings((s) => !s)}>
                        {showBuildSettings ? <ChevronDown className="h-3.5 w-3.5" aria-hidden /> : <ChevronRight className="h-3.5 w-3.5" aria-hidden />}
                        Configure build settings
                      </button>
                    </div>
                  )}
                  <div>
                    <div className="mb-1.5 flex items-center justify-between gap-2">
                      <label htmlFor="branch" className="text-sm font-medium text-foreground">Production branch</label>
                      {branchesLoading && <span className="text-xs text-muted-foreground">Loading branches…</span>}
                    </div>
                    <select id="branch" className={`${inputCls} font-mono`} value={branch} onChange={(e) => {
                      const nextBranch = e.target.value;
                      setBranch(nextBranch);
                      if (repoId) runDetect(repoId, nextBranch, '.');
                    }}>
                      {(branches.length ? branches : [branch || 'main']).map((b) => (
                        <option key={b} value={b}>{b}</option>
                      ))}
                    </select>
                  </div>
                </>
              )}
          </div>
        ) : (
          <div className="border-b border-border pb-5">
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
        )}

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

        {(tab === 'zip' || showBuildSettings) && (
          <>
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
              {framework !== 'plain' && (
                <>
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
                </>
              )}
            </div>

            <div className="flex items-start justify-between gap-4">
              <div>
                <label htmlFor="spa" className="text-sm font-medium">SPA fallback</label>
                <p className="text-sm text-muted-foreground">Serve index.html for unknown paths (client-side routing).</p>
              </div>
              <Switch id="spa" checked={spaFallback} onCheckedChange={setSpaFallback} />
            </div>
          </>
        )}

        <div className="space-y-3 border-t border-border pt-5">
          <div className="flex items-center justify-between gap-2">
            <div>
              <span className="text-sm font-medium">Environment variables</span>
              <p className="text-xs text-muted-foreground">Optional build-time variables (e.g. VITE_API_URL).</p>
            </div>
            <button type="button" className={btnSecondary} onClick={() => setEnvVars((prev) => [...prev, { key: '', value: '' }])}>
              + Add variable
            </button>
          </div>
          {envVars.map((v, idx) => (
            <div key={idx} className="grid gap-2 sm:grid-cols-[1fr_1fr_auto]">
              <input className={`${inputCls} font-mono`} placeholder="VITE_API_URL" value={v.key}
                aria-label={`Variable ${idx + 1} key`}
                onChange={(e) => setEnvVars((prev) => prev.map((x, i) => (i === idx ? { ...x, key: e.target.value } : x)))} />
              <input className={inputCls} type="password" placeholder="Value" value={v.value} autoComplete="off"
                aria-label={`Variable ${idx + 1} value`}
                onChange={(e) => setEnvVars((prev) => prev.map((x, i) => (i === idx ? { ...x, value: e.target.value } : x)))} />
              <button type="button" className={btnSecondary}
                onClick={() => setEnvVars((prev) => prev.filter((_, i) => i !== idx))}>
                Remove
              </button>
            </div>
          ))}
        </div>

        {error && <p className="text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
        <button type="submit" disabled={busy || !!sErr || (tab === 'github' && !selectedRepo)} className={btnPrimary}>
          {busy ? (progress !== null ? 'Uploading…' : 'Creating…') : tab === 'github' ? 'Import repository' : file ? 'Create and deploy' : 'Create project'}
        </button>
      </form>
    </>
  );
}
