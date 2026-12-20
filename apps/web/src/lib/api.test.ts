import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, api, errorMessage, getToken, setTokenProvider, TOKEN_KEY } from './api';

afterEach(() => {
  vi.unstubAllGlobals();
  setTokenProvider(null);
});

describe('errorMessage', () => {
  it('includes request id for ApiError when present', () => {
    expect(errorMessage(new ApiError('Boom', 'x', 500, 'req-123'))).toBe('Boom (request req-123)');
    expect(errorMessage(new ApiError('Boom'))).toBe('Boom');
  });

  it('falls back for plain errors and unknown values', () => {
    expect(errorMessage(new Error('plain'))).toBe('plain');
    expect(errorMessage('nope')).toBe('Something went wrong.');
    expect(errorMessage(null)).toBe('Something went wrong.');
  });
});

describe('getToken', () => {
  it('prefers token provider over localStorage', () => {
    localStorage.setItem(TOKEN_KEY, 'stored');
    expect(getToken()).toBe('stored');
    setTokenProvider(() => 'provided');
    expect(getToken()).toBe('provided');
    setTokenProvider(() => null);
    expect(getToken()).toBe('stored');
  });
});

describe('api()', () => {
  it('sends bearer token and parses JSON success', async () => {
    localStorage.setItem(TOKEN_KEY, 'tok-1');
    const fetchMock = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) =>
      new Response(JSON.stringify({ ok: true }), { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);

    await expect(api('/api/me')).resolves.toEqual({ ok: true });
    const init = fetchMock.mock.calls[0][1] as RequestInit;
    expect((init.headers as Record<string, string>).Authorization).toBe('Bearer tok-1');
  });

  it('maps structured API errors to ApiError with code/status/requestId', async () => {
    const body = { error: { code: 'slug_taken', message: 'Slug is taken', requestId: 'r-9' } };
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 409 })));

    const err = await api('/api/projects', { method: 'POST', body: '{}' }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe('slug_taken');
    expect((err as ApiError).status).toBe(409);
    expect(errorMessage(err)).toBe('Slug is taken (request r-9)');
  });

  it('maps unstructured HTTP errors and network failures', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('oops', { status: 502 })));
    await expect(api('/api/me')).rejects.toThrow('Request failed (502)');

    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('down'); }));
    await expect(api('/api/me')).rejects.toThrow(/Network error/);
  });
});
