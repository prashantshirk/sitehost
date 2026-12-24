import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import ProjectDetail from './ProjectDetail';
import type { Deployment, EnvVar, Project } from '../lib/types';

const endpoints = vi.hoisted(() => ({
  project: vi.fn<(id: string) => Promise<Project>>(),
  projectDeployments: vi.fn<(id: string) => Promise<Deployment[]>>(),
  envVars: vi.fn<() => Promise<EnvVar[]>>(),
  putEnvVar: vi.fn<(id: string, key: string, value: string) => Promise<unknown>>(),
  createDeployment: vi.fn(),
  updateProject: vi.fn(),
  deleteProject: vi.fn(),
  rollback: vi.fn(),
  githubRepositoryBranches: vi.fn(),
}));
const uploadZip = vi.hoisted(() => vi.fn());
const toast = vi.hoisted(() => vi.fn());

vi.mock('../lib/api', () => ({
  endpoints,
  uploadZip,
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));
vi.mock('../components/ui/sonner', () => ({ toast }));

const project: Project = {
  id: 'proj-1', ownerId: 'user-1', name: 'Portfolio', slug: 'portfolio',
  framework: 'react-vite', rootDir: '.', packageManager: 'npm', nodeVersion: '22',
  spaFallback: true, status: 'active', storageBytes: 2048,
  currentDeploymentId: 'dep-current', productionUrl: 'https://portfolio.example.com',
  githubRepoId: 'repo-1', githubRepoFullName: 'me/site', productionBranch: 'main',
  createdAt: '2026-12-19T10:00:00Z', updatedAt: '2026-12-19T11:00:00Z',
};

const deployment = (id: string, extra: Partial<Deployment> = {}): Deployment => ({
  id, projectId: 'proj-1', source: 'github', status: 'success', framework: 'react-vite',
  environment: 'production', commitMessage: `message ${id}`,
  queuedAt: '2026-12-19T11:00:00Z', createdAt: '2026-12-19T11:00:00Z', ...extra,
});

function renderPage(tab = '', state?: unknown) {
  return render(
    <MemoryRouter initialEntries={[{ pathname: '/projects/proj-1', search: tab && `?tab=${tab}`, state }]}>
      <Routes>
        <Route path="/projects/:id" element={<ProjectDetail />} />
        <Route path="/projects" element={<p>projects list</p>} />
        <Route path="/deployments/:id" element={<p>deployment page</p>} />
      </Routes>
    </MemoryRouter>,
  );
}

const paste = (text: string) =>
  fireEvent.paste(screen.getByLabelText('Key'), { clipboardData: { getData: () => text } });

beforeEach(() => {
  vi.resetAllMocks();
  endpoints.project.mockResolvedValue(project);
  endpoints.projectDeployments.mockResolvedValue([deployment('dep-current', { rollbackable: true })]);
  endpoints.envVars.mockResolvedValue([]);
  endpoints.putEnvVar.mockResolvedValue({});
  endpoints.createDeployment.mockResolvedValue(deployment('dep-new'));
  endpoints.githubRepositoryBranches.mockResolvedValue({ branches: ['main', 'feature'] });
});

afterEach(() => vi.useRealTimers());

describe('ProjectDetail tabs', () => {
  it('opens the tab named in the URL', async () => {
    renderPage('settings');
    expect(await screen.findByRole('tab', { name: 'Settings' })).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('region', { name: 'Danger zone' })).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Production deployment' })).not.toBeInTheDocument();
  });

  it('falls back to overview and keeps the notice across tab switches', async () => {
    renderPage('nope', { notice: 'Upload your ZIP again.' });
    expect(await screen.findByRole('region', { name: 'Production deployment' })).toBeInTheDocument();
    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Settings' }), { button: 0 });
    expect(await screen.findByRole('region', { name: 'Danger zone' })).toBeInTheDocument();
    expect(screen.getByText('Upload your ZIP again.')).toBeInTheDocument();
  });

  it('shows Visit only with a live deployment', async () => {
    const view = renderPage();
    expect(await screen.findByRole('link', { name: 'Visit' })).toHaveAttribute('href', project.productionUrl);
    view.unmount();
    endpoints.project.mockResolvedValue({ ...project, currentDeploymentId: undefined });
    renderPage();
    await screen.findByRole('heading', { name: 'Portfolio' });
    expect(screen.queryByRole('link', { name: 'Visit' })).not.toBeInTheDocument();
  });
});

