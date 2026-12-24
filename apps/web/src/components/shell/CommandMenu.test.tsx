import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { CommandMenu } from './CommandMenu';
import type { Project, Role } from '../../lib/types';

const mocks = vi.hoisted(() => ({
  projects: vi.fn<() => Promise<Project[]>>(),
  role: 'user' as Role,
}));

vi.mock('../../lib/api', () => ({
  endpoints: { projects: mocks.projects },
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));
vi.mock('../../lib/auth', () => ({ useAuth: () => ({ user: { role: mocks.role }, signOut: vi.fn() }) }));
vi.mock('../../lib/theme', () => ({ useTheme: () => ({ toggle: vi.fn() }) }));

const project = {
  id: 'proj-1', name: 'Portfolio', slug: 'portfolio', status: 'active', productionUrl: 'https://portfolio.example.com',
} as Project;

function Location() {
  const { pathname, search } = useLocation();
  return <p data-testid="location">{pathname + search}</p>;
}

function renderMenu() {
  render(
    <MemoryRouter>
      <CommandMenu open onOpenChange={() => {}} />
      <Location />
    </MemoryRouter>,
  );
  return screen.getByRole('combobox');
}

const selected = () => screen.getByRole('option', { selected: true });

beforeEach(() => {
  mocks.role = 'user';
  mocks.projects.mockReset().mockResolvedValue([project]);
});

describe('CommandMenu', () => {
  it('moves with the keyboard, wraps around and tracks aria-activedescendant', async () => {
    const input = renderMenu();
    await screen.findByRole('option', { name: 'Portfolio' });
    const options = screen.getAllByRole('option');
    const last = options[options.length - 1];
    expect(selected()).toBe(options[0]);
    fireEvent.keyDown(input, { key: 'ArrowUp' });
    expect(selected()).toBe(last);
    expect(input).toHaveAttribute('aria-activedescendant', last.id);
    fireEvent.keyDown(input, { key: 'ArrowDown' });
    expect(selected()).toBe(options[0]);
    fireEvent.keyDown(input, { key: 'End' });
    expect(selected()).toBe(last);
    fireEvent.keyDown(input, { key: 'Home' });
    expect(selected()).toBe(options[0]);
  });

  it('offers project destinations on a name match and opens the chosen one with Enter', async () => {
    const input = renderMenu();
    await screen.findByRole('option', { name: 'Portfolio' });
    fireEvent.change(input, { target: { value: 'port' } });
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual([
      'Portfolio', 'Portfolio / Deployments', 'Portfolio / Environment variables', 'Portfolio / Settings', 'Portfolio / Visit site',
    ]);
    fireEvent.keyDown(input, { key: 'ArrowDown' });
    fireEvent.keyDown(input, { key: 'ArrowDown' });
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(screen.getByTestId('location')).toHaveTextContent('/projects/proj-1?tab=env');
  });

  it('keeps pages and actions working when projects fail to load', async () => {
    mocks.projects.mockRejectedValue(new Error('down'));
    const input = renderMenu();
    expect(await screen.findByText('Projects could not be loaded.')).toBeInTheDocument();
    fireEvent.change(input, { target: { value: 'new project' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(screen.getByTestId('location')).toHaveTextContent('/projects/new');
  });

  it('gives every option an id without spaces', async () => {
    renderMenu();
    await screen.findByRole('option', { name: 'Portfolio' });
    expect(screen.getAllByRole('option').filter((o) => /\s/.test(o.id))).toEqual([]);
  });

  it('lists Admin only for admins', async () => {
    renderMenu();
    await screen.findByRole('option', { name: 'Portfolio' });
    expect(screen.queryByRole('option', { name: 'Admin' })).not.toBeInTheDocument();
  });

  it('lists Admin for an admin', async () => {
    mocks.role = 'admin';
    renderMenu();
    await screen.findByRole('option', { name: 'Portfolio' });
    expect(screen.getByRole('option', { name: 'Admin' })).toBeInTheDocument();
  });
});
