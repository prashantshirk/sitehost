import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ResetPassword from './ResetPassword';

const sb = vi.hoisted(() => ({
  session: null as { user: { id: string } } | null,
  updateUser: vi.fn(),
  authCallback: null as ((event: string, session: unknown) => void) | null,
}));

vi.mock('../lib/supabase', () => ({
  supabaseConfigured: true,
  supabase: {
    auth: {
      getSession: vi.fn(async () => ({ data: { session: sb.session } })),
      onAuthStateChange: vi.fn((cb: (event: string, session: unknown) => void) => {
        sb.authCallback = cb;
        return { data: { subscription: { unsubscribe: vi.fn() } } };
      }),
      updateUser: sb.updateUser,
    },
  },
}));

vi.mock('../lib/api', () => ({
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/reset-password']}>
      <Routes>
        <Route path="/reset-password" element={<ResetPassword />} />
        <Route path="/" element={<p>Dashboard home</p>} />
        <Route path="/login" element={<p>Login page</p>} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  sb.session = null;
  sb.authCallback = null;
  sb.updateUser.mockResolvedValue({ data: {}, error: null });
});

describe('ResetPassword page', () => {
  it('without a recovery session shows the invalid-link state, no form', async () => {
    renderPage();
    expect(screen.getByRole('heading', { name: 'Set a new password' })).toBeInTheDocument();
    expect(await screen.findByText(/needs a valid password-reset link/)).toBeInTheDocument();
    expect(screen.queryByLabelText('New password')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'login page' })).toHaveAttribute('href', '/login');
    expect(sb.updateUser).not.toHaveBeenCalled();
  });

  it('with a recovery session, matching passwords call updateUser and show success', async () => {
    sb.session = { user: { id: 'user-1' } };
    renderPage();

    fireEvent.change(await screen.findByLabelText('New password'), { target: { value: 'new-password-1' } });
    fireEvent.change(screen.getByLabelText('Confirm password'), { target: { value: 'new-password-1' } });
    fireEvent.click(screen.getByRole('button', { name: 'Update password' }));

    await waitFor(() => expect(sb.updateUser).toHaveBeenCalledWith({ password: 'new-password-1' }));
    expect(await screen.findByRole('status')).toHaveTextContent(/Password updated/);
  });

  it('PASSWORD_RECOVERY auth event also unlocks the form', async () => {
    renderPage();
    expect(await screen.findByText(/needs a valid password-reset link/)).toBeInTheDocument();
    sb.authCallback?.('PASSWORD_RECOVERY', { user: { id: 'user-1' } });
    expect(await screen.findByLabelText('New password')).toBeInTheDocument();
  });

  it('mismatched passwords are rejected without calling updateUser', async () => {
    sb.session = { user: { id: 'user-1' } };
    renderPage();
    fireEvent.change(await screen.findByLabelText('New password'), { target: { value: 'new-password-1' } });
    fireEvent.change(screen.getByLabelText('Confirm password'), { target: { value: 'different-pass-2' } });
    fireEvent.click(screen.getByRole('button', { name: 'Update password' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Passwords do not match.');
    expect(sb.updateUser).not.toHaveBeenCalled();
  });

  it('surfaces updateUser errors as an alert', async () => {
    sb.session = { user: { id: 'user-1' } };
    sb.updateUser.mockResolvedValue({ data: {}, error: new Error('Password is too weak') });
    renderPage();
    fireEvent.change(await screen.findByLabelText('New password'), { target: { value: 'new-password-1' } });
    fireEvent.change(screen.getByLabelText('Confirm password'), { target: { value: 'new-password-1' } });
    fireEvent.click(screen.getByRole('button', { name: 'Update password' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Password is too weak');
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });
});
