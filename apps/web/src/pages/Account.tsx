import { useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../lib/auth';
import { formatDate } from '../lib/format';
import { btnDanger, btnPrimary, btnSecondary, cardCls, ConfirmButton, inputCls, labelCls, PageHeader } from '../components/shared';
import { Avatar, AvatarFallback, AvatarImage } from '../components/ui/avatar';
import { api, endpoints, errorMessage } from '../lib/api';

function resizeAvatarToDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error('Could not read image file.'));
    reader.onload = () => {
      const img = new Image();
      img.onerror = () => reject(new Error('Unsupported image format.'));
      img.onload = () => {
        const max = 256;
        const scale = Math.min(1, max / Math.max(img.width || 1, img.height || 1));
        const w = Math.max(1, Math.round(img.width * scale));
        const h = Math.max(1, Math.round(img.height * scale));
        const canvas = document.createElement('canvas');
        canvas.width = w;
        canvas.height = h;
        const ctx = canvas.getContext('2d');
        if (!ctx) { reject(new Error('Could not process image.')); return; }
        ctx.drawImage(img, 0, 0, w, h);
        resolve(canvas.toDataURL('image/jpeg', 0.85));
      };
      img.src = String(reader.result);
    };
    reader.readAsDataURL(file);
  });
}

export default function Account() {
  const { user, supabaseMode, signOut, linkIdentity, resendVerification, refreshUser } = useAuth();
  const [notice, setNotice] = useState<string | null>(null);
  const navigate = useNavigate();
  const [error, setError] = useState<string | null>(null);
  const [name, setName] = useState(user?.name ?? '');
  const [avatarUrl, setAvatarUrl] = useState(user?.avatarUrl ?? '');
  const [saving, setSaving] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  if (!user) return null;

  const initials = (name || user.name || user.email || '?').trim().slice(0, 2).toUpperCase();

  const onPickAvatar = async (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    if (!f) return;
    setError(null);
    if (!f.type.startsWith('image/')) {
      setError('Please choose an image file (PNG, JPEG, WebP, or GIF).');
      return;
    }
    try {
      const dataUrl = await resizeAvatarToDataURL(f);
      setAvatarUrl(dataUrl);
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const saveProfile = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setNotice(null);
    const trimmed = name.trim();
    if (!trimmed) {
      setError('Name cannot be empty.');
      return;
    }
    setSaving(true);
    try {
      await endpoints.updateMe({ name: trimmed, avatarUrl });
      await refreshUser();
      setNotice('Profile updated.');
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  };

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
      {notice && <p className="mb-4 text-sm text-green-700 dark:text-green-400" role="status">{notice}</p>}
      <div className="grid max-w-3xl gap-4">
        <section className={cardCls} aria-label="Profile">
          <h2 className="font-semibold">Profile</h2>
          <form className="mt-4 space-y-5" onSubmit={saveProfile}>
            <div className="flex flex-wrap items-center gap-4">
              <Avatar className="h-16 w-16">
                {avatarUrl && <AvatarImage src={avatarUrl} alt={name || user.email} className="object-cover" />}
                <AvatarFallback className="text-lg">{initials}</AvatarFallback>
              </Avatar>
              <div className="flex flex-wrap items-center gap-2">
                <input ref={fileRef} type="file" accept="image/png,image/jpeg,image/webp,image/gif" className="sr-only"
                  aria-label="Upload profile picture" onChange={onPickAvatar} />
                <button type="button" className={btnSecondary} onClick={() => fileRef.current?.click()}>
                  Change photo
                </button>
                {avatarUrl && (
                  <button type="button" className={btnSecondary} onClick={() => setAvatarUrl('')}>
                    Remove photo
                  </button>
                )}
              </div>
            </div>
            <div className="max-w-sm">
              <label htmlFor="profile-name" className={labelCls}>Name</label>
              <input id="profile-name" className={inputCls} value={name} maxLength={100} required
                onChange={(e) => setName(e.target.value)} />
            </div>
            <button type="submit" disabled={saving} className={btnPrimary}>
              {saving ? 'Saving…' : 'Save changes'}
            </button>
          </form>
          <dl className="mt-6 space-y-3 border-t border-border pt-4 text-sm">
            {[['Email', user.email], ['Role', user.role],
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
          <h2 className="font-semibold text-red-600 dark:text-red-400">Delete account</h2>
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
