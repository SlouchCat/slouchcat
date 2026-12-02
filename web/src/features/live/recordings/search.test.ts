import { describe, expect, it } from 'vitest';
import { seriesPath, validateLiveRecordingsSearch } from './search';

describe('validateLiveRecordingsSearch', () => {
  it('keeps a known filter and order', () => {
    expect(validateLiveRecordingsSearch({ state: 'failed', sort: 'size' })).toEqual({
      state: 'failed',
      sort: 'size',
    });
  });

  it('drops the defaults and anything unknown', () => {
    expect(validateLiveRecordingsSearch({ state: 'all', sort: 'newest' })).toEqual({});
    expect(validateLiveRecordingsSearch({ state: 'scheduled', sort: 'random', q: 'x' })).toEqual(
      {},
    );
    expect(validateLiveRecordingsSearch({ state: ['failed'] })).toEqual({});
  });

  it('keeps the rule of `?series=` only as an id', () => {
    const id = '01JD0000000000000000000S01';
    expect(validateLiveRecordingsSearch({ series: id, sort: 'title' })).toEqual({
      series: id,
      sort: 'title',
    });
    expect(validateLiveRecordingsSearch({ series: 'Testserie Beta' })).toEqual({});
    expect(validateLiveRecordingsSearch({ series: id.toLowerCase() })).toEqual({});
  });

  it('writes the address of the episodes of a rule', () => {
    expect(seriesPath('01JD0000000000000000000S01')).toBe(
      '/live/recordings?series=01JD0000000000000000000S01',
    );
  });
});
