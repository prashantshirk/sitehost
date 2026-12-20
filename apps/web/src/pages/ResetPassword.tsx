import { useEffect, useState, type FormEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { errorMessage } from '../lib/api';
import { supabase } from '../lib/supabase';
import { btnPrimary, inputCls, labelCls } from '../components/shared';
import { LogoMark } from '../components/Logo';

// Landing page for Supabase password-recovery links. The recovery session
// is detected from the URL by supabase-js; here the user sets a new password.
export default function ResetPassword() {
  const navigate = useNavigate();
  const [ready, setReady] = useState(false);
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  useEffect(() => {
    if (!supabase) return;
    supabase.auth.getSession().then(({ data }) => setReady(Boolean(data.session)));
    const { data: sub } = supabase.auth.onAuthStateChange((event, session) => {
      if (event === 'PASSWORD_RECOVERY' || session) setReady(true);
    });
    return () => sub.subscription.unsubscribe();
  }, []);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (password !== confirm) { setError('Passwords do not match.'); return; }
    if (!supabase) { setError('Supabase is not configured.'); return; }
    setBusy(true); setError(null);
    try {
      const { error: err } = await supabase.auth.updateUser({ password });
      if (err) throw err;
      setDone(true);
      setTimeout(() => navigate('/', { replace: true }), 1200);
    } catch (err) {
      setError(errorMessage(err));
    } finally { setBusy(false); }
  };

  return (
    <main className="mx-auto flex min-h-screen w-full max-w-md flex-col justify-center px-4 py-12">
      <div className="mb-8 flex flex-col items-center text-center">
        <LogoMark className="h-10 w-10" />
        <h1 className="mt-5 text-[32px] font-semibold leading-tight tracking-tight">Set a new password</h1>
      </div>
      <div className="rounded-md border bg-card p-6">
        {done ? (
          <p className="text-sm" role="status">Password updated. Redirecting to your dashboard…</p>
        ) : !ready ? (
          <p className="text-sm text-muted-foreground">
            This page needs a valid password-reset link. Request one from the{' '}
            <Link to="/login" className="underline">login page</Link>.
          </p>
        ) : (
          <form onSubmit={submit} className="space-y-4">
            {error && <p className="rounded-md bg-red-500/10 px-3 py-2 text-sm text-red-700 dark:text-red-400" role="alert">{error}</p>}
            <div>
              <label htmlFor="new-password" className={labelCls}>New password</label>
              <input id="new-password" type="password" required minLength={8} autoComplete="new-password"
                className={inputCls} value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
            <div>
              <label htmlFor="confirm-password" className={labelCls}>Confirm password</label>
              <input id="confirm-password" type="password" required minLength={8} autoComplete="new-password"
                className={inputCls} value={confirm} onChange={(e) => setConfirm(e.target.value)} />
            </div>
            <button type="submit" disabled={busy} className={`${btnPrimary} w-full`}>
              {busy ? 'Updating…' : 'Update password'}
            </button>
          </form>
        )}
      </div>
    </main>
  );
}
