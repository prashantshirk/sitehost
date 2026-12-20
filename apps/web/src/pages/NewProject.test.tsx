import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import NewProject from './NewProject';
import type { GithubRepository, GithubStatus, Project } from '../lib/types';

const endpoints = vi.hoisted(() => ({
  githubStatus: vi.fn<() => Promise<GithubStatus>>(),
  githubRepositories: vi.fn<() => Promise<GithubRepository[]>>(),
  createProject: vi.fn(),
  linkGithubRepository: vi.fn(),
  createDeployment: vi.fn(),
  registerGithubInstallation: vi.fn(),
  claimGithubInstallationsOAuth: vi.fn(),
  detectGithubRepository: vi.fn(),
}));
const uploadZip = vi.hoisted(() => vi.fn());

vi.mock('../lib/api', () => ({
  endpoints,
  uploadZip,
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));

const created: Project = {
  id: 'proj-new', ownerId: 'user-1', name: 'My Portfolio', slug: 'my-portfolio',
  framework: 'plain', rootDir: '.', packageManager: 'npm', nodeVersion: '22',
  spaFallback: false, status: 'active', storageBytes: 0,
  productionUrl: 'https://my-portfolio.example.com',
  createdAt: '2026-12-19T10:00:00Z', updatedAt: '2026-12-19T10:00:00Z',
};

const repo: GithubRepository = {
  id: 'repo-1', installationId: 'inst-1', githubRepoId: 42,
  fullName: 'prashant/portfolio', defaultBranch: 'main', productionBranch: 'main',
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/projects/new']}>
      <Routes>
        <Route path="/projects/new" element={<NewProject />} />
        <Route path="/projects/:id" element={<p>Project detail page</p>} />
        <Route path="/deployments/:id" element={<p>Deployment page</p>} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  endpoints.githubStatus.mockResolvedValue({ configured: false });
  endpoints.githubRepositories.mockResolvedValue([]);
  endpoints.createProject.mockResolvedValue(created);
  endpoints.linkGithubRepository.mockResolvedValue({});
  endpoints.createDeployment.mockResolvedValue({ id: 'dep-new' });
  endpoints.detectGithubRepository.mockResolvedValue({
    framework: 'plain', packageManager: 'npm', spaFallback: false, detected: false,
  });
});

describe('NewProject ZIP tab', () => {
  it('creates a project with slug derived from the name and navigates to it', async () => {
    renderPage();
    fireEvent.change(screen.getByLabelText('Project name'), { target: { value: 'My Portfolio' } });
    expect(screen.getByLabelText('Slug')).toHaveValue('my-portfolio');

    fireEvent.click(screen.getByRole('button', { name: 'Create project' }));
    await waitFor(() => expect(endpoints.createProject).toHaveBeenCalledWith(expect.objectContaining({
      name: 'My Portfolio', slug: 'my-portfolio', framework: 'plain',
    })));
    expect(await screen.findByText('Project detail page')).toBeInTheDocument();
    expect(uploadZip).not.toHaveBeenCalled();
  });

  it('shows slug validation error and disables submit for a too-short slug', () => {
    renderPage();
    fireEvent.change(screen.getByLabelText('Project name'), { target: { value: 'ab' } });
    expect(screen.getByText('At least 3 characters.')).toBeInTheDocument();
    expect(screen.getByLabelText('Slug')).toHaveAttribute('aria-invalid', 'true');
    expect(screen.getByRole('button', { name: 'Create project' })).toBeDisabled();
    expect(endpoints.createProject).not.toHaveBeenCalled();
  });

  it('shows slug validation error for consecutive hyphens in a manual slug', () => {
    renderPage();
    fireEvent.change(screen.getByLabelText('Project name'), { target: { value: 'Portfolio' } });
    fireEvent.change(screen.getByLabelText('Slug'), { target: { value: 'my--site' } });
    expect(screen.getByText('No consecutive hyphens.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Create project' })).toBeDisabled();
  });

  it('surfaces createProject API errors as an alert', async () => {
    endpoints.createProject.mockRejectedValue(new Error('Slug already taken'));
    renderPage();
    fireEvent.change(screen.getByLabelText('Project name'), { target: { value: 'My Portfolio' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create project' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Slug already taken');
  });
});

describe('NewProject GitHub tab', () => {
  it('configured but no repos: shows install link', async () => {
    endpoints.githubStatus.mockResolvedValue({
      configured: true, installUrl: 'https://github.com/apps/sitehost/installations/new',
    });
    endpoints.githubRepositories.mockResolvedValue([]);
    renderPage();
    fireEvent.click(screen.getByRole('tab', { name: /Import Git Repository/ }));
    expect(await screen.findByText(/Connect your GitHub account/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Connect GitHub/ })).toHaveAttribute(
      'href', 'https://github.com/apps/sitehost/installations/new',
    );
    expect(screen.getByRole('button', { name: 'Import repository' })).toBeDisabled();
  });

  it('not configured: explains GitHub is unavailable', async () => {
    renderPage();
    fireEvent.click(screen.getByRole('tab', { name: /Import Git Repository/ }));
    expect(await screen.findByText(/GitHub is not configured/)).toBeInTheDocument();
  });

  it('repos exist: list renders, selecting one fills branch and imports with initial deployment', async () => {
    endpoints.githubStatus.mockResolvedValue({ configured: true, installUrl: 'https://github.com/apps/sitehost' });
    endpoints.githubRepositories.mockResolvedValue([
      repo,
      { ...repo, id: 'repo-2', fullName: 'prashant/blog', projectId: 'proj-9' },
    ]);
    renderPage();
    fireEvent.click(screen.getByRole('tab', { name: /Import Git Repository/ }));

    const select = await screen.findByLabelText('Repository');
    expect(screen.getByRole('option', { name: 'prashant/portfolio' })).toBeInTheDocument();
    expect(screen.getByRole('option', { name: /prashant\/blog \(already linked\)/ })).toBeDisabled();

    fireEvent.change(select, { target: { value: 'repo-1' } });
    expect(screen.getByLabelText('Production branch')).toHaveValue('main');
    expect(screen.getByLabelText('Project name')).toHaveValue('portfolio');

    fireEvent.click(screen.getByRole('button', { name: 'Import repository' }));
    await waitFor(() => expect(endpoints.linkGithubRepository).toHaveBeenCalledWith({
      repositoryId: 'repo-1', projectId: 'proj-new', productionBranch: 'main',
    }));
    expect(endpoints.createDeployment).toHaveBeenCalledWith('proj-new', 'repo-1');
    expect(await screen.findByText('Deployment page')).toBeInTheDocument();
  });

  it('auto-detects framework and package manager when selecting a repository', async () => {
    endpoints.githubStatus.mockResolvedValue({ configured: true, installUrl: 'https://github.com/apps/sitehost' });
    endpoints.githubRepositories.mockResolvedValue([repo]);
    endpoints.detectGithubRepository.mockResolvedValue({
      framework: 'react-vite', packageManager: 'pnpm', spaFallback: true, detected: true,
    });
    renderPage();
    fireEvent.click(screen.getByRole('tab', { name: /Import Git Repository/ }));

    fireEvent.click(await screen.findByRole('button', { name: 'Select' }));
    expect(await screen.findByText('Auto-detected: React (Vite) · pnpm')).toBeInTheDocument();
    expect(screen.queryByRole('radio', { name: 'React (Vite)' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Configure build settings/ }));
    expect(screen.getByRole('radio', { name: 'React (Vite)' })).toHaveAttribute('aria-checked', 'true');
  });
});
