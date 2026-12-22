import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const source = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
const detailHeader = source('./DetailHeader.module.css');
const recordings = source('../livetv/Recordings.module.css');

// Titles of every language stand in the detail head and on the stand-in card: automatic hyphens
// would break an English title by the rules of the interface's language (review of the correction
// round B5 to B7, H-a). A long word still breaks through `overflow-wrap: anywhere`.

/** The declarations of the rule `selector` in `css`. */
const rule = (css: string, selector: string) => {
  const match = new RegExp(`\\n${selector.replace('.', '\\.')} \\{([^}]*)\\}`).exec(css);
  if (!match) throw new Error(`no rule ${selector}`);
  return match[1]!;
};

describe('titles break without automatic hyphens', () => {
  it.each([
    ['DetailHeader .title', detailHeader, '.title'],
    ['Recordings .standInOverline', recordings, '.standInOverline'],
  ])('%s', (_name, css, selector) => {
    const declarations = rule(css, selector);
    expect(declarations).toContain('overflow-wrap: anywhere');
    expect(declarations).not.toMatch(/hyphens:\s*auto/);
  });
});
