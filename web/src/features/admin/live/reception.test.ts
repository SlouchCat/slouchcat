import { describe, expect, it } from 'vitest';
import { sourcesPolling } from './LiveSourcesPage';
import { changesOf, draftOf, receptionDirty } from './ReceptionStrategyTab';
import type { LiveConfig, LiveSource } from './types';

const config: LiveConfig = {
  reception: {
    graceSeconds: 30,
    maxIngests: 8,
    ringBudgetMb: 0,
    effectiveRingBudgetMb: 512,
    maxSessions: 16,
    transcodeSharePct: 50,
    defaultStrategy: 'on_demand',
    preload: true,
    preloadPerDirection: 1,
    preloadMax: 4,
    automaticKeep: 3,
    automaticFavorites: true,
  },
  monitoring: {
    alertAfterMinutes: 10,
    alertUsedOnly: true,
    idleCheckHours: 24,
    checkOthers: false,
  },
  epg: { days: 7, lookbackHours: 24, programmeImages: true },
};

const source = (id: number, patch: Partial<LiveSource> = {}): LiveSource => ({
  id,
  kind: 'm3u_url',
  name: `Quelle ${id}`,
  enabled: true,
  hasCredentials: false,
  headerNames: [],
  origins: [],
  newChannelsEnabled: true,
  takeGroups: true,
  takeNumbers: true,
  importState: 'ok',
  lastImportAt: 1000,
  accessState: 'ok',
  counts: { channels: 1, active: 1, missing: 0, groups: 0, orphans: 0, orphanFavorites: 0 },
  ...patch,
});

describe('LA-09 «Strategie»: one form for the settings and the switches', () => {
  it('sends nothing while nothing changed', () => {
    const sources = [source(1), source(2, { preloadEnabled: true })];
    const draft = draftOf(config, sources);
    expect(changesOf(config, sources, draft)).toEqual({ config: {}, sources: [] });
    expect(receptionDirty(config, sources, draft)).toBe(false);
  });

  it('sends only the changed settings and switches', () => {
    const sources = [source(1), source(2, { preloadEnabled: true })];
    const draft = {
      ...draftOf(config, sources),
      defaultStrategy: 'scheduled' as const,
      defaultScheduleId: 4,
      checkOthers: true,
      sources: { 1: true, 2: true },
    };
    expect(changesOf(config, sources, draft)).toEqual({
      config: {
        reception: { defaultStrategy: 'scheduled', defaultScheduleId: 4 },
        monitoring: { checkOthers: true },
      },
      sources: [[1, true]],
    });
  });

  it('takes the factory values of a server that names no reception yet', () => {
    const older: LiveConfig = {
      ...config,
      reception: { ...config.reception, defaultStrategy: undefined, preload: undefined },
      monitoring: { alertAfterMinutes: 10, alertUsedOnly: true },
    };
    const draft = draftOf(older, []);
    expect(draft).toMatchObject({
      defaultStrategy: 'on_demand',
      preload: true,
      idleCheckHours: 24,
    });
  });

  it('keeps a typed number of receivers out of range unsaved, but dirty', () => {
    const draft = { ...draftOf(config, []), maxIngests: '500' };
    expect(changesOf(config, [], draft).config).toEqual({});
    expect(receptionDirty(config, [], draft)).toBe(true);
  });
});

describe('LA-02 after «Jetzt aktualisieren» (stage 2 open point, Z-11)', () => {
  const asked = new Map([[1, { lastImportAt: 1000, until: 10_000 }]]);

  it('asks again until the source shows a newer end of an import', () => {
    expect(sourcesPolling([source(1)], asked, 5000)).toBe(true);
    expect(sourcesPolling([source(1, { importState: 'running' })], new Map(), 5000)).toBe(true);
    expect(sourcesPolling([source(1, { lastImportAt: 2000 })], asked, 5000)).toBe(false);
  });

  it('stops after the wait and never asks for a source nobody refreshed', () => {
    expect(sourcesPolling([source(1)], asked, 20_000)).toBe(false);
    expect(sourcesPolling([source(2)], asked, 5000)).toBe(false);
  });
});
