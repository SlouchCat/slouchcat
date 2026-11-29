import { describe, expect, it } from 'vitest';
import { draftOfSource, emptyDraft, originOf, touchesAccess, writeOf } from './sourceDraft';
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
