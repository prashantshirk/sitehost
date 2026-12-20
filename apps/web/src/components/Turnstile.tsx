import { useEffect, useRef } from 'react';

declare global {
  interface Window {
    turnstile?: {
      render: (el: HTMLElement, opts: Record<string, unknown>) => string;
      remove: (id: string) => void;
    };
  }
}

export const turnstileSiteKey = import.meta.env.VITE_TURNSTILE_SITE_KEY as string | undefined;

// Cloudflare Turnstile widget, registration only. Token is verified
// server-side by Supabase Auth CAPTCHA protection (secret key lives in
// Supabase settings, never in this bundle).
export default function Turnstile({ onToken }: { onToken: (token: string | null) => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const onTokenRef = useRef(onToken);
  useEffect(() => { onTokenRef.current = onToken; }, [onToken]);
  useEffect(() => {
    if (!turnstileSiteKey || !ref.current) return;
    let widgetId: string | undefined;
    const render = () => {
      if (window.turnstile && ref.current) {
        widgetId = window.turnstile.render(ref.current, {
          sitekey: turnstileSiteKey,
          callback: (token: string) => onTokenRef.current(token),
          'expired-callback': () => onTokenRef.current(null),
          'error-callback': () => onTokenRef.current(null),
        });
      }
    };
    if (window.turnstile) render();
    else {
      const script = document.createElement('script');
      script.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit';
      script.async = true;
      script.onload = render;
      document.head.appendChild(script);
    }
    return () => { if (widgetId) window.turnstile?.remove(widgetId); };
  }, []);
  if (!turnstileSiteKey) return null;
  return <div ref={ref} className="flex justify-center" aria-label="Bot protection challenge" />;
}
