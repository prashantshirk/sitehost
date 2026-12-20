import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthProvider, useAuth } from './auth';
import { TOKEN_KEY } from './api';

// Local-adapter evidence for AUTH-01/02/03/04/08: the Supabase client is
// mocked at the module boundary, so assertions cover exactly what the
// external auth service receives and what the app state shows afterwards.

const h = vi.hoisted(() => {
  const state = {
    configured: true,
    authCallback: null as null | ((event: string, session: unknown) => Promise<void>),
  };
  const supa = {
    auth: {
      getSession: vi.fn(async () => ({ data: { session: null } })),
      onAuthStateChange: vi.fn((cb: (event: string, session: unknown) => Promise<void>) => {
        state.authCallback = cb;
        return { data: { subscription: { unsubscribe: vi.fn() } } };
      }),
      signUp: vi.fn(async () => ({ data: { session: null }, error: null })),
      signInWithPassword: vi.fn(async () => ({
        data: { session: { access_token: 'sb-token' } }, error: null,
      })),
      signInWithOAuth: vi.fn(async () => ({ data: {}, error: null })),
      resetPasswordForEmail: vi.fn(async () => ({ data: {}, error: null })),
      linkIdentity: vi.fn(async () => ({ data: {}, error: null })),
      resend: vi.fn(async () => ({ data: {}, error: null })),
      signOut: vi.fn(async () => ({ error: null })),
    },
  };
  const endpoints = {
    me: vi.fn(async () => ({
      id: 'u1', email: 'a@example.com', name: 'A', role: 'user',
      emailVerified: true, createdAt: '2026-12-19T00:00:00Z',
    })),
    devLogin: vi.fn(async () => ({
      token: 'dev-token',
      user: {
        id: 'u1', email: 'a@example.com', name: 'A', role: 'user',
        emailVerified: true, createdAt: '2026-12-19T00:00:00Z',
      },
    })),
  };
  return { state, supa, endpoints };
});

vi.mock('./supabase', () => ({
  get supabaseConfigured() { return h.state.configured; },
  get supabase() { return h.state.configured ? h.supa : null; },
}));

vi.mock('./api', async (importOriginal) => {
  const orig = await importOriginal<typeof import('./api')>();
  return { ...orig, endpoints: { ...orig.endpoints, ...h.endpoints } };
});

function Probe() {
  const auth = useAuth();
  const run = (label: string, fn: () => Promise<unknown>) => async () => {
    try {
      const out = await fn();
      document.title = `${label}:${typeof out === 'string' ? out : 'ok'}`;
    } catch (e) {
      document.title = `${label}:error:${(e as Error).message}`;
    }
  };
  return (
    <div>
      <p>user:{auth.user ? auth.user.email : 'none'}</p>
      <p>loading:{String(auth.loading)}</p>
      <button onClick={run('signup', () => auth.signUp('a@example.com', 'pw-123456', 'A', 'captcha-xyz'))}>signup</button>
      <button onClick={run('signin', () => auth.signIn('a@example.com', 'pw-123456'))}>signin</button>
      <button onClick={run('google', () => auth.oauth('google'))}>google</button>
      <button onClick={run('github', () => auth.oauth('github'))}>github</button>
      <button onClick={run('reset', () => auth.resetPassword('a@example.com'))}>reset</button>
      <button onClick={run('link', () => auth.linkIdentity('github'))}>link</button>
      <button onClick={run('resend', () => auth.resendVerification('a@example.com'))}>resend</button>
      <button onClick={run('signout', () => auth.signOut())}>signout</button>
      <button onClick={run('dev', () => auth.devLogin('a@example.com', 'A'))}>dev</button>
    </div>
  );
}

function renderAuth() {
  return render(<AuthProvider><Probe /></AuthProvider>);
}

beforeEach(() => {
  vi.clearAllMocks();
  h.state.configured = true;
  h.state.authCallback = null;
  localStorage.clear();
  document.title = '';
  h.supa.auth.getSession.mockResolvedValue({ data: { session: null } });
  h.supa.auth.signUp.mockResolvedValue({ data: { session: null }, error: null });
  h.supa.auth.signInWithPassword.mockResolvedValue({
    data: { session: { access_token: 'sb-token' } }, error: null,
  });
});

