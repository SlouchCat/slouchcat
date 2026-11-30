import { describe, expect, it } from 'vitest';
import {
  draftOfSource,
  emptyDraft,
  minuteOfTime,
  originOf,
  timeOfMinute,
  touchesAccess,
  writeOf,
} from './sourceDraft';
import type { LiveSource } from './types';

const stored: LiveSource = {
  id: 2,
  kind: 'xtream',
  name: 'Beispielanbieter',
  enabled: true,
  site: 'http://xtream.example.invalid:8080',
  hasCredentials: true,
  headerNames: ['X-Token'],
  hasCustomUserAgent: true,
  origins: [],
  newChannelsEnabled: true,
  takeGroups: true,
  takeNumbers: true,
  importState: 'ok',
  accessState: 'ok',
  counts: { channels: 1, active: 1, missing: 0, groups: 0, orphans: 0, orphanFavorites: 0 },
};

describe('writeOf (LA-03, secrets only writable)', () => {
  it('sends a new source with kind, name, address and the defaults of step 5', () => {
    const body = writeOf({
      ...emptyDraft(),
      name: ' Liste ',
      url: 'https://iptv.example.invalid/a.m3u',
    });
    expect(body).toEqual({
      kind: 'm3u_url',
      name: 'Liste',
      url: 'https://iptv.example.invalid/a.m3u',
      newChannelsEnabled: true,
      takeGroups: true,
      takeNumbers: true,
    });
  });

  it('sends nothing for an unchanged stored source: no secret is read back', () => {
    const draft = draftOfSource(stored);
    expect(draft.url).toBe('');
    expect(draft.username).toBe('');
    expect(draft.headers).toEqual([
      { key: 'stored:X-Token', name: 'X-Token', value: '', stored: true, replacing: false },
    ]);
    expect(writeOf(draft, stored)).toEqual({});
  });

  it('removes credentials and the own user agent with empty strings', () => {
    const draft = {
      ...draftOfSource(stored),
      credentials: 'remove' as const,
      userAgent: 'default' as const,
    };
    expect(writeOf(draft, stored)).toEqual({ username: '', password: '', userAgent: '' });
  });

  it('keeps a stored header without its value, sends a new value only when typed', () => {
    const draft = draftOfSource(stored);
    const withValue = {
      ...draft,
      headers: [{ ...draft.headers[0]!, value: 'neu' }],
    };
    expect(writeOf(withValue, stored)).toEqual({ headers: [{ name: 'X-Token', value: 'neu' }] });
    expect(writeOf({ ...draft, headers: [] }, stored)).toEqual({ headers: [] });
  });

  it('asks for the confirmation only for a change of access', () => {
    expect(touchesAccess({ name: 'x' })).toBe(false);
    expect(touchesAccess({ newChannelsEnabled: false })).toBe(false);
    expect(touchesAccess({ url: 'https://a.invalid' })).toBe(true);
    expect(touchesAccess({ origins: [] })).toBe(true);
    expect(touchesAccess({ username: '' })).toBe(true);
    // Fixed targets and the listening interface end the receivers too (contract 1.47.0).
    expect(touchesAccess({ localTargets: [] })).toBe(true);
    expect(touchesAccess({ listenInterface: 'eth0' })).toBe(true);
  });

  it('sends the targets and the interface only when they changed', () => {
    const withTargets: LiveSource = {
      ...stored,
      listenInterface: 'eth0',
      localTargets: [
        {
          id: 4,
          protocol: 'udp',
          address: '239.10.0.1',
          prefixLength: 32,
          portFrom: 5000,
          portTo: 5000,
          wide: false,
          confirmedAt: 1,
        },
      ],
    };
    const draft = draftOfSource(withTargets);
    expect(writeOf(draft, withTargets)).toEqual({});
    expect(writeOf({ ...draft, targets: [], listenInterface: '' }, withTargets)).toEqual({
      localTargets: [],
      listenInterface: '',
    });
  });
});

