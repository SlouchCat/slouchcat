import { describe, expect, it } from 'vitest';
import {
  activeLocation,
  dvrChanges,
  dvrDirty,
  dvrDraftOf,
  dvrValid,
  quotaShare,
  readOnlyLocations,
  recordingLimitsChanges,
  recordingLimitsDirty,
  recordingLimitsDraftOf,
  recordingLimitsValid,
  withValue,
} from './storageFormat';
import type { LiveRecordingConfig, LiveStorage, LiveStorageLocation } from './types';

// The recordings of the administration (concept 28 stage 5, 15 sections 3.14 and 3.16): the
// defaults of LA-14 and the limits of LA-16 as drafts that send only what changed.

const factory: LiveRecordingConfig = {
  preMinutes: 2,
  postMinutes: 10,
  retentionSuggestionDays: 0,
  instantMaxHours: 4,
  followEpg: true,
  warmupSeconds: 30,
  maxConcurrent: 0,
  defaultQuotaBytes: 20_000_000_000,
  serverTimeZone: 'Europe/Zurich',
};

const location = (changes: Partial<LiveStorageLocation> = {}): LiveStorageLocation => ({
  role: 'recordings',
  path: '/recordings',
  health: 'ready',
  freeBytes: 3_000_000_000_000,
  totalBytes: 4_000_000_000_000,
  usedBytes: 1_200_000_000_000,
  reserveBytes: 200_000_000_000,
  capBytes: 0,
  buffers: 0,
  reserve: { bytes: 20_000_000_000, pct: 5 },
  ...changes,
});

describe('LA-14 «Aufnahmen» (AK-L-214)', () => {
  it('starts from the stored values: no limit at a time is 0, the field offers 4', () => {
    const draft = dvrDraftOf(factory);
    expect(draft).toMatchObject({ limit: 'none', maxConcurrent: '4', warmup: '30' });
    expect(dvrDirty(factory, draft)).toBe(false);
    expect(dvrChanges(factory, draft)).toEqual({});
  });

  it('sends only what changed, a limit as its number and «keine Grenze» as 0', () => {
    const draft = { ...dvrDraftOf(factory), preMinutes: 5, warmup: '45', limit: 'own' as const };
    expect(dvrChanges(factory, draft)).toEqual({
      preMinutes: 5,
      warmupSeconds: 45,
      maxConcurrent: 4,
    });
    const limited = { ...factory, maxConcurrent: 3 };
    expect(dvrChanges(limited, { ...dvrDraftOf(limited), limit: 'none' })).toEqual({
      maxConcurrent: 0,
    });
    expect(
      dvrChanges(factory, { ...dvrDraftOf(factory), retention: 30, followEpg: false }),
    ).toEqual({ retentionSuggestionDays: 30, followEpg: false });
  });

  it('takes the warm-up from 10 to 120 s and a limit from 1 to 100; else the draft is dirty', () => {
    for (const warmup of ['9', '121', '', '3.5']) {
      const draft = { ...dvrDraftOf(factory), warmup };
      expect(dvrValid(draft)).toBe(false);
      expect(dvrDirty(factory, draft)).toBe(true);
    }
    expect(dvrValid({ ...dvrDraftOf(factory), warmup: '10' })).toBe(true);
    expect(dvrValid({ ...dvrDraftOf(factory), warmup: '120' })).toBe(true);
    const own = { ...dvrDraftOf(factory), limit: 'own' as const };
    expect(dvrValid({ ...own, maxConcurrent: '0' })).toBe(false);
    expect(dvrValid({ ...own, maxConcurrent: '101' })).toBe(false);
    expect(dvrValid({ ...own, maxConcurrent: '100' })).toBe(true);
  });

  it('shows a stored value outside the list instead of another one', () => {
    expect(withValue([0, 5, 10], 7)).toEqual([0, 5, 7, 10]);
    expect(withValue([0, 5, 10], 5)).toEqual([0, 5, 10]);
  });
});

describe('LA-16 «Grenzen» of the recordings (15 3.16)', () => {
  const stored = { location: location(), defaultQuotaBytes: 20_000_000_000 };

  it('has no limit from the factory and the default quota of 20 GB', () => {
    const draft = recordingLimitsDraftOf(stored, 'de-CH');
    expect(draft).toEqual({
      cap: 'none',
      capGb: '',
      reserve: { gb: '20', pct: '5' },
      quotaGb: '20',
    });
    expect(recordingLimitsDirty(stored, draft)).toBe(false);
  });

  it('sends the limit and the reserve to the location, the quota to the settings', () => {
    const draft = {
      ...recordingLimitsDraftOf(stored, 'de-CH'),
      cap: 'own' as const,
      capGb: '2000',
      reserve: { gb: '50', pct: '5' },
      quotaGb: '200',
    };
    expect(recordingLimitsChanges(stored, draft)).toEqual({
      storage: { capBytes: 2_000_000_000_000, reserve: { bytes: 50_000_000_000 } },
      quota: 200_000_000_000,
    });
    const capped = { ...stored, location: location({ capBytes: 2_000_000_000_000 }) };
    expect(
      recordingLimitsChanges(capped, { ...recordingLimitsDraftOf(capped, 'de-CH'), cap: 'none' }),
    ).toEqual({ storage: { capBytes: 0 } });
  });

  it('without a location only the default quota can change (Z-3)', () => {
    const none = { location: undefined, defaultQuotaBytes: 20_000_000_000 };
    const draft = recordingLimitsDraftOf(none, 'de-CH');
    expect(draft.reserve).toBeUndefined();
    expect(recordingLimitsChanges(none, { ...draft, quotaGb: '30,5' })).toEqual({
      storage: {},
      quota: 30_500_000_000,
    });
  });

  it('a quota or a limit that is no number makes the draft dirty and invalid', () => {
    const draft = recordingLimitsDraftOf(stored, 'de-CH');
    expect(recordingLimitsValid({ ...draft, quotaGb: '' })).toBe(false);
    expect(recordingLimitsValid({ ...draft, cap: 'own', capGb: 'x' })).toBe(false);
    expect(recordingLimitsDirty(stored, { ...draft, quotaGb: '0' })).toBe(true);
  });
});

describe('the locations «Aufnahmen» (E-28-51 (A))', () => {
  const storage: LiveStorage = {
    locations: [
      location({ path: '/old', status: 'read_only', usedBytes: 7 }),
      location(),
      { ...location(), role: 'timeshift', path: '/cache/live/timeshift' },
    ],
    orphans: { timeshiftBytes: 0, timeshiftBuffers: 0 },
  };

  it('the one in use is never the earlier one that is read only', () => {
    expect(activeLocation(storage, 'recordings')?.path).toBe('/recordings');
    expect(activeLocation(storage, 'timeshift')?.path).toBe('/cache/live/timeshift');
    expect(readOnlyLocations(storage).map((entry) => entry.path)).toEqual(['/old']);
    expect(activeLocation({ ...storage, locations: [] }, 'recordings')).toBeUndefined();
  });

  it('counts the share of a quota, beyond 100 after a recording that ran on', () => {
    expect(quotaShare(50, 200)).toBe(25);
    expect(quotaShare(210, 200)).toBe(105);
    expect(quotaShare(1, 0)).toBe(100);
    expect(quotaShare(0, 0)).toBe(0);
  });
});
