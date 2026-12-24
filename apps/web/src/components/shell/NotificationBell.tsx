import { useEffect, useState } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { Bell } from 'lucide-react';
import { endpoints } from '../../lib/api';
import { Button } from '../ui/button';
import { NOTIFICATIONS_CHANGED } from './events';

export function NotificationBell() {
  const { pathname } = useLocation();
  const [unread, setUnread] = useState(0);

  useEffect(() => {
    let cancelled = false;
    let latest = 0;
    let timer: ReturnType<typeof setInterval> | undefined;
    const load = () => {
      if (document.visibilityState === 'hidden') return;
      const request = ++latest;
      endpoints.notifications()
        .then((list) => { if (!cancelled && request === latest) setUnread(list.filter((n) => !n.read).length); })
        .catch(() => {});
    };
    const start = () => {
      clearInterval(timer);
      if (document.visibilityState === 'hidden') return;
      load();
      timer = setInterval(load, 60_000);
    };
    start();
    window.addEventListener('focus', load);
    window.addEventListener(NOTIFICATIONS_CHANGED, load);
    document.addEventListener('visibilitychange', start);
    return () => {
      cancelled = true;
      clearInterval(timer);
      window.removeEventListener('focus', load);
      window.removeEventListener(NOTIFICATIONS_CHANGED, load);
      document.removeEventListener('visibilitychange', start);
    };
  }, [pathname]);

  return (
    <Button variant="ghost" size="icon" className="relative" asChild>
      <Link to="/notifications" aria-label={unread ? `Notifications, ${unread} unread` : 'Notifications'}>
        <Bell />
        {unread > 0 && (
          <span aria-hidden className="absolute -right-0.5 -top-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-foreground px-1 text-[10px] font-medium leading-none text-background">
            {unread > 99 ? '99+' : unread}
          </span>
        )}
      </Link>
    </Button>
  );
}
