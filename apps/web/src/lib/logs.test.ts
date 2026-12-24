import { describe, expect, it } from 'vitest';
import { classifyLine, parseLog, splitMatches, stripAnsi } from './logs';

describe('stripAnsi', () => {
  it('removes colour and OSC sequences', () => {
    expect(stripAnsi('12:00:01 [31merror[0m: x [?25l[2K')).toBe('12:00:01 error: x ');
    expect(stripAnsi('[1/4] Resolving [vite]')).toBe('[1/4] Resolving [vite]');
    expect(classifyLine(stripAnsi('12:00:01 [31merror[0m: x'))).toBe('error');
    expect(stripAnsi('\u001b[31mred\u001b[0m \u001b]8;;http://x\u0007link\u001b]8;;\u0007')).toBe('red link');
  });
});

describe('classifyLine', () => {
  it.each([
    '12:00:01 error: cannot resolve', '12:00:01 Deployment failed: boom', 'npm ERR! code 1', 'npm error code E404',
    'src/a.ts(1,2): error TS2322: nope', 'TypeError: x is undefined', 'Found 2 errors.', 'Process completed with exit code 1',
  ])('marks %s as an error', (line) => expect(classifyLine(line)).toBe('error'));

  it.each(['warning: deprecated', 'npm warn deprecated x', '(!) Some chunks are larger', '0 errors, 3 warnings', '✖ 3 problems (0 errors, 3 warnings)'])(
    'marks %s as a warning', (line) => expect(classifyLine(line)).toBe('warning'));

  it.each([
    '0 errors', '0 warnings', 'Compiled with 0 errors and 0 warnings', 'dist/assets/error-page.js 2 kB',
    'error-handler.js', 'exit code 0', 'Deployment succeeded',
  ])('leaves %s as info', (line) => expect(classifyLine(line)).toBe('info'));
});

describe('parseLog', () => {
  it('numbers lines, splits embedded newlines and keeps repeats', () => {
    expect(parseLog(['a', 'a', 'b\nc', 'old\rnew']).map((l) => [l.n, l.text])).toEqual(
      [[1, 'a'], [2, 'a'], [3, 'b'], [4, 'c'], [5, 'new']]);
  });
});

describe('splitMatches', () => {
  it('splits case-insensitively and preserves the original text', () => {
    expect(splitMatches('Vite vite', 'VITE').filter((p) => p.match).map((p) => p.text)).toEqual(['Vite', 'vite']);
    expect(splitMatches('Vite vite', 'VITE').map((p) => p.text).join('')).toBe('Vite vite');
  });
});