describe('danger zone', () => {
  const all = ['Pause', 'Resume', 'Restore', 'Delete permanently', 'Delete & release subdomain', 'Delete'];
  it.each([
    ['active', 'dep-current', ['Pause', 'Delete']],
    ['active', undefined, ['Pause', 'Delete & release subdomain']],
    ['paused', 'dep-current', ['Resume', 'Delete']],
    ['suspended', 'dep-current', []],
    ['suspended', undefined, []],
    ['deleted', 'dep-current', ['Restore', 'Delete permanently']],
  ] as const)('%s with current=%s', async (status, currentDeploymentId, shown) => {
    endpoints.project.mockResolvedValue({ ...project, status, currentDeploymentId });
    renderPage('settings');
    const zone = within(await screen.findByRole('region', { name: 'Danger zone' }));
    for (const name of all) {
      expect(zone.queryByRole('button', { name }) !== null, name).toBe((shown as readonly string[]).includes(name));
    }
  });

  it('stays on the page when delete fails', async () => {
    endpoints.deleteProject.mockRejectedValue(new Error('publisher down'));
    renderPage('settings');
    fireEvent.click(await screen.findByRole('button', { name: 'Delete' }));
    fireEvent.click(screen.getByRole('button', { name: 'Yes, delete project' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('publisher down');
    expect(screen.queryByText('projects list')).not.toBeInTheDocument();
  });
});

describe('settings save', () => {
  it('shows the error and no success toast when the save fails', async () => {
    endpoints.updateProject.mockRejectedValue(new Error('name taken'));
    renderPage('settings');
    fireEvent.click(await screen.findByRole('button', { name: 'Save general' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('name taken');
    expect(toast).not.toHaveBeenCalled();
  });

  it('toasts on success and sends only that card', async () => {
    endpoints.updateProject.mockResolvedValue(project);
    renderPage('settings');
    fireEvent.click(await screen.findByRole('switch', { name: 'Automatic preview deployments' }));
    await waitFor(() => expect(toast).toHaveBeenCalledWith('Settings saved'));
    expect(endpoints.updateProject).toHaveBeenCalledWith('proj-1', { previewDeployments: true });
  });
});

describe('environment variables', () => {
  it('saves a pasted batch with exactly one redeploy', async () => {
    renderPage('env');
    await screen.findByLabelText('Key');
    paste('A=1\nB=2\nbad-key=3\nC="x=y"');
    expect(screen.getByRole('status')).toHaveTextContent('bad-key');
    expect(screen.getByLabelText('Value')).toHaveAttribute('type', 'password');
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(endpoints.createDeployment).toHaveBeenCalled());
    expect(endpoints.putEnvVar.mock.calls.map((c) => [c[1], c[2]])).toEqual([['A', '1'], ['B', '2'], ['C', 'x=y']]);
    expect(endpoints.createDeployment).toHaveBeenCalledTimes(1);
  });

  it('imports a .env file into rows', async () => {
    renderPage('env');
    const file = new File([''], '.env');
    file.text = async () => 'A=1\nB=2';
    fireEvent.change(await screen.findByLabelText('Import .env file'), { target: { files: [file] } });
    expect(await screen.findByLabelText('Key 2')).toHaveValue('B');
  });

  it('keeps only failed rows and redeploys once', async () => {
    endpoints.putEnvVar.mockImplementation(async (_id, key) => { if (key === 'B') throw new Error('not allowed'); });
    renderPage('env');
    await screen.findByLabelText('Key');
    paste('A=1\nB=2');
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not save: B');
    expect(screen.getByLabelText('Key')).toHaveValue('B');
    expect(screen.queryByLabelText('Key 2')).not.toBeInTheDocument();
    expect(endpoints.createDeployment).toHaveBeenCalledTimes(1);
  });

  it('does not redeploy when nothing was saved', async () => {
    endpoints.putEnvVar.mockRejectedValue(new Error('nope'));
    renderPage('env');
    await screen.findByLabelText('Key');
    paste('A=1\nB=2');
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('A, B');
    expect(endpoints.createDeployment).not.toHaveBeenCalled();
  });
});

describe('deployments', () => {
  it('rollback lists only rollbackable deployments other than the current release', async () => {
    endpoints.projectDeployments.mockResolvedValue([
      deployment('dep-current', { rollbackable: true }),
      deployment('dep-same-release', { rollbackable: true, releaseId: 'dep-current' } as Partial<Deployment>),
      deployment('dep-old', { rollbackable: true }),
      deployment('dep-rollback-of-old', { rollbackable: true, releaseId: 'dep-old' } as Partial<Deployment>),
      deployment('dep-gone', { rollbackable: false }),
      deployment('dep-unknown'),
    ]);
    endpoints.rollback.mockResolvedValue(deployment('dep-rolled'));
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'Instant rollback' }));
    const dialog = within(screen.getByRole('dialog'));
    expect(dialog.getAllByRole('radio')).toHaveLength(1);
    fireEvent.click(dialog.getByRole('radio', { name: /message dep-old/ }));
    fireEvent.click(dialog.getByRole('button', { name: 'Confirm rollback' }));
    expect(await screen.findByText('deployment page')).toBeInTheDocument();
    expect(endpoints.rollback).toHaveBeenCalledWith('dep-old');
  });

  it('filters by environment and creates a preview from another branch', async () => {
    endpoints.projectDeployments.mockResolvedValue([deployment('dep-current')]);
    renderPage('deployments');
    fireEvent.change(await screen.findByLabelText('Filter by environment'), { target: { value: 'preview' } });
    expect(screen.getByText('No deployments match')).toBeInTheDocument();
    await screen.findByRole('option', { name: 'feature' });
    fireEvent.change(screen.getByRole('combobox', { name: 'Deploy branch' }), { target: { value: 'feature' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create preview deployment' }));
    await waitFor(() => expect(endpoints.createDeployment).toHaveBeenCalledWith('proj-1', 'repo-1', { environment: 'preview', branch: 'feature' }));
  });

  it('uploads a ZIP to the preview environment', async () => {
    uploadZip.mockResolvedValue(deployment('dep-zip'));
    renderPage();
    fireEvent.click(await screen.findByRole('radio', { name: 'preview' }));
    const file = new File(['x'], 'site.zip');
    fireEvent.change(screen.getByLabelText(/Site archive/), { target: { files: [file] } });
    fireEvent.click(screen.getByRole('button', { name: 'Upload and deploy' }));
    await waitFor(() => expect(uploadZip).toHaveBeenCalledWith('proj-1', file, expect.any(Function), 'preview'));
  });

  it('polls while building, refreshes the project on finish, then stops', async () => {
    vi.useFakeTimers();
    endpoints.projectDeployments
      .mockResolvedValueOnce([deployment('dep-1', { status: 'building' })])
      .mockRejectedValueOnce(new Error('blip'))
      .mockResolvedValue([deployment('dep-1')]);
    renderPage();
    const tick = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
    await tick(0);
    await tick(4000);
    expect(screen.getByRole('region', { name: 'Production deployment' })).toBeInTheDocument();
    expect(endpoints.project).toHaveBeenCalledTimes(1);
    await tick(4000);
    expect(endpoints.projectDeployments).toHaveBeenCalledTimes(3);
    expect(endpoints.project).toHaveBeenCalledTimes(2);
    await tick(20000);
    expect(endpoints.projectDeployments).toHaveBeenCalledTimes(3);
  });

  it('notices work started elsewhere while idle and says when that refresh fails', async () => {
    vi.useFakeTimers();
    endpoints.projectDeployments.mockResolvedValueOnce([]).mockRejectedValue(new Error('offline'));
    renderPage();
    const tick = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
    await tick(0);
    await tick(60000);
    expect(endpoints.project).toHaveBeenCalledTimes(2);
    expect(endpoints.projectDeployments).toHaveBeenCalledTimes(2);
    expect(screen.getByRole('alert')).toHaveTextContent('Could not refresh: offline');
  });
});