describe('auth provider (Supabase adapter)', () => {
  it('AUTH-01 signUp sends email/password/captcha + verification redirect, reports check-email', async () => {
    renderAuth();
    await waitFor(() => expect(screen.getByText('loading:false')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'signup' }));
    await waitFor(() => expect(document.title).toContain('Check your email to verify'));
    expect(h.supa.auth.signUp).toHaveBeenCalledWith({
      email: 'a@example.com',
      password: 'pw-123456',
      options: {
        data: { name: 'A' },
        emailRedirectTo: `${window.location.origin}/login`,
        captchaToken: 'captcha-xyz',
      },
    });
    expect(screen.getByText('user:none')).toBeInTheDocument();
  });

  it('AUTH-02 signInWithPassword loads the platform user', async () => {
    renderAuth();
    await waitFor(() => expect(screen.getByText('loading:false')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'signin' }));
    await waitFor(() => expect(screen.getByText('user:a@example.com')).toBeInTheDocument());
    expect(h.supa.auth.signInWithPassword).toHaveBeenCalledWith({
      email: 'a@example.com', password: 'pw-123456',
    });
    expect(h.endpoints.me).toHaveBeenCalled();
  });

  it('AUTH-03/04 OAuth google and github redirect back to app root', async () => {
    renderAuth();
    await waitFor(() => expect(screen.getByText('loading:false')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'google' }));
    await waitFor(() => expect(document.title).toBe('google:ok'));
    fireEvent.click(screen.getByRole('button', { name: 'github' }));
    await waitFor(() => expect(document.title).toBe('github:ok'));
    expect(h.supa.auth.signInWithOAuth).toHaveBeenNthCalledWith(1, {
      provider: 'google', options: { redirectTo: `${window.location.origin}/` },
    });
    expect(h.supa.auth.signInWithOAuth).toHaveBeenNthCalledWith(2, {
      provider: 'github', options: { redirectTo: `${window.location.origin}/` },
    });
  });

  it('AUTH-08 session refresh listener updates user, sign-out clears session', async () => {
    renderAuth();
    await waitFor(() => expect(screen.getByText('loading:false')).toBeInTheDocument());
    expect(h.state.authCallback).not.toBeNull();
    await act(async () => {
      await h.state.authCallback!('TOKEN_REFRESHED', { access_token: 'fresh-token' });
    });
    await waitFor(() => expect(screen.getByText('user:a@example.com')).toBeInTheDocument());
    await act(async () => {
      await h.state.authCallback!('SIGNED_OUT', null);
    });
    await waitFor(() => expect(screen.getByText('user:none')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: 'signin' }));
    await waitFor(() => expect(screen.getByText('user:a@example.com')).toBeInTheDocument());
    localStorage.setItem(TOKEN_KEY, 'leftover');
    fireEvent.click(screen.getByRole('button', { name: 'signout' }));
    await waitFor(() => expect(screen.getByText('user:none')).toBeInTheDocument());
    expect(h.supa.auth.signOut).toHaveBeenCalled();
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull();
  });

  it('existing session on load restores the user', async () => {
    h.supa.auth.getSession.mockResolvedValue({
      data: { session: { access_token: 'sb-token' } },
    } as never);
    renderAuth();
    await waitFor(() => expect(screen.getByText('user:a@example.com')).toBeInTheDocument());
  });

  it('dev-mode login stores token and sets user (local adapter)', async () => {
    h.state.configured = false;
    renderAuth();
    await waitFor(() => expect(screen.getByText('loading:false')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'dev' }));
    await waitFor(() => expect(screen.getByText('user:a@example.com')).toBeInTheDocument());
    expect(localStorage.getItem(TOKEN_KEY)).toBe('dev-token');
    expect(h.endpoints.devLogin).toHaveBeenCalledWith('a@example.com', 'A');
  });

  it('AUTH-06/07/11 resetPassword, linkIdentity, and resendVerification call Supabase Auth with expected redirects', async () => {
    renderAuth();
    await waitFor(() => expect(screen.getByText('loading:false')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'reset' }));
    await waitFor(() => expect(document.title).toBe('reset:ok'));
    expect(h.supa.auth.resetPasswordForEmail).toHaveBeenCalledWith('a@example.com', {
      redirectTo: `${window.location.origin}/reset-password`,
    });

    fireEvent.click(screen.getByRole('button', { name: 'link' }));
    await waitFor(() => expect(document.title).toBe('link:ok'));
    expect(h.supa.auth.linkIdentity).toHaveBeenCalledWith({
      provider: 'github', options: { redirectTo: `${window.location.origin}/account` },
    });

    fireEvent.click(screen.getByRole('button', { name: 'resend' }));
    await waitFor(() => expect(document.title).toBe('resend:ok'));
    expect(h.supa.auth.resend).toHaveBeenCalledWith({ type: 'signup', email: 'a@example.com' });
  });
});
