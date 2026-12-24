import type { Deployment } from '../../lib/types';

type State = 'done' | 'current' | 'failed' | 'cancelled' | 'pending';
interface Step { label: string; state: State }

const STEPS = ['queued', 'building', 'publishing', 'success'] as const;

function stepsFor(d: Deployment): Step[] {
  if (d.status === 'failed' && d.startedAt) {
    return [{ label: 'queued', state: 'done' }, { label: 'building or publishing', state: 'failed' }, { label: 'success', state: 'pending' }];
  }
  if (d.status === 'failed' || d.status === 'cancelled') {
    const stopped = d.startedAt ? 1 : 0;
    const end = d.status;
    return STEPS.map((label, i) => ({ label, state: i < stopped ? 'done' : i === stopped ? end : 'pending' }));
  }
  const current = STEPS.indexOf(d.status);
  return STEPS.map((label, i) => ({ label, state: i < current || d.status === 'success' ? 'done' : i === current ? 'current' : 'pending' }));
}

const textCls: Record<State, string> = {
  done: 'text-green-700 dark:text-green-400', current: 'font-semibold', failed: 'font-semibold text-red-600 dark:text-red-400',
  cancelled: 'font-semibold text-muted-foreground', pending: 'text-muted-foreground',
};
const markerCls: Record<State, string> = {
  done: 'bg-green-500/10 ring-green-600/20', current: 'bg-primary text-primary-foreground ring-foreground',
  failed: 'bg-red-500/10 ring-red-600/30', cancelled: 'bg-muted ring-border', pending: 'ring-border',
};
const marker: Partial<Record<State, string>> = { done: '✓', failed: '✕', cancelled: '–' };

export function Timeline({ d }: { d: Deployment }) {
  const steps = stepsFor(d);
  return (
    <>
      <ol className="flex flex-wrap items-center gap-2 text-sm" aria-label="Deployment progress">
        {steps.map((step, i) => (
          <li key={step.label} className="flex items-center gap-2" aria-current={step.state === 'current' ? 'step' : undefined}>
            <span className={`flex items-center gap-1.5 ${textCls[step.state]}`}>
              <span aria-hidden className={`flex h-5 w-5 items-center justify-center rounded-full text-[11px] ring-1 ring-inset ${markerCls[step.state]}`}>
                {marker[step.state] ?? i + 1}
              </span>
              <span className="first-letter:uppercase">{step.label}</span>
              {(step.state === 'failed' || step.state === 'cancelled') && <span className="sr-only">({step.state})</span>}
            </span>
            {i < steps.length - 1 && <span aria-hidden className="text-muted-foreground/50">→</span>}
          </li>
        ))}
      </ol>
      {d.status === 'failed' && (
        <p className="mt-2 text-sm text-muted-foreground">
          {d.startedAt ? 'Failed after the build started.' : 'Failed before building.'}
        </p>
      )}
    </>
  );
}
