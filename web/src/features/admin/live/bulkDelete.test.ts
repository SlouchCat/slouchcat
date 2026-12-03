import { describe, expect, it } from 'vitest';
import { canDeleteChoice } from './bulkDelete';
import type { AdminLiveChannelRow, AdminLiveChannelStatus } from './types';

const row = (id: number, status: AdminLiveChannelStatus): AdminLiveChannelRow => ({
  id,
  name: `Testkanal ${id}`,
  enabled: false,
  status,
  streamCount: 0,
});

describe('canDeleteChoice («Löschen …», contract 1.56.0)', () => {
  const rows = [row(1, 'no_source'), row(2, 'missing'), undefined, row(4, 'available')];

  it('takes chosen rows without source or missing', () => {
    expect(canDeleteChoice({ all: false, ids: new Set([1, 2]) }, rows, undefined)).toBe(true);
  });

  it('refuses a choice with a channel that has a source, or none at all', () => {
    expect(canDeleteChoice({ all: false, ids: new Set([1, 4]) }, rows, undefined)).toBe(false);
    expect(canDeleteChoice({ all: false, ids: new Set() }, rows, 'no_source')).toBe(false);
  });

  it('refuses a chosen id whose row is not read', () => {
    expect(canDeleteChoice({ all: false, ids: new Set([1, 3]) }, rows, undefined)).toBe(false);
  });

  it('takes every match only under the filter «Ohne Quelle» or «Verschwunden»', () => {
    expect(canDeleteChoice({ all: true, ids: new Set() }, rows, 'no_source')).toBe(true);
    expect(canDeleteChoice({ all: true, ids: new Set() }, rows, 'missing')).toBe(true);
    expect(canDeleteChoice({ all: true, ids: new Set() }, rows, undefined)).toBe(false);
    expect(canDeleteChoice({ all: true, ids: new Set() }, rows, 'inactive')).toBe(false);
  });
});
