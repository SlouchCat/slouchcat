import { describe, expect, it } from 'vitest';
import { validateRecordingsParams } from './recordingsParams';

describe('validateRecordingsParams', () => {
  it('keeps a known part and drops an unknown one', () => {
    expect(validateRecordingsParams({ view: 'upcoming' })).toEqual({ view: 'upcoming' });
    expect(validateRecordingsParams({ view: 'rules' })).toEqual({ view: 'rules' });
    expect(validateRecordingsParams({ view: 'library' })).toEqual({});
    expect(validateRecordingsParams({ view: 'archive', other: 1 })).toEqual({});
  });

  it('keeps filter and search for «Fertig» only', () => {
    expect(validateRecordingsParams({ media: 'show', q: '  tatort ' })).toEqual({
      media: 'show',
      q: 'tatort',
    });
    expect(validateRecordingsParams({ view: 'running', media: 'show', q: 'tatort' })).toEqual({
      view: 'running',
    });
    expect(validateRecordingsParams({ media: 'sport', q: '   ' })).toEqual({});
  });

  it('cuts a search to the length the server takes', () => {
    expect(validateRecordingsParams({ q: 'a'.repeat(120) }).q).toHaveLength(100);
  });
});
