import { describe, expect, it, vi, afterEach } from 'vitest';
import {
  formatBytes, formatDate, formatDuration, slugError, slugify, timeAgo,
} from './format';

describe('formatBytes', () => {
  it('handles missing values and byte range', () => {
    expect(formatBytes(undefined)).toBe('—');
    expect(formatBytes(null)).toBe('—');
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(-1)).toBe('—');
    expect(formatBytes(Number.NaN)).toBe('—');
    expect(formatBytes(Number.POSITIVE_INFINITY)).toBe('—');
  });

  it('scales through units with sensible precision', () => {
    expect(formatBytes(1024)).toBe('1.0 KB');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(100 * 1024 * 1024)).toBe('100 MB');
    expect(formatBytes(2 * 1024 ** 3)).toBe('2.0 GB');
  });
});

describe('slugify / slugError', () => {
  it('slugifies names into valid slugs', () => {
    expect(slugify('My Cool Site!')).toBe('my-cool-site');
    expect(slugify('  --Hello__World-- ')).toBe('hello-world');
    expect(slugify('a'.repeat(100))).toHaveLength(63);
    expect(slugError(slugify('My Cool Site!'))).toBeNull();
  });

  it('rejects invalid slugs with specific messages', () => {
    expect(slugError('')).toMatch(/required/);
    expect(slugError('ab')).toMatch(/At least 3/);
    expect(slugError('a'.repeat(64))).toMatch(/At most 63/);
    expect(slugError('-abc')).toMatch(/start and end/);
    expect(slugError('Abc')).toMatch(/Lowercase/);
    expect(slugError('a--b')).toMatch(/consecutive hyphens/);
    expect(slugError('my-site-1')).toBeNull();
  });
});

describe('time helpers', () => {
  afterEach(() => vi.useRealTimers());

  it('timeAgo buckets relative times', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-19T12:00:00Z'));
    expect(timeAgo(undefined)).toBe('—');
    expect(timeAgo('2026-12-19T11:59:30Z')).toBe('just now');
    expect(timeAgo('2026-12-19T11:45:00Z')).toBe('15m ago');
    expect(timeAgo('2026-12-19T09:00:00Z')).toBe('3h ago');
    expect(timeAgo('2026-12-17T12:00:00Z')).toBe('2d ago');
  });

  it('formatDuration renders seconds and minutes, guards bad input', () => {
    expect(formatDuration(undefined)).toBe('—');
    expect(formatDuration('2026-12-19T12:01:00Z', '2026-12-19T12:00:00Z')).toBe('—');
    expect(formatDuration('2026-12-19T12:00:00Z', '2026-12-19T12:00:42Z')).toBe('42s');
    expect(formatDuration('2026-12-19T12:00:00Z', '2026-12-19T12:02:05Z')).toBe('2m 5s');
  });

  it('formatDate passes through invalid input and dashes missing', () => {
    expect(formatDate(undefined)).toBe('—');
    expect(formatDate('not-a-date')).toBe('not-a-date');
    expect(formatDate('2026-12-19T12:00:00Z')).toMatch(/2026/);
  });
});
