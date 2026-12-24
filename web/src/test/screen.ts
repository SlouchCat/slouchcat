import { vi } from 'vitest';

interface Screen {
  width: number;
  height: number;
  /** A finger (`coarse`) or a mouse. */
  pointer: 'coarse' | 'fine';
}

function holds(condition: string, screen: Screen): boolean {
  const pointer = /^\(pointer: (\w+)\)$/.exec(condition);
  if (pointer) return pointer[1] === screen.pointer;
  const size = /^\((width|height) (<=|<|>=|>) (\d+)px\)$/.exec(condition);
  // Every other question (motion, colours) gets a no.
  if (!size) return false;
  const actual = screen[size[1] as 'width' | 'height'];
  const limit = Number(size[3]);
  switch (size[2]) {
    case '<':
      return actual < limit;
    case '<=':
      return actual <= limit;
    case '>':
      return actual > limit;
    default:
      return actual >= limit;
  }
}

/**
 * A `matchMedia` for jsdom, which has none: it evaluates the pointer and the size limits of the
 * query against this screen. Undo it with `vi.unstubAllGlobals()`.
 */
export function stubScreen(screen: Screen): void {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: query
      .split(',')
      .some((part) => part.split(' and ').every((condition) => holds(condition.trim(), screen))),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
}
