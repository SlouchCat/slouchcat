import { describe, expect, it } from 'vitest';
import i18n from '@/i18n';
import type { LiveRemovalFacts } from '../queries';
import { exceptions, kept, losses, remaining } from '../RemovalFacts';
import { reportLine, reportParts, whenText } from './syncReport';

// The result of a sync and the removal facts in the mockup's words (concept 31 package 14, 20.3.4
// and 20.3.5): the server delivers the numbers and a few titles, the browser only the sentence.

const t = i18n.getFixedT('de');

describe('the result of a sync', () => {
  it('says today, yesterday or the date with the time', () => {
    const now = new Date(2026, 11, 17, 15, 0);
    expect(whenText(t, new Date(2026, 11, 17, 14, 5).toISOString(), 'de-CH', now)).toBe(
      'heute, 14:05',
    );
    expect(whenText(t, new Date(2026, 11, 16, 3, 0).toISOString(), 'de-CH', now)).toBe(
      'gestern, 03:00',
    );
  });

  it('names each part with what came new and where, and what is missing', () => {
    const at = new Date().toISOString();
    expect(
      reportParts(t, {
        at,
        scheduled: false,
        newChosen: { channels: 1, groups: ['CH: Sport'] },
        newOther: { channels: 4, groups: [] },
        newGroups: { channels: 9, groups: ['Neu A', 'Neu B'] },
        missing: { channels: 26, groups: [] },
      }),
    ).toEqual([
      '1 neuer Sender in der gewählten Gruppe «CH: Sport», im Angebot und eingeschaltet',
      '4 neue Sender in anderen Gruppen, nur in der Senderliste',
      '2 neue Gruppen mit 9 Sendern, nur in der Senderliste',
      '26 Sender fehlen in der Quelle und werden nach 14 Tagen entfernt',
    ]);
  });

  it('names one partly marked group by its title and several by their number', () => {
    const at = new Date().toISOString();
    expect(
      reportParts(t, { at, scheduled: false, newMarked: { channels: 2, groups: ['DE: Kino'] } }),
    ).toEqual(['2 neue Sender in der teils markierten Gruppe «DE: Kino», nur in der Senderliste']);
    expect(
      reportParts(t, {
        at,
        scheduled: false,
        newMarked: { channels: 5, groups: ['DE: Kino', 'CH: Sport', 'AT: News'], moreGroups: 2 },
      }),
    ).toEqual(['neue Sender in 5 teilweise gewählten Gruppen']);
    expect(
      reportParts(t, {
        at,
        scheduled: false,
        newMarked: { channels: 1, groups: [], moreGroups: 1 },
      }),
    ).toEqual(['neue Sender in einer teilweise gewählten Gruppe']);
  });

  it('says «nichts Neues» for a sync without news, planned in the heading', () => {
    const line = reportLine(t, { at: new Date().toISOString(), scheduled: true }, 'de-CH');
    expect(line).toMatch(/^Abgleich heute, \d\d:\d\d \(geplant\): nichts Neues\.$/);
  });
});

const facts = (extra: Partial<LiveRemovalFacts> = {}): LiveRemovalFacts => ({
  channels: 3,
  recordingRules: 0,
  recordings: 0,
  watching: [],
  watchingCount: 0,
  numbers: 3,
  numberLow: 104,
  numberHigh: 109,
  ownGroups: [],
  ownGroupsCount: 0,
  keepWarm: 0,
  favorites: 0,
  favoriteProfiles: 0,
  droppedGroups: [],
  droppedGroupsCount: 0,
  exceptions: [],
  exceptionsCount: 0,
  keptNames: 0,
  keptMappings: 0,
  remaining: [],
  ...extra,
});

describe('the removal facts', () => {
  it('names what is lost, the numbers first and the fetching last', () => {
    expect(
      losses(
        t,
        facts({
          keepWarm: 1,
          favorites: 2,
          favoriteProfiles: 1,
          ownGroups: [{ id: 3, name: 'Abend', channels: 2 }],
          ownGroupsCount: 2,
          droppedGroups: ['Sport'],
          droppedGroupsCount: 1,
        }),
      ),
    ).toEqual([
      '3 Nummern zwischen 104 und 109 werden frei.',
      'Der Platz in eigenen Gruppen: 2 in «Abend» und 1 weitere Gruppe.',
      'Bereithalten für 1 Sender.',
      'In den Favoriten: 2 Sender bei 1 Profil.',
      '1 Gruppe, die aus der Quelle entstanden ist und leer wird, fällt weg: «Sport». Eigene Gruppen bleiben, auch leer.',
      'Logos und Programmdaten holt der Server für sie nicht mehr.',
    ]);
  });

  it('says what stays stored, where they become exceptions and what stays in the offer', () => {
    expect(kept(t, facts({ keptNames: 2, keptMappings: 1 }))).toBe(
      '2 eigene Namen und 1 bestätigte Zuordnung der Programmdaten, falls du sie wieder markierst.',
    );
    expect(kept(t, facts())).toBe(
      'Eigene Namen und bestätigte Programmdaten, falls du sie wieder markierst.',
    );
    expect(
      exceptions(t, facts({ exceptions: [{ id: 4, title: 'CH: Sport' }], exceptionsCount: 1 })),
    ).toBe(
      '«CH: Sport» bleibt gewählt; diese Sender werden dort Ausnahmen, neue Sender kommen weiter dazu.',
    );
    expect(exceptions(t, facts())).toBeNull();
    expect(
      remaining(
        t,
        facts({
          remaining: [
            { sourceId: 1, sourceName: 'Kabel', channels: 0, groups: [] },
            { sourceId: 2, sourceName: 'Liste', channels: 12, groups: [] },
          ],
        }),
      ),
    ).toEqual([
      { sourceId: 1, title: 'Von dieser Quelle bleibt nichts im Angebot · Kabel' },
      { sourceId: 2, title: '12 Sender bleiben im Angebot · Liste' },
    ]);
    // One source (its own channel list): the box needs no name; the first groups follow.
    expect(
      remaining(
        t,
        facts({
          remaining: [
            {
              sourceId: 2,
              sourceName: 'Liste',
              channels: 12,
              groups: [{ id: 7, name: 'Sport', channels: 9 }],
            },
          ],
        }),
      ),
    ).toEqual([{ sourceId: 2, title: '12 Sender bleiben im Angebot', groups: 'Sport (9)' }]);
  });
});
