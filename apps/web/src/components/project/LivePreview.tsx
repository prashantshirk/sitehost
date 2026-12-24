import { useEffect, useRef, useState } from 'react';

const FRAME_WIDTH = 1280;

export function LivePreview({ src, title }: { src: string; title: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const [scale, setScale] = useState(0.4);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const observer = new ResizeObserver(([entry]) => setScale(entry.contentRect.width / FRAME_WIDTH));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  return (
    <div ref={ref} className="relative aspect-[16/10] w-full overflow-hidden rounded-md border bg-muted/50">
      <iframe
        src={src}
        title={title}
        loading="lazy"
        sandbox="allow-scripts allow-same-origin"
        tabIndex={-1}
        className="pointer-events-none absolute left-0 top-0 h-[800px] w-[1280px] max-w-none origin-top-left border-0 bg-background"
        style={{ transform: `scale(${scale})` }}
      />
    </div>
  );
}
