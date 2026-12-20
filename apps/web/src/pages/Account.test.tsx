import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import Account from './Account';
import type { User } from '../lib/types';

const auth = vi.hoisted(() => ({
  user: null as User | null,
  supabaseMode: true,
  signOut: vi.fn(async () => {}),
  linkIdentity: vi.fn(async () => {}),
  resendVerification: vi.fn(async () => {}),
  refreshUser: vi.fn(async () => {}),
}));

vi.mock('../lib/auth', () => ({ useAuth: () => auth }));
const apiMock = vi.hoisted(() => vi.fn(async () => ({})));
const updateMeMock = vi.hoisted(() => vi.fn(async () => ({})));
vi.mock('../lib/api', () => ({
  api: apiMock,
  endpoints: { updateMe: updateMeMock },
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));

const unverified: User = {
  id: 'user-1', email: 'a@b.com', name: 'Prashant', role: 'user',
  emailVerified: false, createdAt: '2026-12-01T10:00:00Z',
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/account']}>
      <Account />
    </MemoryRouter>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  auth.user = unverified;
  auth.supabaseMode = true;
});

describe('Account page', () => {
  it('unverified user sees resend verification and it calls resendVerification with their email', async () => {
    renderPage();
    expect(screen.getByRole('alert')).toHaveTextContent(/not verified yet/);
    fireEvent.click(screen.getByRole('button', { name: 'Resend verification email' }));
    await waitFor(() => expect(auth.resendVerification).toHaveBeenCalledWith('a@b.com'));
    expect(await screen.findByRole('status')).toHaveTextContent('Verification email resent.');
  });

  it('verified user sees no verification banner or resend button', () => {
    auth.user = { ...unverified, emailVerified: true };
    renderPage();
    expect(screen.queryByText(/not verified yet/)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Resend verification email' })).not.toBeInTheDocument();
  });

  it('identity linking buttons call linkIdentity with the right provider', async () => {
    renderPage();
    fireEvent.click(screen.getByRole('button', { name: 'Link Google' }));
    await waitFor(() => expect(auth.linkIdentity).toHaveBeenCalledWith('google'));
    fireEvent.click(screen.getByRole('button', { name: 'Link GitHub' }));
    await waitFor(() => expect(auth.linkIdentity).toHaveBeenCalledWith('github'));
    expect(auth.linkIdentity).toHaveBeenCalledTimes(2);
  });

  it('linkIdentity failure surfaces as an alert', async () => {
    auth.linkIdentity.mockRejectedValueOnce(new Error('Manual linking is disabled'));
    renderPage();
    fireEvent.click(screen.getByRole('button', { name: 'Link Google' }));
    expect(await screen.findByText('Manual linking is disabled')).toBeInTheDocument();
  });

  it('local dev mode hides linking buttons and resend, explains Supabase requirement', () => {
    auth.supabaseMode = false;
    renderPage();
    expect(screen.queryByRole('button', { name: 'Link Google' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Link GitHub' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Resend verification email' })).not.toBeInTheDocument();
    expect(screen.getByText(/Local dev mode/)).toBeInTheDocument();
  });

  it('delete account sends DELETE /api/me, then signs out', async () => {
    renderPage();
    fireEvent.click(screen.getByRole('button', { name: 'Delete my account' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Yes, delete my account' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/api/me', { method: 'DELETE' }));
    await waitFor(() => expect(auth.signOut).toHaveBeenCalled());
  });

  it('renders profile details and allows editing name', async () => {
    renderPage();
    const input = screen.getByLabelText('Name');
    expect(input).toHaveValue('Prashant');
    expect(screen.getByText('a@b.com')).toBeInTheDocument();

    fireEvent.change(input, { target: { value: 'Prashant S' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(updateMeMock).toHaveBeenCalledWith({ name: 'Prashant S', avatarUrl: '' }));
    expect(auth.refreshUser).toHaveBeenCalled();
  });
});
