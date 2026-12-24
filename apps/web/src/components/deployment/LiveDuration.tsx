import { useEffect, useState } from 'react';
import { formatDuration } from '../../lib/format';

export function LiveDuration({ start, end, live }: { start: string; end?: string; live: boolean }) {
  const [, setTick] = useState(0);
  useEffect(() => {
    if (!live) return;
    const t = setInterval(() => setTick((n) => n + 1), 1000);
    return () => clearInterval(t);
  }, [live]);
  return <span className="tabular-nums">{formatDuration(start, end)}</span>;
}
