import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { endpoints, setTokenProvider, streamLogs, uploadZip } from './api';

// Behavior = what the API server receives. Each action must hit its own
// method+URL; swapping two endpoints (pause/resume, rollback/cancel,
// soft/permanent delete) must fail these tests.
const fetchMock = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) =>
  new Response(JSON.stringify({ ok: true }), { status: 200 }));

function lastCall() {
  const [url, init] = fetchMock.mock.calls[fetchMock.mock.calls.length - 1];
  return { url: String(url), method: init?.method ?? 'GET', init };
}

beforeEach(() => {
  fetchMock.mockClear();
  vi.stubGlobal('fetch', fetchMock);
  setTokenProvider(() => 'tok-wiring');
});
afterEach(() => {
  vi.unstubAllGlobals();
  setTokenProvider(null);
});

describe('endpoint wiring (exact method + URL)', () => {
  it('pause and resume hit distinct POST endpoints', async () => {
    await endpoints.pauseProject('p1');
    expect(lastCall()).toMatchObject({ url: '/api/projects/p1/pause', method: 'POST' });
    await endpoints.resumeProject('p1');
    expect(lastCall()).toMatchObject({ url: '/api/projects/p1/resume', method: 'POST' });
  });

  it('rollback and cancel hit distinct POST endpoints', async () => {
    await endpoints.rollback('d1');
    expect(lastCall()).toMatchObject({ url: '/api/deployments/d1/rollback', method: 'POST' });
    await endpoints.cancelDeployment('d1');
    expect(lastCall()).toMatchObject({ url: '/api/deployments/d1/cancel', method: 'POST' });
    await endpoints.redeploy('d1');
    expect(lastCall()).toMatchObject({ url: '/api/deployments/d1/redeploy', method: 'POST' });
  });

  it('soft delete and permanent delete are distinct DELETEs', async () => {
    await endpoints.deleteProject('p1');
    expect(lastCall()).toMatchObject({ url: '/api/projects/p1', method: 'DELETE' });
    await endpoints.deleteProjectPermanently('p1');
    expect(lastCall()).toMatchObject({ url: '/api/projects/p1?permanent=true', method: 'DELETE' });
  });

  it('restore, suspend and unsuspend are distinct', async () => {
    await endpoints.restoreProject('p1');
    expect(lastCall()).toMatchObject({ url: '/api/projects/p1/restore', method: 'POST' });
    await endpoints.suspendProject('p1');
    expect(lastCall()).toMatchObject({ url: '/api/admin/projects/p1/suspend', method: 'POST' });
    await endpoints.unsuspendProject('p1');
    expect(lastCall()).toMatchObject({ url: '/api/admin/projects/p1/unsuspend', method: 'POST' });
  });
});

describe('uploadZip wiring', () => {
  it('POSTs multipart form with the file and bearer token, reports progress', async () => {
    const sent: { method?: string; url?: string; headers: Record<string, string>; body?: unknown } = { headers: {} };
    class FakeXHR {
      upload: { onprogress: ((e: ProgressEvent) => void) | null } = { onprogress: null };
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      status = 201;
      responseText = JSON.stringify({ id: 'dep-1', status: 'queued' });
      open(method: string, url: string) { sent.method = method; sent.url = url; }
      setRequestHeader(k: string, v: string) { sent.headers[k] = v; }
      send(body: unknown) {
        sent.body = body;
        this.upload.onprogress?.({ lengthComputable: true, loaded: 50, total: 100 } as ProgressEvent);
        this.onload?.();
      }
    }
    vi.stubGlobal('XMLHttpRequest', FakeXHR);
    const progress: number[] = [];
    const file = new File(['zip-bytes'], 'site.zip', { type: 'application/zip' });
    const dep = await uploadZip('p1', file, (pct) => progress.push(pct));
    expect(dep).toMatchObject({ id: 'dep-1' });
    expect(sent.method).toBe('POST');
    expect(sent.url).toBe('/api/projects/p1/deployments');
    expect(sent.headers.Authorization).toBe('Bearer tok-wiring');
    expect(sent.body).toBeInstanceOf(FormData);
    expect((sent.body as FormData).get('file')).toBe(file);
    expect(progress).toEqual([50]);
  });
});

describe('streamLogs wiring', () => {
  it('GETs the SSE endpoint with auth + accept headers and delivers lines', async () => {
    const encoder = new TextEncoder();
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(encoder.encode('data: {"line":"building"}\n\n'));
        controller.enqueue(encoder.encode('event: done\ndata: {}\n\n'));
        controller.close();
      },
    });
    fetchMock.mockResolvedValueOnce(new Response(stream, { status: 200 }));
    const lines: string[] = [];
    await streamLogs('d1', (l) => lines.push(l), new AbortController().signal);
    const { url, init } = lastCall();
    expect(url).toBe('/api/deployments/d1/logs/stream');
    const headers = init?.headers as Record<string, string>;
    expect(headers.Authorization).toBe('Bearer tok-wiring');
    expect(headers.Accept).toBe('text/event-stream');
    expect(lines).toEqual(['building']);
  });
});
