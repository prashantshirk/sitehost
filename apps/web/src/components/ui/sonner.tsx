import { useEffect, useState } from 'react';
import { CheckCircle2, X } from 'lucide-react';

interface Toast { id: number; message: string; }
const listeners = new Set<(t: Toast) => void>();

export function toast(message: string) {
  const t = { id: Date.now() + Math.random(), message };
  listeners.forEach((fn) => fn(t));
}

/** Sonner-style toaster: bottom-right, bordered, auto-dismiss. */
export function Toaster() {
  const [toasts, setToasts] = useState<Toast[]>([]);
  useEffect(() => {
    const fn = (t: Toast) => {
      setToasts((prev) => [...prev.slice(-3), t]);
      setTimeout(() => setToasts((prev) => prev.filter((x) => x.id !== t.id)), 4000);
    };
    listeners.add(fn);
    return () => { listeners.delete(fn); };
  }, []);
  return (
    <div className="pointer-events-none fixed bottom-4 right-4 z-[100] flex w-80 flex-col gap-2" aria-live="polite">
      {toasts.map((t) => (
        <div key={t.id} className="pointer-events-auto flex items-center gap-2 rounded-md border bg-background px-3.5 py-3 text-sm shadow-lg">
          <CheckCircle2 className="h-4 w-4 shrink-0 text-green-600 dark:text-green-400" aria-hidden />
          <span className="flex-1">{t.message}</span>
          <button type="button" aria-label="Dismiss" className="text-muted-foreground hover:text-foreground"
            onClick={() => setToasts((prev) => prev.filter((x) => x.id !== t.id))}>
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      ))}
    </div>
  );
}
