import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react';
import { endpoints, setTokenProvider, TOKEN_KEY } from './api';
import { supabase, supabaseConfigured } from './supabase';
import type { User } from './types';

interface AuthState {
  user: User | null;
  loading: boolean;
  supabaseMode: boolean;
  devLogin: (email: string, name: string) => Promise<void>;
  signIn: (email: string, password: string, captchaToken?: string) => Promise<void>;
  signUp: (email: string, password: string, name: string, captchaToken?: string) => Promise<string>;
  linkIdentity: (provider: 'google' | 'github') => Promise<void>;
  resendVerification: (email: string) => Promise<void>;
  oauth: (provider: 'google' | 'github') => Promise<void>;
  resetPassword: (email: string, captchaToken?: string) => Promise<void>;
  signOut: () => Promise<void>;
  refreshUser: () => Promise<void>;
}

const Ctx = createContext<AuthState | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);
  const accessToken = useRef<string | null>(null);

  const fetchMe = useCallback(async () => {
    try { setUser(await endpoints.me()); }
    catch { setUser(null); }
  }, []);

  useEffect(() => {
    let cancelled = false;
    if (supabaseConfigured && supabase) {
      setTokenProvider(() => accessToken.current);
      supabase.auth.getSession().then(async ({ data }) => {
        accessToken.current = data.session?.access_token ?? null;
        if (accessToken.current) await fetchMe();
        if (!cancelled) setLoading(false);
      });
      const { data: sub } = supabase.auth.onAuthStateChange(async (_event, session) => {
        accessToken.current = session?.access_token ?? null;
        if (session) await fetchMe(); else setUser(null);
        if (!cancelled) setLoading(false);
      });
      return () => { cancelled = true; sub.subscription.unsubscribe(); setTokenProvider(null); };
    }
    setTokenProvider(null);
    (async () => {
      if (localStorage.getItem(TOKEN_KEY)) {
        try { setUser(await endpoints.me()); }
        catch { localStorage.removeItem(TOKEN_KEY); setUser(null); }
      }
      if (!cancelled) setLoading(false);
    })();
    return () => { cancelled = true; };
  }, [fetchMe]);

  const devLogin = useCallback(async (email: string, name: string) => {
    const { token, user: u } = await endpoints.devLogin(email, name);
    localStorage.setItem(TOKEN_KEY, token);
    setUser(u);
  }, []);

  const signIn = useCallback(async (email: string, password: string, captchaToken?: string) => {
    if (!supabase) throw new Error('Supabase is not configured.');
    const { data, error } = await supabase.auth.signInWithPassword({
      email, password,
      options: captchaToken ? { captchaToken } : undefined,
    });
    if (error) throw error;
    accessToken.current = data.session?.access_token ?? null;
    await fetchMe();
  }, [fetchMe]);

  const signUp = useCallback(async (email: string, password: string, name: string, captchaToken?: string) => {
    if (!supabase) throw new Error('Supabase is not configured.');
    const { data, error } = await supabase.auth.signUp({
      email, password,
      options: { data: { name }, emailRedirectTo: `${window.location.origin}/login`, captchaToken },
    });
    if (error) throw error;
    if (data.session) {
      accessToken.current = data.session.access_token;
      await fetchMe();
      return 'Account created. You are signed in.';
    }
    return 'Account created. Check your email to verify your address, then sign in.';
  }, [fetchMe]);

  const oauth = useCallback(async (provider: 'google' | 'github') => {
    if (!supabase) throw new Error('Supabase is not configured.');
    const { error } = await supabase.auth.signInWithOAuth({
      provider, options: { redirectTo: `${window.location.origin}/` },
    });
    if (error) throw error;
  }, []);

  const resetPassword = useCallback(async (email: string, captchaToken?: string) => {
    if (!supabase) throw new Error('Supabase is not configured.');
    const { error } = await supabase.auth.resetPasswordForEmail(email, {
      redirectTo: `${window.location.origin}/reset-password`,
      ...(captchaToken ? { captchaToken } : {}),
    });
    if (error) throw error;
  }, []);

  const linkIdentity = useCallback(async (provider: 'google' | 'github') => {
    if (!supabase) throw new Error('Supabase is not configured.');
    const { error } = await supabase.auth.linkIdentity({
      provider, options: { redirectTo: `${window.location.origin}/account` },
    });
    if (error) throw error;
  }, []);

  const resendVerification = useCallback(async (email: string) => {
    if (!supabase) throw new Error('Supabase is not configured.');
    const { error } = await supabase.auth.resend({ type: 'signup', email });
    if (error) throw error;
  }, []);

  const signOut = useCallback(async () => {
    if (supabaseConfigured && supabase) await supabase.auth.signOut();
    accessToken.current = null;
    localStorage.removeItem(TOKEN_KEY);
    setUser(null);
  }, []);

  return (
    <Ctx.Provider value={{
      user, loading, supabaseMode: supabaseConfigured,
      devLogin, signIn, signUp, oauth, resetPassword, linkIdentity, resendVerification, signOut, refreshUser: fetchMe,
    }}>
      {children}
    </Ctx.Provider>
  );
}

export function useAuth(): AuthState {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider');
  return ctx;
}
