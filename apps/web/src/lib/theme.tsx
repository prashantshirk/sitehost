import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react';

type Theme = 'light' | 'dark' | 'system';
const Ctx = createContext<{ theme: Theme; resolved: 'light' | 'dark'; setTheme: (t: Theme) => void; toggle: () => void } | null>(null);

function systemDark() { return window.matchMedia('(prefers-color-scheme: dark)').matches; }

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<Theme>(() => (localStorage.getItem('shp_theme') as Theme) || 'system');
  const [resolved, setResolved] = useState<'light' | 'dark'>(() =>
    theme === 'dark' || (theme === 'system' && systemDark()) ? 'dark' : 'light');

  useEffect(() => {
    const apply = () => {
      const r = theme === 'dark' || (theme === 'system' && systemDark()) ? 'dark' : 'light';
      setResolved(r);
      document.documentElement.classList.toggle('dark', r === 'dark');
      document.documentElement.style.colorScheme = r;
    };
    apply();
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    mq.addEventListener('change', apply);
    return () => mq.removeEventListener('change', apply);
  }, [theme]);

  const setTheme = useCallback((t: Theme) => {
    localStorage.setItem('shp_theme', t);
    setThemeState(t);
  }, []);
  const toggle = useCallback(() => setTheme(resolved === 'dark' ? 'light' : 'dark'), [resolved, setTheme]);

  return <Ctx.Provider value={{ theme, resolved, setTheme, toggle }}>{children}</Ctx.Provider>;
}

export function useTheme() {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error('useTheme must be used inside ThemeProvider');
  return ctx;
}
