import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(() => {
  vi.unstubAllEnvs();
  vi.resetModules();
  delete window.turnstile;
});

describe('Turnstile widget', () => {
  it('renders widget, passes token callback, and removes on unmount when site key is set', async () => {
    vi.stubEnv('VITE_TURNSTILE_SITE_KEY', '1x00000000000000000000AA');
    vi.resetModules();

    let capturedOpts: Record<string, unknown> = {};
    const remove = vi.fn();
    window.turnstile = {
      render: vi.fn((_el, opts) => {
        capturedOpts = opts;
        return 'widget-1';
      }),
      remove,
    };

    const { default: Turnstile } = await import('./Turnstile');
    const onToken = vi.fn();
    const { unmount } = render(<Turnstile onToken={onToken} />);

    expect(screen.getByLabelText('Bot protection challenge')).toBeInTheDocument();
    expect(window.turnstile.render).toHaveBeenCalledTimes(1);

    (capturedOpts.callback as (t: string) => void)('ts-token-123');
    expect(onToken).toHaveBeenCalledWith('ts-token-123');

    (capturedOpts['expired-callback'] as () => void)();
    expect(onToken).toHaveBeenCalledWith(null);

    unmount();
    expect(remove).toHaveBeenCalledWith('widget-1');
  });
});
