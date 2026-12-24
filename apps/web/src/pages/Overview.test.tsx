import { act, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import Overview from './Overview';
import type { Deployment, GithubStatus, Project, Usage } from '../lib/types';

const endpoints = vi.hoisted(() => ({
  usage: vi.fn<() => Promise<Usage>>(),
  projects: vi.fn<() => Promise<Project[]>>(),
  githubStatus: vi.fn<() => Promise<GithubStatus>>(),
  deployments: vi.fn<() => Promise<Deployment[]>>(),
  projectDeployments: vi.fn(async () => []),
}));

vi.mock('../lib/api', () => ({
  endpoints,
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));

const baseUsage: Usage = {
  projects: 1, projectsLimit: 5, storageBytes: 2048, storageLimitBytes: 500 * 1024 * 1024,
  deploymentsTotal: 3, queuedJobs: 0,
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/']}>
      <Overview />
    </MemoryRouter>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  endpoints.projects.mockResolvedValue([]);
  endpoints.githubStatus.mockResolvedValue({ configured: false });
  endpoints.deployments.mockResolvedValue([]);
});

describe('Overview bandwidth', () => {
  it('shows measured bandwidth when the publisher reported it', async () => {
    endpoints.usage.mockResolvedValue({ ...baseUsage, bandwidthBytes: 1536, bandwidthMeasured: true });
    renderPage();
    expect(await screen.findByText(/Bandwidth:/)).toBeInTheDocument();
    expect(screen.getByText('1.5 KB measured')).toBeInTheDocument();
    expect(screen.queryByText('not measured yet')).not.toBeInTheDocument();
  });

  it('shows not-measured state when publisher has not reported', async () => {
    endpoints.usage.mockResolvedValue({ ...baseUsage, bandwidthBytes: 0, bandwidthMeasured: false });
    renderPage();
    expect(await screen.findByText('not measured yet')).toBeInTheDocument();
    expect(screen.queryByText(/measured$/)).not.toBeInTheDocument();
  });

  it('shows not-measured state when bandwidth fields are absent (older API)', async () => {
    endpoints.usage.mockResolvedValue(baseUsage);
    renderPage();
    expect(await screen.findByText('not measured yet')).toBeInTheDocument();
  });

  it('measured flag with absent bytes does not fabricate 0 measured', async () => {
    endpoints.usage.mockResolvedValue({ ...baseUsage, bandwidthMeasured: true });
    renderPage();
    expect(await screen.findByText('not measured yet')).toBeInTheDocument();
    expect(screen.queryByText(/measured$/)).not.toBeInTheDocument();
  });

  it('measured flag with negative bytes does not render negative bandwidth', async () => {
    endpoints.usage.mockResolvedValue({ ...baseUsage, bandwidthBytes: -2048, bandwidthMeasured: true });
    renderPage();
    expect(await screen.findByText('not measured yet')).toBeInTheDocument();
    expect(screen.queryByText(/-/)).not.toBeInTheDocument();
  });

  it('renders usage summary cards', async () => {
    endpoints.usage.mockResolvedValue({ ...baseUsage, bandwidthBytes: 10 * 1024 * 1024, bandwidthMeasured: true });
    renderPage();
    expect(await screen.findByText('10.0 MB measured')).toBeInTheDocument();
    expect(screen.getByText(/\/ 5/)).toBeInTheDocument();
    expect(screen.getByText('No deployments yet')).toBeInTheDocument();
  });
});

const project: Project = {
  id: 'proj-1', ownerId: 'user-1', name: 'Portfolio', slug: 'portfolio',
  framework: 'plain', rootDir: '.', packageManager: 'npm', nodeVersion: '22',
  spaFallback: false, status: 'active', storageBytes: 2048, productionUrl: 'https://portfolio.example.com',
  createdAt: '2026-12-19T10:00:00Z', updatedAt: '2026-12-19T11:00:00Z',
};
const deployment = (status: Deployment['status']): Deployment => ({
  id: 'dep-1', projectId: 'proj-1', source: 'github', status, framework: 'plain',
  commitMessage: 'Fix header', branch: 'main', environment: 'production',
  queuedAt: '2026-12-19T11:00:00Z', createdAt: '2026-12-19T11:00:00Z',
});

describe('Overview projects and polling', () => {
  afterEach(() => { vi.useRealTimers(); });

  it('shows project cards from a single deployments request', async () => {
    endpoints.usage.mockResolvedValue(baseUsage);
    endpoints.projects.mockResolvedValue([project]);
    endpoints.deployments.mockResolvedValue([deployment('success')]);
    renderPage();
    expect(await screen.findByRole('link', { name: 'Portfolio' })).toHaveAttribute('href', '/projects/proj-1');
    expect(screen.getAllByText('Fix header').length).toBeGreaterThan(0);
    expect(endpoints.deployments).toHaveBeenCalledTimes(1);
    expect(endpoints.projectDeployments).not.toHaveBeenCalled();
  });

  it('polls while a deployment is active without a skeleton and stops when it finishes', async () => {
    vi.useFakeTimers();
    endpoints.usage.mockResolvedValue(baseUsage);
    endpoints.projects.mockResolvedValue([project]);
    endpoints.deployments.mockResolvedValueOnce([deployment('building')]).mockResolvedValue([deployment('success')]);
    renderPage();
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(endpoints.deployments).toHaveBeenCalledTimes(1);
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(endpoints.deployments).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole('status', { name: 'Loading overview…' })).not.toBeInTheDocument();
    await act(() => vi.advanceTimersByTimeAsync(30000));
    expect(endpoints.deployments).toHaveBeenCalledTimes(2);
  });

  it('reports a deployments failure instead of claiming there are none', async () => {
    endpoints.usage.mockResolvedValue(baseUsage);
    endpoints.projects.mockResolvedValue([project]);
    endpoints.deployments.mockRejectedValue(new Error('boom'));
    renderPage();
    expect(await screen.findByRole('alert')).toHaveTextContent('boom');
    expect(screen.queryByText('No deployments yet')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Portfolio' })).toBeInTheDocument();
  });

  it('keeps the projects on screen while retrying deployments', async () => {
    endpoints.usage.mockResolvedValue(baseUsage);
    endpoints.projects.mockResolvedValue([project]);
    endpoints.deployments.mockRejectedValueOnce(new Error('boom')).mockReturnValue(new Promise(() => {}));
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
    await act(async () => {});
    expect(screen.getByRole('link', { name: 'Portfolio' })).toBeInTheDocument();
    expect(screen.queryByRole('status', { name: 'Loading overview…' })).not.toBeInTheDocument();
  });
});
