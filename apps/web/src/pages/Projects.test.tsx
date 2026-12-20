import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import Projects from './Projects';
import type { Deployment, Project } from '../lib/types';

const endpoints = vi.hoisted(() => ({
  projects: vi.fn<() => Promise<Project[]>>(),
  projectDeployments: vi.fn<(id: string) => Promise<Deployment[]>>(),
}));

vi.mock('../lib/api', () => ({
  endpoints,
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));

const project: Project = {
  id: 'proj-1', ownerId: 'user-1', name: 'Portfolio', slug: 'portfolio',
  framework: 'react-vite', rootDir: '.', packageManager: 'npm', nodeVersion: '22',
  spaFallback: true, status: 'active', storageBytes: 2048,
  productionUrl: 'https://portfolio.example.com',
  createdAt: '2026-12-19T10:00:00Z', updatedAt: '2026-12-19T11:00:00Z',
};
const paused: Project = {
  ...project, id: 'proj-2', name: 'Old Blog', slug: 'old-blog',
  framework: 'astro', status: 'paused', productionUrl: 'https://old-blog.example.com',
};
const lastDeployment: Deployment = {
  id: 'dep-1', projectId: 'proj-1', source: 'zip', status: 'success',
  framework: 'react-vite', queuedAt: '2026-12-19T11:00:00Z',
  createdAt: '2026-12-19T11:00:00Z',
};

function renderProjects() {
  return render(
    <MemoryRouter>
      <Projects />
    </MemoryRouter>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  endpoints.projectDeployments.mockResolvedValue([lastDeployment]);
});

describe('Projects page', () => {
  it('renders project cards with status, url and last deployment', async () => {
    endpoints.projects.mockResolvedValue([project, paused]);
    renderProjects();

    expect(await screen.findByText('Portfolio')).toBeInTheDocument();
    expect(screen.getByText('portfolio')).toBeInTheDocument();
    expect(screen.getByText('active')).toBeInTheDocument();
    expect(screen.getByText('paused')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'https://portfolio.example.com' })).toHaveAttribute(
      'href', 'https://portfolio.example.com',
    );
    expect(screen.getAllByText('Ready').length).toBeGreaterThan(0);
    expect(endpoints.projectDeployments).toHaveBeenCalledWith('proj-1');
  });

  it('filters by search query and status', async () => {
    endpoints.projects.mockResolvedValue([project, paused]);
    renderProjects();
    await screen.findByText('Portfolio');

    fireEvent.change(screen.getByLabelText('Search projects'), { target: { value: 'blog' } });
    expect(screen.queryByText('Portfolio')).not.toBeInTheDocument();
    expect(screen.getByText('Old Blog')).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('Search projects'), { target: { value: '' } });
    fireEvent.change(screen.getByLabelText('Filter by status'), { target: { value: 'active' } });
    expect(screen.getByText('Portfolio')).toBeInTheDocument();
    expect(screen.queryByText('Old Blog')).not.toBeInTheDocument();
  });

  it('shows empty state with create action when no projects', async () => {
    endpoints.projects.mockResolvedValue([]);
    renderProjects();
    expect(await screen.findByText('No projects yet')).toBeInTheDocument();
    expect(screen.getAllByRole('link', { name: 'New project' }).length).toBeGreaterThan(0);
  });

  it('shows no-match state when filter excludes everything', async () => {
    endpoints.projects.mockResolvedValue([project]);
    renderProjects();
    await screen.findByText('Portfolio');
    fireEvent.change(screen.getByLabelText('Search projects'), { target: { value: 'zzz' } });
    expect(screen.getByText('No projects match')).toBeInTheDocument();
  });

  it('shows error state when API fails', async () => {
    endpoints.projects.mockRejectedValue(new Error('API unreachable'));
    renderProjects();
    expect(await screen.findByRole('alert')).toHaveTextContent('API unreachable');
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });
});
