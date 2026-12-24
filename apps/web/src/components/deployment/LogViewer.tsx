import { memo, useDeferredValue, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { ArrowDown, Copy, Download } from 'lucide-react';
import { parseLog, splitMatches, type LogLevel, type LogLine } from '../../lib/logs';

const ERROR_PREVIEW = 3;
const toolCls = 'inline-flex h-8 items-center gap-1.5 rounded-md border border-neutral-800 px-2.5 text-xs text-neutral-300 hover:bg-neutral-900 disabled:opacity-50 aria-pressed:border-neutral-500 aria-pressed:bg-neutral-800 aria-pressed:text-white';
const levelCls: Record<LogLevel, string> = {
  error: 'bg-red-500/10 text-red-300',
  warning: 'bg-amber-500/10 text-amber-300',
  info: 'text-neutral-200',
};

const Row = memo(function Row({ n, text, level, query }: LogLine & { query: string }) {
  return (
    <div data-line={n} data-level={level} className={`flex gap-3 px-4 ${levelCls[level]}`}>
      <span aria-hidden className="w-10 shrink-0 select-none text-right tabular-nums text-neutral-600">{n}</span>
      <span className="min-w-0 flex-1 whitespace-pre-wrap break-words">
        {splitMatches(text, query).map((part, i) => (part.match
          ? <mark key={i} className="rounded-sm bg-yellow-300 text-black">{part.text}</mark>
          : part.text))}
      </span>
    </div>
  );
});

export function LogViewer({ deploymentId, lines, status, error, failed }: {
  deploymentId: string; lines: string[]; status: string; error: string | null; failed: boolean;
}) {
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<'all' | 'error' | 'warning'>('all');
  const [follow, setFollow] = useState(true);
  const [jump, setJump] = useState(0);
  const [notice, setNotice] = useState('');
  const logRef = useRef<HTMLDivElement>(null);
  const lastTop = useRef(0);
  const search = useDeferredValue(query);

  const parsed = useMemo(() => parseLog(lines), [lines]);
  const errors = useMemo(() => parsed.filter((l) => l.level === 'error'), [parsed]);
  const warnings = useMemo(() => parsed.filter((l) => l.level === 'warning'), [parsed]);
  const visible = filter === 'error' ? errors : filter === 'warning' ? warnings : parsed;
  const matches = useMemo(
    () => (search ? visible.reduce((sum, l) => sum + splitMatches(l.text, search).filter((p) => p.match).length, 0) : 0),
    [visible, search]);
  const firstError = errors[0]?.n;

  useLayoutEffect(() => {
    const el = logRef.current;
    if (el && follow) el.scrollTop = el.scrollHeight;
  }, [visible, follow]);

  useEffect(() => {
    if (!jump) return;
    const el = logRef.current;
    el?.focus({ preventScroll: true });
    el?.querySelector(`[data-line="${firstError}"]`)?.scrollIntoView?.({ block: 'center' });
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [jump]);

  const onScroll = () => {
    const el = logRef.current;
    if (!el) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 24) setFollow(true);
    else if (el.scrollTop < lastTop.current) setFollow(false);
    lastTop.current = el.scrollTop;
  };

  const fullText = () => parsed.map((l) => l.text).join('\n');
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(fullText());
      setNotice('Copied');
    } catch {
      setNotice('Copy failed');
    }
  };
  const download = () => {
    const url = URL.createObjectURL(new Blob([fullText()], { type: 'text/plain' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = `deployment-${deploymentId.slice(0, 8)}.txt`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <>
      {failed && errors.length > 0 && (
        <section className="mt-4 rounded-md border border-red-600/30 bg-red-500/10 p-4" aria-label="Error summary">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-medium text-red-600 dark:text-red-400">Last error output</h2>
            <button type="button" className="h-8 rounded-md border bg-background px-3 text-xs font-medium hover:bg-accent"
              onClick={() => { setFilter('all'); setQuery(''); setFollow(false); setJump((j) => j + 1); }}>
              Jump to first error
            </button>
          </div>
          <ul className="mt-2 space-y-1 font-mono text-xs text-red-700 dark:text-red-300">
            {errors.slice(-ERROR_PREVIEW).map((l) => <li key={l.n} className="break-words">{l.text}</li>)}
          </ul>
        </section>
      )}

      <section className="mt-4 overflow-hidden rounded-md border border-neutral-800 bg-black" aria-label="Build logs">
        <div className="flex flex-wrap items-center gap-2 border-b border-neutral-800 px-4 py-2.5">
          <h2 className="mr-auto text-sm font-medium text-neutral-200">
            Logs <span className="ml-2 text-xs font-normal text-neutral-500" role="status">{status}</span>
          </h2>
          <div className="flex gap-1" role="group" aria-label="Filter log lines">
            {([['all', 'All', parsed.length], ['error', 'Errors', errors.length], ['warning', 'Warnings', warnings.length]] as const)
              .map(([value, label, count]) => (
                <button key={value} type="button" className={toolCls} aria-pressed={filter === value} onClick={() => setFilter(value)}>
                  {label} <span className="tabular-nums text-neutral-500">{count}</span>
                </button>
              ))}
          </div>
          <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} aria-label="Search logs" placeholder="Search logs…"
            className="h-8 w-full rounded-md border border-neutral-800 bg-black px-2.5 text-xs text-neutral-200 placeholder:text-neutral-500 sm:w-48" />
          {search && <span className="text-xs text-neutral-400" aria-live="polite">{matches} {matches === 1 ? 'match' : 'matches'}</span>}
          <button type="button" className={toolCls} onClick={copy} disabled={!parsed.length}><Copy className="h-3.5 w-3.5" aria-hidden />Copy all</button>
          <button type="button" className={toolCls} onClick={download} disabled={!parsed.length}><Download className="h-3.5 w-3.5" aria-hidden />Download</button>
          <span className="text-xs text-neutral-400" aria-live="polite">{notice}</span>
        </div>
        <div className="relative">
          <div ref={logRef} onScroll={onScroll}
            // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
            tabIndex={0} role="log" aria-label="Deployment log output"
            className="max-h-[480px] overflow-auto py-3 font-mono text-[13px] leading-relaxed">
            {visible.map((l) => <Row key={l.n} {...l} query={search} />)}
            {!visible.length && (parsed.length
              ? <p className="px-4 text-neutral-500">No {filter === 'error' ? 'error' : 'warning'} lines.</p>
              : !error && <p className="px-4 text-neutral-500">No log output yet.</p>)}
          </div>
          {!follow && (
            <button type="button" onClick={() => setFollow(true)}
              className="absolute bottom-3 right-4 inline-flex h-8 items-center gap-1.5 rounded-full bg-white px-3 text-xs font-medium text-black shadow">
              <ArrowDown className="h-3.5 w-3.5" aria-hidden />Jump to latest
            </button>
          )}
        </div>
        {error && <p className="border-t border-neutral-800 px-4 py-2.5 text-sm text-red-300" role="alert">Log stream: {error}</p>}
      </section>
    </>
  );
}
