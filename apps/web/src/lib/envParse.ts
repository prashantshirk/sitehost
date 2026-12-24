export interface EnvEntry { key: string; value: string; }
export interface ParsedEnv { entries: EnvEntry[]; skipped: string[]; }

const KEY_PATTERN = /^[A-Z_][A-Z0-9_]*$/;
const DOUBLE_QUOTED = /^"((?:\\[\s\S]|[^"\\])*)"[ \t]*(?:#[^\n]*)?(?=\n|$)/;
const SINGLE_QUOTED = /^'([^']*)'[ \t]*(?:#[^\n]*)?(?=\n|$)/;
const ESCAPES: Record<string, string> = { n: '\n', r: '\r', '"': '"', '\\': '\\' };

export function parseEnv(text: string): ParsedEnv {
  const lines = text.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n').split('\n');
  const entries = new Map<string, string>();
  const skipped: string[] = [];

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trimStart();
    if (!line.trim() || line.startsWith('#')) continue;
    const eq = line.indexOf('=');
    if (eq < 0) { skipped.push(`line ${i + 1}`); continue; }
    const key = line.slice(0, eq).replace(/^export\s+/, '').trim();
    const afterEq = line.slice(eq + 1);
    const rest = [afterEq.trimStart(), ...lines.slice(i + 1)].join('\n');
    const double = DOUBLE_QUOTED.exec(rest);
    const quoted = double ?? SINGLE_QUOTED.exec(rest);
    let value: string;
    if (quoted) {
      value = double ? quoted[1].replace(/\\([nr"\\])/g, (_, c: string) => ESCAPES[c]) : quoted[1];
      i += quoted[0].split('\n').length - 1;
    } else {
      value = afterEq.replace(/\s+#.*$/, '').trim();
    }
    if (KEY_PATTERN.test(key) && key.length <= 128) entries.set(key, value);
    else skipped.push(key || `line ${i + 1}`);
  }

  return { entries: [...entries].map(([key, value]) => ({ key, value })), skipped };
}
