import { useState, type FormEvent } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router-dom';
import { errorMessage } from '../lib/api';
import { useAuth } from '../lib/auth';
import { btnPrimary, btnSecondary, inputCls, labelCls } from '../components/shared';
import { GithubIcon, GoogleIcon, LogoMark } from '../components/Logo';
import Turnstile, { turnstileSiteKey } from '../components/Turnstile';
import { Separator } from '../components/ui/separator';

type Mode = 'signin' | 'signup' | 'reset';

export default function Login() {
  const { user, loading, supabaseMode, devLogin, signIn, signUp, oauth, resetPassword } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const from = (location.state as { from?: string } | null)?.from ?? '/';
  const [mode, setMode] = useState<Mode>('signin');
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [captchaToken, setCaptchaToken] = useState<string | null>(null);
  const [captchaEpoch, setCaptchaEpoch] = useState(0);

  const switchMode = (next: Mode) => {
    setMode(next);
    setError(null);
    setNotice(null);
    setCaptchaToken(null);
    setCaptchaEpoch((n) => n + 1);
  };

  if (!loading && user) return <Navigate to={from} replace />;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null); setNotice(null);
    try {
      if (!supabaseMode) {
        await devLogin(email.trim(), name.trim());
        navigate(from, { replace: true });
      } else {
        if (turnstileSiteKey && !captchaToken) throw new Error('Complete the bot-protection challenge first.');
        if (mode === 'signin') {
          await signIn(email.trim(), password, captchaToken ?? undefined);
          navigate(from, { replace: true });
        } else if (mode === 'signup') {
          setNotice(await signUp(email.trim(), password, name.trim(), captchaToken ?? undefined));
        } else {
          await resetPassword(email.trim(), captchaToken ?? undefined);
          setNotice('If an account exists for that email, a password-reset link is on its way.');
        }
      }
    } catch (err) {
      setError(errorMessage(err));
      // Turnstile tokens are single-use: remount widget for retry.
      setCaptchaToken(null);
      setCaptchaEpoch((n) => n + 1);
    } finally { setBusy(false); }
  };

  const oauthClick = async (provider: 'google' | 'github') => {
    setError(null);
    try { await oauth(provider); } catch (err) { setError(errorMessage(err)); }
  };

  return (
    <main className="mx-auto flex min-h-screen w-full max-w-md flex-col justify-center px-4 py-12">
      <div className="mb-8 flex flex-col items-center text-center">
        <LogoMark className="h-10 w-10" />
        <h1 className="mt-5 text-[32px] font-semibold leading-tight tracking-tight">Log in to SiteHost</h1>
      </div>
      <div className="rounded-md border bg-card p-6">
        {!supabaseMode && (
          <p className="mb-5 rounded-md bg-amber-500/10 px-3 py-2 text-sm text-amber-700 dark:text-amber-400 ring-1 ring-inset ring-amber-600/20">
            Local dev mode — Supabase is not configured, so this signs you in through the local API only.
          </p>
        )}
        <h2 className="text-base font-medium">
          {!supabaseMode ? 'Continue with local dev login' : mode === 'signin' ? 'Continue with email' : mode === 'signup' ? 'Create account' : 'Reset password'}
        </h2>
        <form onSubmit={submit} className="mt-5 space-y-4">
          {(!supabaseMode || mode === 'signup') && (
            <div>
              <label htmlFor="name" className={labelCls}>Name</label>
              <input id="name" className={inputCls} value={name} onChange={(e) => setName(e.target.value)}
                autoComplete="name" required={!supabaseMode} placeholder="Your name" />
            </div>
          )}
          <div>
            <label htmlFor="email" className={labelCls}>Email</label>
            <input id="email" type="email" className={inputCls} value={email} onChange={(e) => setEmail(e.target.value)}
              autoComplete="email" required placeholder="you@example.com" />
          </div>
          {supabaseMode && mode !== 'reset' && (
            <div>
              <label htmlFor="password" className={labelCls}>Password</label>
              <input id="password" type="password" className={inputCls} value={password}
                onChange={(e) => setPassword(e.target.value)} required minLength={8}
                autoComplete={mode === 'signup' ? 'new-password' : 'current-password'} />
            </div>
          )}
          {error && <p className="text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
          {notice && <p className="rounded-md bg-green-500/10 px-3 py-2 text-sm text-green-700 dark:text-green-400 ring-1 ring-inset ring-green-600/20" role="status">{notice}</p>}
          {supabaseMode && <Turnstile key={`${mode}-${captchaEpoch}`} onToken={setCaptchaToken} />}
            <button type="submit" disabled={busy} className={`${btnPrimary} w-full`}>
            {busy ? 'Working…' : !supabaseMode ? 'Sign in locally' : mode === 'signin' ? 'Sign in' : mode === 'signup' ? 'Create account' : 'Send reset link'}
          </button>
        </form>

        {supabaseMode && (
          <>
            <div className="my-5 flex items-center gap-3 text-xs text-muted-foreground" aria-hidden>
              <Separator className="flex-1" />or<Separator className="flex-1" />
            </div>
            <div className="grid gap-2.5">
              <button type="button" className={btnSecondary} onClick={() => oauthClick('google')}><GoogleIcon /> Continue with Google</button>
              <button type="button" className={btnSecondary} onClick={() => oauthClick('github')}><GithubIcon /> Continue with GitHub</button>
            </div>
            <div className="mt-5 flex flex-wrap gap-x-4 gap-y-1 text-sm">
              {mode !== 'signin' && <button type="button" className="font-medium underline-offset-2 hover:underline" onClick={() => switchMode('signin')}>Sign in</button>}
              {mode !== 'signup' && <button type="button" className="font-medium underline-offset-2 hover:underline" onClick={() => switchMode('signup')}>Create account</button>}
              {mode !== 'reset' && <button type="button" className="text-muted-foreground underline-offset-2 hover:underline" onClick={() => switchMode('reset')}>Forgot password?</button>}
            </div>
          </>
        )}
      </div>
    </main>
  );
}
