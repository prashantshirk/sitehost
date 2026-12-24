import { act, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import Deployments from './Deployments';
import type { Deployment } from '../lib/types';

const endpoints = vi.hoisted(() => ({ deployments: vi.fn<() => Promise<Deployment[]>>() }));

vi.mock('../lib/api', () => ({
  endpoints,
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));

const base: Deployment = {
  id: 'dep-1', projectId: 'proj-1', projectName: 'Portfolio', source: 'github', status: 'success', framework: 'astro',
  environment: 'production', commitMessage: 'Add hero', commitSha: 'aaaaaaa1111', branch: 'main',
  queuedAt: '2026-12-19T11:00:00Z', createdAt: '2026-12-19T11:00:00Z', finishedAt: '2026-12-19T11:00:09Z',
};
const other: Deployment = {
  ...base, id: 'dep-2', projectId: 'proj-2', projectName: 'Blog', status: 'failed', environment: 'preview',
  commitMessage: 'Fix footer', commitSha: 'bbbbbbb2222', branch: 'feat/footer',
};

function Search() {
  return <output data-testid="search">{useLocation().search}</output>;
}
const renderAt = (url: string) => render(<MemoryRouter initialEntries={[url]}><Deployments /><Search /></MemoryRouter>);

beforeEach(() => {
  vi.clearAllMocks();
  endpoints.deployments.mockResolvedValue([base, other]);
});

describe('Deployments filters', () => {
  it('applies filters from the URL', async () => {
    renderAt('/deployments?environment=preview');
    expect(await screen.findByText('Fix footer')).toBeInTheDocument();
    expect(screen.queryByText('Add hero')).not.toBeInTheDocument();
  });

  it.each([
    ['Filter by status', 'failed', 'status=failed'],
    ['Filter by environment', 'preview', 'environment=preview'],
    ['Filter by project', 'proj-2', 'project=proj-2'],
    ['Search deployments', 'footer', 'q=footer'],
    ['Search deployments', 'bbbbbbb', 'q=bbbbbbb'],
    ['Search deployments', 'blog', 'q=blog'],
  ])('%s = %s narrows the list and updates the URL', async (label, value, query) => {
    renderAt('/deployments');
    await screen.findByText('Add hero');
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
    expect(screen.getByText('Fix footer')).toBeInTheDocument();
    expect(screen.queryByText('Add hero')).not.toBeInTheDocument();
    expect(screen.getByTestId('search')).toHaveTextContent(query);
  });

  it('picks up a deployment started elsewhere while idle', async () => {
    vi.useFakeTimers();
    endpoints.deployments.mockResolvedValueOnce([base]).mockResolvedValue([base, other]);
    renderAt('/deployments');
    await act(() => vi.advanceTimersByTimeAsync(0));
    await act(() => vi.advanceTimersByTimeAsync(60000));
    expect(screen.getByText('Fix footer')).toBeInTheDocument();
    vi.useRealTimers();
  });

  it('clears filters from the empty state', async () => {
    renderAt('/deployments?q=zzz&status=failed');
    fireEvent.click(await screen.findByRole('button', { name: 'Clear filters' }));
    expect(screen.getByText('Add hero')).toBeInTheDocument();
    expect(screen.getByLabelText('Search deployments')).toHaveValue('');
    expect(screen.getByTestId('search')).toBeEmptyDOMElement();
  });
});
