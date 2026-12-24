import { formatBytes, formatDate, FRAMEWORKS } from '../../lib/format';
import type { Framework, PackageManager, Project } from '../../lib/types';
import { inputCls, labelCls } from '../shared';
import { Switch } from '../ui/switch';
import { DangerZone } from './DangerZone';
import { SettingsCard, useProjectSave } from './SettingsCard';

interface CardProps { project: Project; onSaved: (p: Project) => void; }

function Facts({ items }: { items: [string, string][] }) {
  return (
    <dl className="grid gap-3 text-sm sm:grid-cols-2">
      {items.map(([label, value]) => (
        <div key={label} className="min-w-0">
          <dt className="text-muted-foreground">{label}</dt>
          <dd className="mt-0.5 break-all font-medium">{value}</dd>
        </div>
      ))}
    </dl>
  );
}

function General({ project: p, onSaved }: CardProps) {
  const { busy, error, save } = useProjectSave(p.id, onSaved);
  return (
    <SettingsCard title="General" description="The display name of this project." busy={busy} error={error}
      onSubmit={(data) => save({ name: String(data.get('name')) })}>
      <div className="mb-4 max-w-md">
        <label htmlFor="edit-name" className={labelCls}>Name</label>
        <input id="edit-name" name="name" className={inputCls} defaultValue={p.name} required />
      </div>
      <Facts items={[['Slug (immutable)', p.slug], ['Storage', formatBytes(p.storageBytes)], ['Created', formatDate(p.createdAt)]]} />
    </SettingsCard>
  );
}

function BuildSettings({ project: p, onSaved }: CardProps) {
  const { busy, error, save } = useProjectSave(p.id, onSaved);
  return (
    <SettingsCard title="Build settings" description="Applied to the next deployment." busy={busy} error={error}
      onSubmit={(data) => save({
        framework: String(data.get('framework')) as Framework,
        rootDir: String(data.get('rootDir')).trim() || '.',
        packageManager: String(data.get('packageManager')) as PackageManager,
        nodeVersion: String(data.get('nodeVersion')),
        spaFallback: data.get('spaFallback') === 'on',
      })}>
      <div className="grid gap-4 sm:grid-cols-2">
        <div>
          <label htmlFor="edit-framework" className={labelCls}>Framework preset</label>
          <select id="edit-framework" name="framework" className={inputCls} defaultValue={p.framework}>
            {FRAMEWORKS.map((f) => <option key={f.value} value={f.value}>{f.label}</option>)}
          </select>
        </div>
        <div>
          <label htmlFor="edit-root" className={labelCls}>Root directory</label>
          <input id="edit-root" name="rootDir" className={`${inputCls} font-mono`} defaultValue={p.rootDir} />
        </div>
        <div>
          <label htmlFor="edit-pm" className={labelCls}>Package manager</label>
          <select id="edit-pm" name="packageManager" className={inputCls} defaultValue={p.packageManager}>
            {['npm', 'pnpm', 'yarn'].map((v) => <option key={v} value={v}>{v}</option>)}
          </select>
        </div>
        <div>
          <label htmlFor="edit-node" className={labelCls}>Node version</label>
          <select id="edit-node" name="nodeVersion" className={inputCls} defaultValue={p.nodeVersion}>
            {['20', '22'].map((v) => <option key={v} value={v}>{v}</option>)}
          </select>
        </div>
      </div>
      <label className="mt-4 flex items-center gap-2 text-sm">
        <input type="checkbox" name="spaFallback" className="accent-foreground" defaultChecked={p.spaFallback} />
        SPA fallback
      </label>
    </SettingsCard>
  );
}

function Git({ project: p, onSaved }: CardProps) {
  const { busy, error, save } = useProjectSave(p.id, onSaved);
  const linked = !!p.githubRepoId;
  return (
    <SettingsCard title="Git" description="The repository this project deploys from." error={error}>
      <Facts items={[['Repository', p.githubRepoFullName ?? '—'], ['Production branch', p.productionBranch ?? '—']]} />
      <div className="mt-4 flex items-start justify-between gap-4 border-t pt-4">
        <div>
          <label htmlFor="preview-deployments" className="text-sm font-medium">Automatic preview deployments</label>
          <p id="preview-deployments-help" className="mt-1 text-sm text-muted-foreground">
            {linked
              ? 'Pushes to branches other than the production branch create preview deployments.'
              : 'Link a GitHub repository to enable preview deployments for other branches.'}
          </p>
        </div>
        <Switch id="preview-deployments" aria-describedby="preview-deployments-help"
          checked={linked && !!p.previewDeployments} disabled={!linked || busy}
          onCheckedChange={(previewDeployments) => save({ previewDeployments })} />
      </div>
    </SettingsCard>
  );
}

export function SettingsTab(props: CardProps) {
  return (
    <div className="space-y-4">
      <General {...props} />
      <BuildSettings {...props} />
      <Git {...props} />
      <DangerZone {...props} />
    </div>
  );
}
