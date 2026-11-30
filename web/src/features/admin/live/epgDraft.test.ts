import { describe, expect, it } from 'vitest';
import { draftOfEpgSource, emptyEpgDraft, epgDraftProblem, writeOfEpg } from './epgDraft';
import type { LiveEpgSource } from './types';

// The form of an EPG source (LA-10): one form for «hinzufügen» and «ändern»; the address is only
// ever written (T-28), an offer of a list goes as `offerSourceId` (Z-6), targets only for `url`.

const stored: LiveEpgSource = {
  id: 7,
  kind: 'url',
  name: 'XMLTV Beispiel',
  position: 0,
  enabled: true,
  site: 'https://epg.example.invalid',
  naiveTimeZone: 'UTC',
  shiftMinutes: 0,
  everyMinutes: 1440,
  state: 'ok',
  counts: { channels: 214, programmes: 48312, mapped: 12 },
  localTargets: [
    {
      id: 3,
      protocol: 'tcp',
      address: '192.168.1.20',
      prefixLength: 32,
      portFrom: 8080,
      portTo: 8080,
      wide: false,
      confirmedAt: 1,
    },
  ],
};

describe('writeOfEpg', () => {
  it('sends everything for a new address, with the defaults of 09 2.4 and 2.5', () => {
    const draft = { ...emptyEpgDraft(), name: ' XMLTV ', url: 'https://epg.example.invalid/a.xml' };
    expect(writeOfEpg(draft)).toEqual({
      kind: 'url',
      name: 'XMLTV',
      url: 'https://epg.example.invalid/a.xml',
      naiveTimeZone: 'UTC',
      shiftMinutes: 0,
      everyMinutes: 1440,
    });
  });

  it('takes the address a list names only as its source, never as a typed address', () => {
    const draft = { ...emptyEpgDraft(4), name: 'Aus der Liste' };
    expect(writeOfEpg(draft)).toMatchObject({ kind: 'url', offerSourceId: 4 });
    expect(writeOfEpg(draft)).not.toHaveProperty('url');
    expect(epgDraftProblem(draft)).toBeNull();
  });

  it('gives a file no interval and an Xtream source no targets of its own', () => {
    const file = { ...emptyEpgDraft(), kind: 'file' as const, name: 'Datei' };
    expect(epgDraftProblem(file)).toBe('file');
    const uploaded = { ...file, upload: { id: 'a'.repeat(32), name: 'guide.xml.gz', bytes: 10 } };
    expect(writeOfEpg(uploaded)).toEqual({
      kind: 'file',
      name: 'Datei',
      uploadId: 'a'.repeat(32),
      naiveTimeZone: 'UTC',
      shiftMinutes: 0,
    });
    const xtream = { ...emptyEpgDraft(), kind: 'xtream' as const, name: 'X', inputSourceId: '2' };
    expect(writeOfEpg(xtream)).toMatchObject({ kind: 'xtream', inputSourceId: 2 });
    expect(writeOfEpg(xtream)).not.toHaveProperty('localTargets');
  });

  it('sends only what changed for a stored source and never its address', () => {
    const draft = draftOfEpgSource(stored);
    expect(writeOfEpg(draft, stored)).toEqual({});
    expect(
      writeOfEpg(
        { ...draft, naiveTimeZone: 'Europe/Zurich', shiftMinutes: -60, everyMinutes: 0 },
        stored,
      ),
    ).toEqual({ naiveTimeZone: 'Europe/Zurich', shiftMinutes: -60, everyMinutes: 0 });
    expect(writeOfEpg({ ...draft, url: 'https://x.invalid/b.xml' }, stored)).toEqual({});
    expect(
      writeOfEpg({ ...draft, replaceUrl: true, url: 'https://x.invalid/b.xml' }, stored),
    ).toEqual({ url: 'https://x.invalid/b.xml' });
    expect(epgDraftProblem({ ...draft, replaceUrl: true }, stored)).toBe('url');
  });

  it('sends the whole list of targets once a stored one is revoked', () => {
    const draft = { ...draftOfEpgSource(stored), targets: [] };
    expect(writeOfEpg(draft, stored)).toEqual({ localTargets: [] });
  });

  it('asks for a name first', () => {
    expect(epgDraftProblem({ ...emptyEpgDraft(), url: 'https://x.invalid' })).toBe('name');
    expect(epgDraftProblem({ ...emptyEpgDraft(), name: 'A' })).toBe('url');
  });
});
