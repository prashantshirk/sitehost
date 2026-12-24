import { describe, expect, it } from 'vitest';
import { parseEnv } from './envParse';

const values = (text: string) => Object.fromEntries(parseEnv(text).entries.map((e) => [e.key, e.value]));

describe('parseEnv', () => {
  it('ignores comments and blank lines and handles export and CRLF', () => {
    expect(values('# c\r\n\r\n  # indented\r\nexport A=1\r\nB=2\r\n')).toEqual({ A: '1', B: '2' });
  });

  it('keeps = and # inside values, strips inline comments on unquoted values only', () => {
    expect(values('URL=https://x.io/?a=b#frag # note\nC=#fff\nE= # nothing\nQ="a # b" # note\nS=\'x=y # z\''))
      .toEqual({ URL: 'https://x.io/?a=b#frag', C: '#fff', E: '', Q: 'a # b', S: 'x=y # z' });
  });

  it('unescapes double quotes, keeps single quotes literal, spans quoted lines', () => {
    expect(values('A="a\\n\\"b\\""\nB=\'a\\nb\'\nC="one\ntwo"\nD=4'))
      .toEqual({ A: 'a\n"b"', B: 'a\\nb', C: 'one\ntwo', D: '4' });
  });

  it('keeps an unterminated quote literal without swallowing later lines', () => {
    expect(values('A="oops\nB=2')).toEqual({ A: '"oops', B: '2' });
  });

  it('lets the last duplicate win', () => {
    expect(values('A=1\nA=2')).toEqual({ A: '2' });
  });

  it('reports invalid keys and lines without =', () => {
    expect(parseEnv('lower=1\n1BAD=2\njunk\nOK=3')).toEqual({
      entries: [{ key: 'OK', value: '3' }],
      skipped: ['lower', '1BAD', 'line 3'],
    });
  });
});
