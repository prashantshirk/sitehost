import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import Login from './Login';

const auth = {
  user: null,
  loading: false,
  supabaseMode: true,
  devLogin: vi.fn(async () => {}),
  signIn: vi.fn(async () => {}),
  signUp: vi.fn(async () => 'Account created. Check your email.'),
  oauth: vi.fn(async () => {}),
  resetPassword: vi.fn(async () => {}),
  linkIdentity: vi.fn(async () => {}),
  resendVerification: vi.fn(async () => {}),
  signOut: vi.fn(async () => {}),
  refreshUser: vi.fn(async () => {}),
};

vi.mock('../lib/auth', () => ({ useAuth: () => auth }));

function renderLogin() {
  return render(
    <MemoryRouter initialEntries={['/login']}>
      <Login />
    </MemoryRouter>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  auth.supabaseMode = true;
  auth.user = null;
  auth.loading = false;
});

describe('Login (Supabase mode)', () => {
  it('renders sign-in form with OAuth options, no Turnstile on sign-in', () => {
    renderLogin();
    expect(screen.getByRole('heading', { name: 'Log in to SiteHost' })).toBeInTheDocument();
    expect(screen.getByLabelText('Email')).toBeInTheDocument();
    expect(screen.getByLabelText('Password')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Continue with Google/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Continue with GitHub/ })).toBeInTheDocument();
    expect(screen.queryByLabelText('Bot protection challenge')).not.toBeInTheDocument();
  });

  it('toggles to signup: name field appears, Turnstile absent without site key', () => {
    renderLogin();
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }));
    expect(screen.getByRole('heading', { name: 'Create account' })).toBeInTheDocument();
    expect(screen.getByLabelText('Name')).toBeInTheDocument();
    expect(screen.getByLabelText('Password')).toHaveAttribute('autocomplete', 'new-password');
    // VITE_TURNSTILE_SITE_KEY is unset in tests, so no widget is rendered.
    expect(screen.queryByLabelText('Bot protection challenge')).not.toBeInTheDocument();
  });

  it('submits sign-in credentials (trimmed email) to auth', async () => {
    renderLogin();
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: '  a@b.com ' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'hunter2!' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(auth.signIn).toHaveBeenCalledWith('a@b.com', 'hunter2!', undefined));
  });

  it('signup shows verification notice from auth layer', async () => {
    renderLogin();
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Prashant' } });
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'a@b.com' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'hunter2!' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }));
    expect(await screen.findByRole('status')).toHaveTextContent('Check your email');
    expect(auth.signUp).toHaveBeenCalledWith('a@b.com', 'hunter2!', 'Prashant', undefined);
  });

  it('OAuth buttons call oauth with their own provider', async () => {
    renderLogin();
    fireEvent.click(screen.getByRole('button', { name: /Continue with Google/ }));
    await waitFor(() => expect(auth.oauth).toHaveBeenCalledWith('google'));
    fireEvent.click(screen.getByRole('button', { name: /Continue with GitHub/ }));
    await waitFor(() => expect(auth.oauth).toHaveBeenCalledWith('github'));
    expect(auth.oauth).toHaveBeenCalledTimes(2);
  });

  it('forgot-password mode hides password and sends reset', async () => {
    renderLogin();
    fireEvent.click(screen.getByRole('button', { name: 'Forgot password?' }));
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'a@b.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Send reset link' }));
    await waitFor(() => expect(auth.resetPassword).toHaveBeenCalledWith('a@b.com', undefined));
    expect(await screen.findByRole('status')).toHaveTextContent(/password-reset link/);
  });

  it('surfaces auth errors as an alert', async () => {
    auth.signIn.mockRejectedValueOnce(new Error('Invalid login credentials'));
    renderLogin();
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'a@b.com' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'wrong-pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Invalid login credentials');
  });
});

describe('Login (local dev mode)', () => {
  it('shows dev banner, name+email only, signs in locally', async () => {
    auth.supabaseMode = false;
    renderLogin();
    expect(screen.getByText(/Local dev mode/)).toBeInTheDocument();
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Continue with Google/ })).not.toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Prashant' } });
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'dev@localhost' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign in locally' }));
    await waitFor(() => expect(auth.devLogin).toHaveBeenCalledWith('dev@localhost', 'Prashant'));
  });
});