describe('the preload switch (stage 3, E-28-02 (b), E-28-29 (b))', () => {
  it('starts off for a new source and is sent only when switched on', () => {
    expect(emptyDraft().preloadEnabled).toBe(false);
    const base = { ...emptyDraft(), name: 'Liste', url: 'https://iptv.example.invalid/a.m3u' };
    expect(writeOf(base)).not.toHaveProperty('preloadEnabled');
    expect(writeOf({ ...base, preloadEnabled: true }).preloadEnabled).toBe(true);
  });

  it('sends a change of a stored source and asks no confirmation for it', () => {
    const draft = draftOfSource(stored);
    expect(draft.preloadEnabled).toBe(false);
    const body = writeOf({ ...draft, preloadEnabled: true }, stored);
    expect(body).toEqual({ preloadEnabled: true });
    expect(touchesAccess(body)).toBe(false);
    expect(
      writeOf(draftOfSource({ ...stored, preloadEnabled: true }), {
        ...stored,
        preloadEnabled: true,
      }),
    ).toEqual({});
  });
});

describe('originOf', () => {
  it('takes scheme, host and port only', () => {
    expect(originOf('https://cdn.example.invalid:443')).toBe('https://cdn.example.invalid');
    expect(originOf('http://cdn.example.invalid:8080/')).toBe('http://cdn.example.invalid:8080');
  });

  it('refuses a path, a user or another scheme', () => {
    expect(originOf('https://cdn.example.invalid/live')).toBeUndefined();
    expect(originOf('https://user:pw@cdn.example.invalid')).toBeUndefined();
    expect(originOf('udp://239.0.0.1:5000')).toBeUndefined();
    expect(originOf('kein Ursprung')).toBeUndefined();
  });
});

describe('the refresh on a schedule (LA-03 step 5, stage 1b)', () => {
  it('leaves the interval of a new source to the server unless it is chosen', () => {
    const draft = { ...emptyDraft(), name: 'Liste', url: 'https://iptv.example.invalid/a.m3u' };
    expect(writeOf(draft).refreshEveryMinutes).toBeUndefined();
    expect(writeOf({ ...draft, refreshEvery: 360, refreshAt: '06:00' })).toMatchObject({
      refreshEveryMinutes: 360,
      refreshAtMinute: 360,
    });
    expect(writeOf({ ...draft, refreshEvery: 0 }).refreshEveryMinutes).toBe(0);
  });

  it('sends only what changed of a stored schedule; «nur von Hand» keeps the time', () => {
    const scheduled: LiveSource = { ...stored, refresh: { everyMinutes: 720, atMinute: 300 } };
    const draft = draftOfSource(scheduled);
    expect(draft.refreshEvery).toBe(720);
    expect(draft.refreshAt).toBe('05:00');
    expect(writeOf(draft, scheduled)).toEqual({});
    expect(writeOf({ ...draft, refreshAt: '' }, scheduled)).toEqual({ refreshAtMinute: -1 });
    expect(writeOf({ ...draft, refreshEvery: 0 }, scheduled)).toEqual({ refreshEveryMinutes: 0 });
    // «nur von Hand» as the server sends it: 0 minutes, the time of day kept.
    const byHand: LiveSource = { ...stored, refresh: { everyMinutes: 0, atMinute: 300 } };
    expect(writeOf(draftOfSource(byHand), byHand)).toEqual({});
  });

  it('gives a file and a single stream no schedule', () => {
    expect(writeOf({ ...emptyDraft(), kind: 'm3u_file', refreshEvery: 360 })).not.toHaveProperty(
      'refreshEveryMinutes',
    );
  });

  it('reads and writes a time of day', () => {
    expect(timeOfMinute(0)).toBe('00:00');
    expect(timeOfMinute(1439)).toBe('23:59');
    expect(minuteOfTime('06:30')).toBe(390);
    expect(minuteOfTime('')).toBe(-1);
    expect(minuteOfTime('25:00')).toBe(-1);
  });
});
