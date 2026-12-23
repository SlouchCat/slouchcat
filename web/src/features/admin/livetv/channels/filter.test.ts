import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { buildFacets, emptyFilter, isFiltered, requestFilter, withFacet } from './filter';

const t = ((key: string, options?: Record<string, unknown>) =>
  options ? `${key} ${JSON.stringify(options)}` : key) as unknown as TFunction;

describe('requestFilter', () => {
  it('sends nothing for an empty filter', () => {
    expect(requestFilter(emptyFilter)).toEqual({});
    expect(isFiltered(emptyFilter)).toBe(false);
  });

  it('maps every facet onto the contract, ids as numbers and booleans as booleans', () => {
    let filter = { ...emptyFilter, q: '  sport -backup ' };
    filter = withFacet(filter, 'source', ['3']);
    filter = withFacet(filter, 'sourceGroup', ['12', '13']);
    filter = withFacet(filter, 'group', ['0', '4']);
    filter = withFacet(filter, 'state', ['off', 'bogus']);
    filter = withFacet(filter, 'guide', ['suggested']);
    filter = withFacet(filter, 'logo', ['pending']);
    filter = withFacet(filter, 'keepWarm', ['true']);
    filter = withFacet(filter, 'prefix', ['DE', '']);
    filter = withFacet(filter, 'quality', ['HD', '']);
    filter = withFacet(filter, 'backup', ['false']);
    expect(requestFilter(filter)).toEqual({
      q: 'sport -backup',
      sourceIds: [3],
      sourceGroupIds: [12, 13],
      groupIds: [0, 4],
      states: ['off'],
      guide: ['suggested'],
      logos: ['pending'],
      keepWarm: [true],
      prefixes: ['DE', ''],
      qualities: ['HD', ''],
      backup: [false],
    });
    expect(isFiltered(filter)).toBe(true);
  });

  it('carries «Diese Kanäle zeigen» as addedSince', () => {
    const filter = { ...emptyFilter, addedSince: '2026-12-17T10:00:00Z' };
    expect(requestFilter(filter)).toEqual({ addedSince: '2026-12-17T10:00:00Z' });
    expect(isFiltered(filter)).toBe(true);
  });
});

describe('buildFacets', () => {
  const names = {
    sources: [{ id: 3, name: 'Anbieter Nord' }] as never,
    groups: [{ id: 4, name: 'Sport' }] as never,
    sourceGroups: { '12': 'DE| SPORT' },
  };

  it('names the values, keeps a fixed order for states and the most hits first elsewhere', () => {
    const facets = buildFacets(
      t,
      withFacet(emptyFilter, 'group', ['9']),
      {
        sources: { '3': 10 },
        sourceGroups: { '12': 4 },
        groups: { '0': 2, '4': 8 },
        states: { missing: 1, on: 9 },
        guide: {},
        logos: {},
        keepWarm: { false: 10 },
        prefixes: { DE: 3, '': 7 },
        qualities: { HD: 2, '': 8 },
        backup: {},
      },
      names,
    );
    const byKey = Object.fromEntries(facets.map((f) => [f.key, f]));
    expect(byKey.source?.values).toEqual([{ value: '3', label: 'Anbieter Nord', count: 10 }]);
    expect(byKey.sourceGroup?.values[0]?.label).toBe('DE| SPORT');
    // A chosen value without hits stays, with 0, so its chip keeps a label.
    expect(byKey.group?.values.map((v) => [v.value, v.count])).toEqual([
      ['4', 8],
      ['0', 2],
      ['9', 0],
    ]);
    expect(byKey.group?.values[1]?.label).toBe('admin.tv.filter.facets.group.none');
    expect(byKey.state?.values.map((v) => v.value)).toEqual(['on', 'missing']);
    expect(byKey.prefix?.values.map((v) => v.label)).toEqual([
      'admin.tv.filter.facets.prefix.none',
      'admin.tv.filter.facets.prefix.value {"prefix":"DE"}',
    ]);
    expect(byKey.quality?.values.map((v) => v.value)).toEqual(['HD', '']);
    expect(byKey.prefix?.hint).toBe('admin.tv.filter.facets.prefix.hint');
  });
});
