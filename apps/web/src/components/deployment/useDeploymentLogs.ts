import { useEffect, useState } from 'react';
import { endpoints, errorMessage, streamLogs } from '../../lib/api';

const FLUSH_MS = 50;
const REFRESH_MS = 3000;

export function useDeploymentLogs(id: string, active: boolean, onStreamEnd: () => void) {
  const [lines, setLines] = useState<string[]>([]);
  const [streaming, setStreaming] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    const streamed: string[] = [];
    let fetched: string[] = [];
    let closed = false;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const show = () => {
      clearTimeout(timer);
      timer = undefined;
      if (!controller.signal.aborted && !closed) setLines(streamed.length >= fetched.length ? streamed.slice() : fetched);
    };

    endpoints.deploymentLogs(id).then((r) => { fetched = r.lines; show(); }).catch(() => null);
    (async () => {
      try {
        await streamLogs(id, (line) => {
          streamed.push(line);
          timer ??= setTimeout(show, FLUSH_MS);
        }, controller.signal);
      } catch (e) {
        if (!controller.signal.aborted) setError(errorMessage(e));
      }
      if (controller.signal.aborted) return;
      show();
      closed = true;
      setStreaming(false);
      onStreamEnd();
    })();

    return () => { controller.abort(); clearTimeout(timer); };
  }, [id, onStreamEnd]);

  useEffect(() => {
    if (streaming) return;
    let cancelled = false;
    const refresh = () => {
      endpoints.deploymentLogs(id).then((r) => { if (!cancelled) setLines(r.lines); }).catch(() => null);
    };
    refresh();
    const t = active ? setInterval(refresh, REFRESH_MS) : undefined;
    return () => { cancelled = true; clearInterval(t); };
  }, [id, active, streaming]);

  return { lines, streaming, error };
}
