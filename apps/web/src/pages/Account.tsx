import { useNavigate } from 'react-router-dom';
import { useAuth } from '../lib/auth';
import { formatDate } from '../lib/format';
import { btnDanger, btnSecondary, cardCls, ConfirmButton, PageHeader } from '../components/shared';
import { useState } from 'react';
import { api, errorMessage } from '../lib/api';

export default function Account() {
  const { user, supabaseMode, signOut, linkIdentity, resendVerification } = useAuth();
  const [notice, setNotice] = useState<string | null>(null);
  const navigate = useNavigate();
  const [error, setError] = useState<string | null>(null);
  if (!user) return null;

  const deleteAccount = async () => {
    setError(null);
    try {
      await api('/api/me', { method: 'DELETE' });
      await signOut();
      navigate('/login');
    } catch (e) { setError(errorMessage(e)); }
  };

  return (
    <>
      <PageHeader title="Account" description="Your SiteHost profile and sign-in." />
      {!user.emailVerified && (
        <p className="mb-4 rounded-md bg-amber-500/10 px-3 py-2 text-sm text-amber-700 dark:text-amber-400 ring-1 ring-inset ring-amber-600/20" role="alert">
          Your email address is not verified yet. Deployments are blocked until you verify.{' '}
          {supabaseMode && (
            <button type="button" className="font-medium underline"
              onClick={async () => {
                try { await resendVerification(user.email); setNotice('Verification email resent.'); }
                catch (e) { setError(errorMessage(e)); }
              }}>
              Resend verification email
            </button>
          )}
        </p>
      )}
      {error && <p className="mb-4 text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
      {notice && <p className="mb-4 text-sm" role="status">{notice}</p>}
      <div className="grid max-w-3xl gap-4">
        <section className={cardCls} aria-label="Profile">
          <h2 className="font-semibold">Profile</h2>
          <dl className="mt-4 space-y-3 text-sm">
            {[['Name', user.name || '—'], ['Email', user.email], ['Role', user.role],
              ['Email verified', user.emailVerified ? 'Yes' : 'No'], ['Member since', formatDate(user.createdAt)]].map(([k, v]) => (
              <div key={k} className="flex justify-between gap-4">
                <dt className="text-muted-foreground">{k}</dt><dd className="font-medium capitalize">{v}</dd>
              </div>
            ))}
          </dl>
        </section>
        <section className={cardCls} aria-label="Sign-in identities">
          <h2 className="font-semibold">Sign-in identities</h2>
          <p className="mt-2 text-sm text-muted-foreground">
            {supabaseMode
              ? 'Email/password, Google and GitHub sign-in are managed by Supabase Auth. Signing in with the same verified email links to this same SiteHost account.'
              : 'Local dev mode: you signed in through the local API. Configure Supabase Auth to enable email/password, Google and GitHub sign-in.'}
          </p>
          {supabaseMode && (
            <div className="mt-4 flex flex-wrap gap-2">
              <button type="button" className={btnSecondary}
                onClick={async () => { try { await linkIdentity('google'); } catch (e) { setError(errorMessage(e)); } }}>
                Link Google
              </button>
              <button type="button" className={btnSecondary}
                onClick={async () => { try { await linkIdentity('github'); } catch (e) { setError(errorMessage(e)); } }}>
                Link GitHub
              </button>
            </div>
          )}
          <button type="button" className={`${btnSecondary} mt-4`}
            onClick={async () => { await signOut(); navigate('/login'); }}>
            Sign out
          </button>
        </section>
        <section className="rounded-md border border-red-600/30 bg-card p-5" aria-label="Delete account">
          <h2 className="font-semibold text-red-600 dark:text-red-400 dark:text-red-400">Delete account</h2>
          <p className="mt-2 text-sm text-muted-foreground">
            Soft-deletes your account and takes your sites offline. This can be reversed by an administrator during the retention window.
          </p>
          <div className="mt-4">
            <ConfirmButton label="Delete my account" confirmLabel="Yes, delete my account" className={btnDanger}
              onConfirm={deleteAccount} />
          </div>
        </section>
      </div>
    </>
  );
}
