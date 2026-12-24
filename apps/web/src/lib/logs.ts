export type LogLevel = 'error' | 'warning' | 'info';
export interface LogLine { n: number; text: string; level: LogLevel }

// eslint-disable-next-line no-control-regex
const ANSI = /\u001b(?:\[[0-?]*[ -/]*[@-~]|\][^\u0007\u001b]*(?:\u0007|\u001b\\)?|[ -/]*[0-~])/g;
const ORPHANED_ANSI = /\[\d{1,3}(?:;\d{1,3})*m|\[\?25[lh]|\[2K/g;
const CACHE_LIMIT = 20000;
const TIMESTAMP = /^\d{2}:\d{2}:\d{2}\s+/;

const ERROR_PATTERNS = [
  /^\s*(?:error|fatal)\b(?!-)/i,
  /^\s*npm (?:err!|error)/i,
  /\b(?:error|fatal):/i,
  /(?:\[(?:error|fatal)\]|##\[error\]|::error\b)/i,
  /\berror TS\d+/,
  /\b(?:Type|Syntax|Reference|Range)Error\b/,
  /\b(?:ERR_[A-Z_]{3,}|ELIFECYCLE)\b/,
  /\b(?:build|command|deployment) failed\b/i,
  /\bfailed to (?:compile|resolve|load|build)\b/i,
  /\bexit(?:ed)?(?: with)?(?: exit)? (?:code|status) [1-9]/i,
  /\b[1-9]\d* errors?\b/i,
  /^\s*✘/,
];

const WARNING_PATTERNS = [
  /^\s*warn(?:ing)?\b(?!-)/i,
  /^\s*npm warn\b/i,
  /\bwarn(?:ing)?:/i,
  /(?:\[warn(?:ing)?\]|##\[warning\]|::warning\b)/i,
  /\b(?:Deprecation|Experimental)Warning\b/,
  /\b[1-9]\d* warnings?\b/i,
  /^\s*(?:⚠|\(!\))/,
];

export function stripAnsi(line: string): string {
  return line.replace(ANSI, '').replace(ORPHANED_ANSI, '');
}

export function classifyLine(line: string): LogLevel {
  const body = line.replace(TIMESTAMP, '');
  if (ERROR_PATTERNS.some((p) => p.test(body))) return 'error';
  if (WARNING_PATTERNS.some((p) => p.test(body))) return 'warning';
  return 'info';
}

type ParsedPart = Omit<LogLine, 'n'>;
const cache = new Map<string, ParsedPart[]>();

function parseEntry(entry: string): ParsedPart[] {
  let parts = cache.get(entry);
  if (!parts) {
    parts = stripAnsi(entry).replace(/\r?\n$/, '').split(/\r?\n/).map((part) => {
      const text = part.slice(part.lastIndexOf('\r') + 1);
      return { text, level: classifyLine(text) };
    });
    if (cache.size >= CACHE_LIMIT) cache.clear();
    cache.set(entry, parts);
  }
  return parts;
}

export function parseLog(raw: string[]): LogLine[] {
  return raw.flatMap(parseEntry).map((part, i) => ({ n: i + 1, ...part }));
}

export function splitMatches(text: string, query: string): { text: string; match: boolean }[] {
  if (!query) return [{ text, match: false }];
  const haystack = text.toLowerCase();
  const needle = query.toLowerCase();
  const parts: { text: string; match: boolean }[] = [];
  let from = 0;
  for (let at = haystack.indexOf(needle); at >= 0; at = haystack.indexOf(needle, from)) {
    if (at > from) parts.push({ text: text.slice(from, at), match: false });
    from = at + needle.length;
    parts.push({ text: text.slice(at, from), match: true });
  }
  if (from < text.length) parts.push({ text: text.slice(from), match: false });
  return parts;
}
