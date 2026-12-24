import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import DeploymentDetail from './DeploymentDetail';
import type { Deployment } from '../lib/types';

const api = vi.hoisted(() => ({
  endpoints: {
    deployment: vi.fn<(id: string) => Promise<Deployment>>(),
    deploymentLogs: vi.fn<(id: string) => Promise<{ lines: string[] }>>(),
    promoteDeployment: vi.fn<(id: string) => Promise<Deployment>>(),
    redeploy: vi.fn<(id: string) => Promise<Deployment>>(),
    rollback: vi.fn<(id: string) => Promise<Deployment>>(),
    cancelDeployment: vi.fn<(id: string) => Promise<Deployment>>(),
  },
  streamLogs: vi.fn<(id: string, onLine: (line: string) => void, signal: AbortSignal) => Promise<void>>(),
}));

vi.mock('../lib/api', () => ({
  ...api,
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));

const base: Deployment = {
  id: 'dep-1', projectId: 'proj-1', source: 'github', status: 'success', framework: 'react-vite', environment: 'production',
  queuedAt: '2026-12-19T11:00:00Z', startedAt: '2026-12-19T11:00:01Z', finishedAt: '2026-12-19T11:00:09Z',
  createdAt: '2026-12-19T11:00:00Z',
};
const logLines = ['12:00:00 installing', '12:00:01 retry', '12:00:01 retry', '12:00:02 done'];

function replay(lines: string[]) {
  api.streamLogs.mockImplementation(async (_id, onLine) => { lines.forEach(onLine); });
}

async function renderDetail(patch: Partial<Deployment> = {}) {
  api.endpoints.deployment.mockImplementation(async (id) => ({ ...base, ...patch, id }));
  render(
    <MemoryRouter initialEntries={['/deployments/dep-1']}>
      <Routes><Route path="/deployments/:id" element={<DeploymentDetail />} /></Routes>
    </MemoryRouter>,
  );
  await screen.findByRole('log');
}

const rows = () => [...screen.getByRole('log').querySelectorAll('[data-line] > span:last-child')].map((e) => e.textContent);
const button = (name: string) => screen.queryByRole('button', { name });

beforeEach(() => {
  vi.clearAllMocks();
  api.endpoints.deploymentLogs.mockResolvedValue({ lines: logLines });
  replay(logLines);
});

describe('DeploymentDetail logs', () => {
  it('shows fetched + replayed logs once and keeps repeated lines', async () => {
    await renderDetail();
    await waitFor(() => expect(api.endpoints.deploymentLogs).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(rows()).toEqual(logLines));
  });

  it('falls back to fetched logs when the stream fails', async () => {
    api.streamLogs.mockRejectedValue(new Error('stream down'));
    await renderDetail();
    await waitFor(() => expect(rows()).toEqual(logLines));
    expect(screen.getByRole('alert')).toHaveTextContent('stream down');
  });

  it('keeps refreshing fetched logs when the stream drops mid-build', async () => {
    api.streamLogs.mockRejectedValue(new Error('stream down'));
    await renderDetail({ status: 'building', finishedAt: undefined });
    await waitFor(() => expect(rows()).toEqual(logLines));
    api.endpoints.deploymentLogs.mockResolvedValue({ lines: [...logLines, '12:00:03 uploaded'] });
    await waitFor(() => expect(rows()).toHaveLength(5), { timeout: 4500 });
  }, 8000);

  it('filters, searches and renders markup as text', async () => {
    const lines = ['error: <img src=x>', 'warning: old', 'ok ok'];
    api.endpoints.deploymentLogs.mockResolvedValue({ lines });
    replay(lines);
    await renderDetail({ status: 'failed' });
    await waitFor(() => expect(rows()).toHaveLength(3));
    expect(screen.getByRole('log').querySelector('img')).toBeNull();

    fireEvent.change(screen.getByLabelText('Search logs'), { target: { value: 'ok' } });
    expect(await screen.findByText('2 matches')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^Errors 1/ }));
    expect(rows()).toEqual(['error: <img src=x>']);

    const summary = screen.getByRole('region', { name: 'Error summary' });
    fireEvent.click(within(summary).getByRole('button', { name: 'Jump to first error' }));
    expect(rows()).toHaveLength(3);
    expect(screen.getByRole('button', { name: 'Jump to latest' })).toBeInTheDocument();
  });

  it('stops following on scroll up and resumes from the button', async () => {
    await renderDetail();
    const log = screen.getByRole('log');
    Object.defineProperty(log, 'scrollHeight', { value: 1000 });
    Object.defineProperty(log, 'clientHeight', { value: 100 });
    log.scrollTop = 900;
    fireEvent.scroll(log);
    log.scrollTop = 200;
    fireEvent.scroll(log);
    fireEvent.click(screen.getByRole('button', { name: 'Jump to latest' }));
    expect(log.scrollTop).toBe(1000);
  });
});

