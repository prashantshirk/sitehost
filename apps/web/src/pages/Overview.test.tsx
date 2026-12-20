import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import Overview from './Overview';
import type { GithubStatus, Project, Usage } from '../lib/types';

const endpoints = vi.hoisted(() => ({
  usage: vi.fn<() => Promise<Usage>>(),
  projects: vi.fn<() => Promise<Project[]>>(),
  githubStatus: vi.fn<() => Promise<GithubStatus>>(),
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
  endpoints.projectDeployments.mockResolvedValue([]);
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