describe('DeploymentDetail actions', () => {
  it('promotes a successful GitHub preview after confirmation and opens the new deployment', async () => {
    api.endpoints.promoteDeployment.mockResolvedValue({ ...base, id: 'dep-2' });
    await renderDetail({ environment: 'preview' });
    fireEvent.click(screen.getByRole('button', { name: 'Promote to production' }));
    expect(api.endpoints.promoteDeployment).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Yes, promote' }));
    await waitFor(() => expect(api.endpoints.deployment).toHaveBeenCalledWith('dep-2'));
  });

  it('offers neither promote nor rollback for plain production, and Visit only with a url', async () => {
    await renderDetail();
    expect(button('Promote to production')).toBeNull();
    expect(button('Instant rollback')).toBeNull();
    expect(button('Cancel')).toBeNull();
    expect(screen.queryByRole('link', { name: /Visit/ })).toBeNull();
    expect(button('Redeploy')).not.toBeNull();
  });

  it('offers rollback for a retained release that is not live', async () => {
    await renderDetail({ rollbackable: true });
    expect(button('Instant rollback')).not.toBeNull();
  });

  it('offers Visit but not rollback for the live release', async () => {
    await renderDetail({ rollbackable: true, url: 'https://site.test' });
    expect(button('Instant rollback')).toBeNull();
    expect(screen.getByRole('link', { name: /Visit/ })).toHaveAttribute('href', 'https://site.test');
  });

  it('hides redeploy and promote for ZIP previews', async () => {
    await renderDetail({ environment: 'preview', source: 'zip' });
    expect(button('Redeploy')).toBeNull();
    expect(button('Retry')).toBeNull();
    expect(button('Promote to production')).toBeNull();
  });

  it.each([['queued', true], ['building', true], ['publishing', false], ['failed', false]] as const)(
    'cancel for %s: %s', async (status, expected) => {
      await renderDetail({ status, finishedAt: undefined });
      expect(button('Cancel') !== null).toBe(expected);
    });

  it('hides redeploy for a ZIP release that is no longer retained', async () => {
    await renderDetail({ source: 'zip', rollbackable: false });
    expect(button('Redeploy')).toBeNull();
  });

  it('does not pull the user back when an action finishes after they left', async () => {
    let finish: (d: Deployment) => void = () => {};
    api.endpoints.redeploy.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
    api.endpoints.deployment.mockImplementation(async (id) => ({ ...base, id }));
    render(
      <MemoryRouter initialEntries={['/deployments/dep-1']}>
        <Routes>
          <Route path="/deployments/:id" element={<DeploymentDetail />} />
          <Route path="/projects/:id" element={<p>project page</p>} />
        </Routes>
      </MemoryRouter>,
    );
    fireEvent.click(await screen.findByRole('button', { name: 'Redeploy' }));
    fireEvent.click(screen.getByRole('link', { name: /Project/ }));
    await act(async () => finish({ ...base, id: 'dep-2' }));
    expect(screen.getByText('project page')).toBeInTheDocument();
  });

  it('marks a cancel during the build on the building step', async () => {
    await renderDetail({ status: 'cancelled' });
    expect(screen.getByText('building').closest('li')).toHaveTextContent('(cancelled)');
  });

  it('says when a deployment failed before building', async () => {
    await renderDetail({ status: 'failed', startedAt: undefined });
    expect(screen.getByText('Failed before building.')).toBeInTheDocument();
  });
});
