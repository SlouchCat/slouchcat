import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import {
  channel,
  channelPage,
  liveRights,
  MINUTE,
  recording,
  recordingPage,
  stubViewer,
  type Call,
} from './live-stubs';

// The recording pages for viewers (concept 28, stage 5, P14) by keyboard (rule 8: Tab, arrows,
// Enter, Back, visible focus, no focus trap): LS-08 «Meine Aufnahmen» (AK-L-193, the storage bar,
// filters and order in the address, «Läuft», «Fehlgeschlagen», the selection), LS-09 the details
// with the gaps in words and its time line (AK-L-194, AK-L-142 UI, AK-L-370 UI), LS-11 the tab
// «Termine» (AK-L-196), LS-12 the conflicts and notes (AK-L-197, AK-L-139 UI), LS-14 the recordings
// of the profiles with an age limit, read-only appointments and A-12 (AK-L-199, AK-L-364 UI), and
// the dialogs LD-01 «Ändern», LD-03 «einmal», LD-06, LD-07, LD-11. Against stubs of contract 1.52.0
// at a fixed clock (Saturday, 28 November 2026, 20:41 in Zurich); P12 runs them against the server.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type Brief = components['schemas']['LiveRecordingBrief'];
type Detail = components['schemas']['LiveRecording'];

const NOW = new Date('2026-11-28T20:41:00+01:00').getTime();
const MIDNIGHT = new Date('2026-11-28T00:00:00+01:00').getTime();
const at = (hours: number, minutes = 0) => MIDNIGHT + (hours * 60 + minutes) * MINUTE;
const GB = 1_000_000_000;

const one = channel(1);
const two = channel(2);

const RUNNING = '01JD0000000000000000000R01';
const DONE = '01JD0000000000000000000R02';
const GAPS = '01JD0000000000000000000R03';
const FAILED = '01JD0000000000000000000R04';
const PLANNED = '01JD0000000000000000000A01';
const MANUAL = '01JD0000000000000000000A02';
const KID = '01JD0000000000000000000K01';
const KID_PLANNED = '01JD0000000000000000000K02';

const ROW_ACTIONS: Brief['actions'] = {
  play: false,
  resume: false,
  delete: true,
  stop: false,
  extend: false,
  edit: true,
  retention: true,
};

function own(): Brief[] {
  return [
    recording(RUNNING, 'Testsendung Alpha', at(20, 15), at(21, 45), {
      kind: 'instant',
      state: 'recording',
      preMinutes: 0,
      bytes: 1 * GB,
      actions: {
        play: true,
        resume: false,
        delete: false,
        stop: true,
        extend: false,
        edit: false,
        retention: true,
      },
    }),
    recording(DONE, 'Testsendung Beta', at(-4, -45), at(-3, 15), {
      bytes: 4 * GB,
      progress: { positionMs: 30 * MINUTE, watched: false },
      actions: {
        play: true,
        resume: true,
        delete: true,
        stop: false,
        extend: false,
        edit: false,
        retention: true,
      },
      retention: {
        mode: 'days',
        days: 30,
        deleteAt: new Date('2026-12-27T22:00:00+01:00').getTime(),
      },
    }),
    recording(GAPS, 'Testsendung Gamma', at(19, 15), at(20, 15), {
      state: 'incomplete',
      bytes: 3 * GB,
      subtitle: 'Folge mit Gästen',
    }),
    recording(FAILED, 'Testsendung Delta', at(18), at(19), {
      state: 'failed',
      failReason: 'quota_full',
      bytes: undefined,
      actions: { ...ROW_ACTIONS, edit: false, retention: false },
    }),
    recording(PLANNED, 'Testsendung Epsilon', at(44, 15), at(45, 45), {
      state: 'scheduled',
      warnings: ['overlap'],
      expectedBytes: 6_400_000_000,
      adjustedFrom: at(44, 10),
      actions: ROW_ACTIONS,
    }),
    recording(MANUAL, 'Testkanal 2, So., 29.11., 21:00', at(45), at(46), {
      kind: 'manual',
      state: 'scheduled',
      channelId: 2,
      channelName: 'Testkanal 2',
      channelNumber: 2,
      preMinutes: 0,
      postMinutes: 0,
      warnings: ['channel_gone'],
      actions: ROW_ACTIONS,
    }),
  ];
}

/** The details of a row: the gaps of «Gamma», its tracks and a subtitle list outside the stream. */
function detailOf(row: Brief): Detail {
  return {
    ...row,
    gaps:
      row.id === GAPS
        ? [
            { from: at(19, 41), to: at(19, 44), reason: 'source_interrupted' },
            { from: at(19, 58), to: at(20, 1), reason: 'source_interrupted' },
          ]
        : [],
    tracks: { audio: [{ index: 0, language: 'de' }], subtitles: [] },
    ...(row.id === GAPS && {
      sourceSwitches: [at(19, 44)],
      outOfStreamTracks: [{ kind: 'subtitles', language: 'en' }],
    }),
  } satisfies Detail;
}

/** The recordings API of the active profile with rows that change; records every call. */
async function stubRecordings(
  page: Page,
  rights: { tv: boolean; recordings: boolean; profileRecordings?: boolean } = {
    tv: true,
    recordings: true,
  },
): Promise<Call[]> {
  await liveRights(page, rights);
  let rows = own();
  const kids: Brief[] = [
    recording(KID, 'Testsendung Kinder', at(-6), at(-5), {
      bytes: 900_000_000,
      actions: {
        play: rights.tv,
        resume: false,
        delete: true,
        stop: false,
        extend: false,
        edit: false,
        retention: false,
      },
    }),
    recording(KID_PLANNED, 'Testsendung Morgen', at(40), at(41), {
      state: 'scheduled',
      actions: {
        play: false,
        resume: false,
        delete: false,
        stop: false,
        extend: false,
        edit: false,
        retention: false,
      },
    }),
  ];
  return stubViewer(page, (method, path, url, body) => {
    if (method === 'GET' && path === '/channels') return channelPage([one, two], url);
    if (method === 'GET' && path === '/home') return { recent: [], favorites: [] };
    const profileId = url.searchParams.get('profileId');
    if (method === 'GET' && path === '/recordings') {
      if (profileId === '7') return recordingPage(kids, url);
      if (!rights.recordings) return undefined;
      return recordingPage(rows, url);
    }
    if (method === 'GET' && path === '/recordings/usage') {
      if (!rights.recordings) return undefined;
      return {
        quotaBytes: 20 * GB,
        ownBytes: 9 * GB,
        otherProfilesBytes: 2 * GB,
        freeBytes: 9 * GB,
      } satisfies components['schemas']['LiveRecordingUsage'];
    }
    if (method === 'GET' && path === '/profile-recordings') {
      if (!rights.profileRecordings) return undefined;
      return {
        items: [
          {
            profileId: 7,
            name: 'Mia',
            count: 1,
            bytes: 900_000_000,
            ...(rights.tv && { scheduled: 1 }),
          },
        ],
        total: 1,
        offset: 0,
      } satisfies components['schemas']['LiveProfileRecordingsPage'];
    }
    if (method === 'GET' && path === '/warnings') {
      if (!rights.recordings) return undefined;
      const items = rows
        .filter((row) => (row.warnings?.length ?? 0) > 0)
        .map((row) => ({
          recording: row,
          warnings: (row.warnings ?? []).map((kind) =>
            kind === 'overlap'
              ? { kind, severity: 'info' as const, otherRecordingId: MANUAL }
              : { kind, severity: 'danger' as const },
          ),
        }));
      return {
        items,
        total: items.length,
      } satisfies components['schemas']['LiveRecordingWarningPage'];
    }
    if (method === 'POST' && path === '/recordings/preview') {
      return {
        start: at(45),
        end: at(46),
        expectedBytes: 3_800_000_000,
        warnings: [{ kind: 'quota', severity: 'warning', freeBytes: 9 * GB, neededBytes: 12 * GB }],
        defaults: { preMinutes: 2, postMinutes: 10, retentionDays: 0 },
      } satisfies components['schemas']['LiveRecordingPreview'];
    }
    if (method === 'POST' && path === '/recordings') {
      const created = recording('01JD0000000000000000000N01', 'Neu', at(45), at(46), {
        kind: 'manual',
        state: 'scheduled',
      });
      rows = [...rows, created];
      return { recording: detailOf(created), warnings: [] };
    }
    if (method === 'POST' && path === '/recordings/delete') {
      const ids = (body as { ids: string[] }).ids;
      rows = rows.filter((row) => !ids.includes(row.id));
      return { deleted: ids.length, skipped: [] };
    }
    const stop = /^\/recordings\/(\w+)\/stop$/.exec(path);
    if (method === 'POST' && stop) {
      rows = rows.map((row) =>
        row.id === stop[1]
          ? { ...row, state: 'completed', actions: { ...row.actions, stop: false, delete: true } }
          : row,
      );
      return detailOf(rows.find((row) => row.id === stop[1])!);
    }
    const one_ = /^\/recordings\/(\w+)$/.exec(path);
    if (one_) {
      const row = [...rows, ...kids].find((entry) => entry.id === one_[1]);
      if (!row) return undefined;
      const kid = kids.includes(row);
      if (method === 'GET') {
        return {
          ...detailOf(row),
          ...(kid && { ownedByOtherProfile: { profileId: 7, profileName: 'Mia' } }),
        };
      }
      if (method === 'PATCH') {
        rows = rows.map((entry) =>
          entry.id === row.id ? { ...entry, rev: entry.rev + 1 } : entry,
        );
        return detailOf(row);
      }
      if (method === 'DELETE') {
        rows = rows.filter((entry) => entry.id !== row.id);
        return 204;
      }
    }
    return undefined;
  });
}

test('LS-08: storage, filters and order in the address, «Läuft», failed and a selection @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRecordings(page);
  await page.goto('/live/recordings');
  await expect(page.getByRole('heading', { level: 1, name: 'Meine Aufnahmen' })).toBeVisible();
  // The tab of the area with the right «Aufnahmen».
  await expect(page.getByRole('link', { name: 'Aufnahmen', exact: true })).toHaveAttribute(
    'aria-current',
    'page',
  );
  // The storage of the account: own, the other profiles without names, free.
  await expect(page.getByText('Speicher des Kontos: 11 GB von 20 GB belegt').first()).toBeVisible();
  await expect(page.getByText('Übrige Profile: 2 GB')).toBeVisible();
  await expect(page.getByText('Frei: 9 GB')).toBeVisible();
  // «Läuft» on top, then the grid; the failed one folded with its number.
  await expect(page.getByRole('heading', { level: 2, name: 'Läuft' })).toBeVisible();
  // The running card: its time, and the size so far on a line of its own (review R1).
  const writing = page.locator('li').filter({ hasText: 'Testsendung Alpha' }).first();
  await expect(writing.getByText('20:15–21:45', { exact: true })).toBeVisible();
  await expect(writing.getByText(/^1\sGB bisher$/)).toBeVisible();
  await expect(page.getByRole('link', { name: /Testsendung Beta/ })).toBeVisible();
  await expect(page.getByText('Wird am 27.12. gelöscht')).toBeVisible();
  await expect(page.getByText('Nicht aufgenommen: Der Speicher des Kontos war voll.')).toBeHidden();
  await expect(page.getByRole('link', { name: 'Geplant (2)' })).toBeVisible();

  // Keyboard: the filter bar is one toolbar (←/→), Enter chooses; the filter lands in the address.
  await resetFocus(page);
  const allFilter = page.getByRole('button', { name: /^Alle/ });
  await tabTo(page, allFilter, 40);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, page.getByRole('button', { name: /^Läuft/ }));
  for (const step of ['completed', 'incomplete', 'failed']) {
    await page.keyboard.press('ArrowRight');
    await expect(page.locator(':focus')).toHaveText(
      new RegExp(
        `^${step === 'completed' ? 'Fertig' : step === 'incomplete' ? 'Unvollständig' : 'Fehlgeschlagen'}`,
      ),
    );
  }
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/recordings\?state=failed$/);
  await expect(
    page.getByText('Nicht aufgenommen: Der Speicher des Kontos war voll.'),
  ).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: 'Läuft' })).toHaveCount(0);

  // The order through the select; the request carries it.
  await page.getByLabel('Sortierung').selectOption('size');
  await expect(page).toHaveURL(/state=failed&sort=size$/);
  await expect
    .poll(() =>
      calls.some((call) => call.url.includes('sort=size') && call.url.includes('state=failed')),
    )
    .toBe(true);
  // Back restores the filter before.
  await page.goBack();
  await expect(page).toHaveURL(/\?state=failed$/);

  // All again: Tab reaches the grid, → walks the cards, Enter opens the details, Back returns.
  await page.goto('/live/recordings');
  await resetFocus(page);
  const beta = page.getByRole('link', { name: /Testsendung Beta/ });
  await tabTo(page, page.getByRole('link', { name: /Testsendung Alpha/ }), 60);
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, beta);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(`/live/recordings/${DONE}`);
  await page.goBack();
  await expect(page).toHaveURL('/live/recordings');

  // «Auswählen»: the cards become check boxes; the bar says number and size; LD-06 asks.
  await page.getByRole('button', { name: 'Auswählen' }).click();
  const betaBox = page.getByRole('checkbox', { name: /Testsendung Beta/ });
  await betaBox.focus();
  await page.keyboard.press('Space');
  await expect(betaBox).toBeChecked();
  await expect(page.getByText('1 ausgewählt · 4 GB').first()).toBeVisible();
  const bulkDelete = page.getByRole('button', { name: 'Löschen', exact: true });
  await bulkDelete.focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Aufnahmen löschen?' });
  await expect(dialog.getByText('1 Aufnahme (4 GB) löschen?')).toBeVisible();
  // The focus starts on the harmless button; Escape keeps everything.
  await expectFocusOn(page, dialog.getByRole('button', { name: 'Abbrechen' }));
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(calls.some((call) => call.url === '/recordings/delete')).toBe(false);
  await page.getByRole('button', { name: 'Löschen', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Löschen' }).click();
  await expect(page.getByText('1 Aufnahme gelöscht.')).toBeVisible();
  expect(calls.find((call) => call.url === '/recordings/delete')?.body).toEqual({ ids: [DONE] });
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-08: empty, «Nicht gefunden» and no tab without the right «Aufnahmen»', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  await stubRecordings(page, { tv: true, recordings: false });
  await page.goto('/live');
  await expect(page.getByRole('heading', { level: 1, name: 'Live-TV' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Aufnahmen', exact: true })).toHaveCount(0);
  for (const address of ['/live/recordings', '/live/scheduled', '/live/scheduled/warnings']) {
    await page.goto(address);
    await expect(page.getByText('Nicht gefunden', { exact: true })).toBeVisible();
  }
});

test('LS-09: gaps in words and on the time line, tracks, LD-11 and «Aufnahme beenden» @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRecordings(page);
  await page.goto(`/live/recordings/${GAPS}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testsendung Gamma' })).toBeVisible();
  await expect(page.getByText('Unvollständig: 2 Lücken, zusammen 6 Minuten.')).toBeVisible();
  await expect(
    page.getByText('Von 19:41 bis 19:44: Der Sender war nicht erreichbar.'),
  ).toBeVisible();
  await expect(page.getByRole('img', { name: /Von 19:58 bis 20:01/ })).toBeVisible();
  await expect(page.getByText('2 Lücken schraffiert')).toBeVisible();
  await expect(page.getByText('Um 19:44 auf eine Ersatzquelle gewechselt.')).toBeVisible();
  await expect(page.getByText('Ton: Deutsch')).toBeVisible();
  await expect(page.getByText(/Untertitel Englisch \(eigene Spur der Quelle\)/)).toBeVisible();

  // Keyboard: Back first, then the buttons in a row (←/→); «Aufbewahrung» opens LD-11.
  await resetFocus(page);
  await tabTo(page, page.getByRole('link', { name: 'Abspielen' }), 60);
  await expect(page.getByRole('link', { name: 'Abspielen' })).toHaveAttribute(
    'href',
    `/live/recordings/${GAPS}/play`,
  );
  await page.keyboard.press('ArrowRight');
  const keep = page.getByRole('button', { name: 'Aufbewahrung' });
  await expectFocusOn(page, keep);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Aufbewahrung ändern' });
  await expect(dialog.getByRole('radio', { name: 'bis du löschst' })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(dialog.getByRole('radio', { name: '7 Tage' })).toBeChecked();
  await tabTo(page, dialog.getByRole('button', { name: 'Speichern' }), 5);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText('Aufbewahrung gespeichert.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ retentionDays: 7, rev: 1 });

  // A finished one with a position: «Weiter ab» and «Von vorne» into the player.
  await page.goto(`/live/recordings/${DONE}`);
  await expect(page.getByRole('link', { name: 'Weiter ab 00:30:00' })).toHaveAttribute(
    'href',
    `/live/recordings/${DONE}/play?from=resume`,
  );
  await expect(page.getByRole('link', { name: 'Von vorne' })).toHaveAttribute(
    'href',
    `/live/recordings/${DONE}/play?from=start`,
  );

  // A running one: «Aufnahme beenden» instead of «Löschen».
  await page.goto(`/live/recordings/${RUNNING}`);
  await expect(page.getByRole('button', { name: 'Löschen' })).toHaveCount(0);
  // «Aufnahme beenden» asks first (reviews M4 and R3): nothing stops before «Nur stoppen, behalten»,
  // the main button; deleting is a third, quiet choice.
  // By keyboard (rule 8): the dialog starts on «Weiter aufnehmen» with a visible ring.
  await page.getByRole('button', { name: 'Aufnahme beenden' }).press('Enter');
  const ask = page.getByRole('dialog', { name: 'Aufnahme beenden' });
  await expect(ask).toBeVisible();
  await expectFocusOn(page, ask.getByRole('button', { name: 'Weiter aufnehmen' }));
  await expect(ask.getByRole('button', { name: 'Stoppen und löschen' })).not.toHaveCSS(
    'background-color',
    'rgb(242, 119, 122)',
  );
  expect(
    calls.some((call) => call.method === 'POST' && call.url === `/recordings/${RUNNING}/stop`),
  ).toBe(false);
  await ask.getByRole('button', { name: 'Nur stoppen, behalten' }).click();
  await expect(page.getByText('Aufnahme beendet. Sie bleibt gespeichert.')).toBeVisible();
  expect(
    calls.some((call) => call.method === 'POST' && call.url === `/recordings/${RUNNING}/stop`),
  ).toBe(true);

  // A failed one: the reason and «Entfernen».
  await page.goto(`/live/recordings/${FAILED}`);
  await expect(
    page.getByText('Nicht aufgenommen: Der Speicher des Kontos war voll.'),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: 'Entfernen' })).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-11: appointments by day, rows by arrows, LD-01 «Ändern», LD-06 and LD-03 @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRecordings(page);
  await page.goto('/live/scheduled');
  await expect(page.getByRole('heading', { level: 1, name: 'Geplant' })).toBeVisible();
  await expect(page.getByText('2 Termine', { exact: true })).toBeVisible();
  await expect(page.getByText('2 Termine mit Warnungen')).toBeVisible();
  await expect(page.getByText('Hinweis: Überschneidung')).toBeVisible();
  await expect(page.getByText('Warnung: Sender nicht verfügbar')).toBeVisible();
  await expect(page.getByText('Vorlauf 2 · Nachlauf 10 Min.')).toBeVisible();

  // Keyboard: the first row's cell folds out with Enter, ↓ moves to the next row.
  await resetFocus(page);
  const first = page.getByRole('button', { name: /20:15–21:45/ });
  await tabTo(page, first, 60);
  await page.keyboard.press('Enter');
  await expect(first).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText('etwa 6.4 GB')).toBeVisible();
  await expect(page.getByText('Zeit angepasst: neu 20:15 statt 20:10')).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, page.getByRole('button', { name: /21:00–22:00/ }));

  // «Ändern» of the programme: LD-01 in the change mode; the pre-roll goes to 5 minutes.
  await page.getByRole('button', { name: 'Ändern: «Testsendung Epsilon»' }).click();
  const change = page.getByRole('dialog', { name: 'Aufnahme ändern' });
  await expect(change.getByText('Aufnahme von 20:13 bis 21:55')).toBeVisible();
  await change.getByLabel('Vorlauf').selectOption('5');
  await expect(change.getByText('Aufnahme von 20:10 bis 21:55')).toBeVisible();
  await change.getByRole('button', { name: 'Speichern' }).click();
  await expect(change).toHaveCount(0);
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
    rev: 1,
    preMinutes: 5,
    postMinutes: 10,
    retentionDays: 0,
  });

  // «Abbrechen» of the manual one: LD-06, the focus on «Behalten», then «Nicht aufnehmen».
  await page
    .getByRole('button', { name: 'Abbrechen: «Testkanal 2, So., 29.11., 21:00» nicht aufnehmen' })
    .focus();
  await page.keyboard.press('Enter');
  const cancel = page.getByRole('dialog', { name: 'Aufnahme nicht machen?' });
  // A fixed date with the weekday, never «am Morgen» (the sentence says «am {{when}}»).
  await expect(cancel).toContainText(
    'Aufnahme «Testkanal 2, So., 29.11., 21:00» am So., 29.11., 21:00 nicht machen?',
  );
  await expectFocusOn(page, cancel.getByRole('button', { name: 'Behalten' }));
  await page.keyboard.press('Tab');
  await page.keyboard.press('Enter');
  await expect(cancel).toHaveCount(0);
  await expect(page.getByText('Die Aufnahme wird nicht gemacht.')).toBeVisible();
  expect(
    calls.some((call) => call.method === 'DELETE' && call.url === `/recordings/${MANUAL}`),
  ).toBe(true);

  // «Neue Aufnahme»: LD-03 once, a channel and a time; the preview warns (LD-07), saving goes on.
  await page.getByRole('button', { name: 'Neue Aufnahme' }).click();
  const manual = page.getByRole('dialog', { name: 'Manuelle Aufnahme' });
  await manual.getByLabel('Sender', { exact: true }).selectOption('2');
  await manual.getByLabel('Datum', { exact: true }).fill('2026-11-29');
  await manual.getByLabel('Beginn', { exact: true }).fill('21:00');
  await manual.getByLabel('Ende', { exact: true }).fill('22:00');
  await expect(manual.getByLabel('Name', { exact: true })).toHaveValue(
    'Testkanal 2, So., 29.11., 21:00',
  );
  await expect(manual.getByText(/Dein Kontingent reicht voraussichtlich nicht/)).toBeVisible();
  await manual.getByRole('button', { name: 'Aufnahme planen' }).click();
  await expect(manual).toHaveCount(0);
  expect(calls.find((call) => call.method === 'POST' && call.url === '/recordings')?.body).toEqual({
    kind: 'manual',
    channelId: 2,
    start: at(45),
    end: at(46),
    name: 'Testkanal 2, So., 29.11., 21:00',
    preMinutes: 0,
    postMinutes: 0,
  });
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-12: cards by severity, «OK» hides a note, «Anderen Sender wählen» @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRecordings(page);
  await page.goto('/live/scheduled');
  await page.getByRole('link', { name: 'Warnungen ansehen' }).click();
  await expect(page).toHaveURL('/live/scheduled/warnings');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Konflikte und Warnungen' }),
  ).toBeVisible();
  await expect(
    page.getByText(
      '«Testsendung Epsilon» und «Testkanal 2, So., 29.11., 21:00» (21:00–22:00) überschneiden sich. Beide werden aufgenommen.',
    ),
  ).toBeVisible();
  await expect(
    page.getByText('Testkanal 2 ist nicht mehr im Angebot. Die Aufnahme kann nicht starten.'),
  ).toBeVisible();
  // AK-L-197: no tuner and no limit per provider in the words of the page.
  await expect(page.getByRole('main')).not.toContainText(/Tuner|Anbieterlimit/i);

  // Keyboard: «OK» of the note, then «Anderen Sender wählen» opens LD-03 in the change mode.
  await resetFocus(page);
  const ok = page.getByRole('button', { name: 'OK' });
  await tabTo(page, ok, 40);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Hinweis ausgeblendet.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
    acknowledge: ['overlap'],
    rev: 1,
  });
  const other = page.getByRole('button', { name: 'Anderen Sender wählen' });
  await other.focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Manuelle Aufnahme ändern' });
  await expect(dialog.getByLabel('Sender', { exact: true })).toHaveValue('2');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, other);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-14: the profiles with an age limit, deleting with a note, appointments read only @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRecordings(page, { tv: true, recordings: true, profileRecordings: true });
  await page.goto('/live/recordings');
  const link = page.getByRole('link', { name: 'Aufnahmen meiner Profile' });
  await expect(link).toBeVisible();
  await resetFocus(page);
  await tabTo(page, link, 40);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL('/live/recordings/profiles');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Aufnahmen meiner Profile' }),
  ).toBeVisible();

  // Closed at first; the heading says number, size and appointments. Enter opens it.
  const fold = page.getByRole('button', { name: /^Mia/ });
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByText('1 Aufnahme · 900 MB · 1 geplant')).toBeVisible();
  await resetFocus(page);
  await tabTo(page, fold, 40);
  await page.keyboard.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('link', { name: 'Testsendung Kinder', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: '«Testsendung Kinder» abspielen' })).toBeVisible();
  // The appointments only to read: no «Ändern», no «Abbrechen».
  await expect(page.getByRole('rowheader', { name: 'Testsendung Morgen' })).toBeVisible();
  await expect(page.getByText('Planungen ändert nur Mia selbst.')).toBeVisible();
  await expect(page.getByRole('button', { name: /Ändern|nicht aufnehmen/ })).toHaveCount(0);

  // Deleting: LD-06 says that Mia no longer sees it.
  const remove = page.getByRole('button', { name: '«Testsendung Kinder» löschen' });
  await tabTo(page, remove, 20);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Aufnahme löschen?' });
  await expect(dialog.getByText('Mia sieht die Aufnahme danach nicht mehr.')).toBeVisible();
  await dialog.getByRole('button', { name: 'Löschen' }).click();
  await expect(page.getByText('Aufnahme gelöscht.')).toBeVisible();
  expect(calls.some((call) => call.method === 'DELETE' && call.url === `/recordings/${KID}`)).toBe(
    true,
  );
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-14 without the own «Live-TV» (A-12): list, size and deleting, no playing @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  await stubRecordings(page, { tv: false, recordings: false, profileRecordings: true });
  await page.goto('/live/recordings/profiles');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Aufnahmen meiner Profile' }),
  ).toBeVisible();
  // The live area is gone; the way back leads to the profiles.
  await expect(page.getByRole('navigation', { name: 'Bereiche von Live-TV' })).toHaveCount(0);
  await expect(
    page.getByRole('main').getByRole('link', { name: 'Profile', exact: true }),
  ).toHaveAttribute('href', '/settings/profiles');
  await expect(page.getByText('Zum Abspielen braucht dein Profil selbst Live-TV.')).toBeVisible();
  await expect(page.getByText('1 Aufnahme · 900 MB', { exact: true })).toBeVisible();
  await resetFocus(page);
  const fold = page.getByRole('button', { name: /^Mia/ });
  await tabTo(page, fold, 40);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('link', { name: 'Testsendung Kinder', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: /abspielen/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: '«Testsendung Kinder» löschen' })).toBeVisible();
  await expect(page.getByText('Planungen ändert nur Mia selbst.')).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

// ---- Corrections after the design review of stage 5 (review-5-design-web) --------------------

/** The right edge of a box, and of the viewport. */
const right = (box: { x: number; width: number }) => box.x + box.width;

test('LS-11 and LS-14 on a phone: cards, every button on the screen (H2), the tab in view (M2) @keyboard', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.clock.setFixedTime(NOW);
  await stubRecordings(page, { tv: true, recordings: true, profileRecordings: true });
  await page.goto('/live/scheduled');
  await expect(page.getByRole('heading', { level: 1, name: 'Geplant' })).toBeVisible();
  // No table: a list of cards per day, the actions inside the screen.
  await expect(page.getByRole('table')).toHaveCount(0);
  const cards = page.getByRole('list', { name: /^Termine / });
  await expect(cards.first()).toBeVisible();
  const change = page.getByRole('button', { name: 'Ändern: «Testsendung Epsilon»' });
  const cancel = page.getByRole('button', {
    name: 'Abbrechen: «Testkanal 2, So., 29.11., 21:00» nicht aufnehmen',
  });
  for (const button of [change, cancel]) {
    await expect(button).toBeVisible();
    expect(right((await button.boundingBox())!)).toBeLessThanOrEqual(390);
  }
  // The current tab «Aufnahmen» is scrolled into the bar.
  const tab = page.getByRole('link', { name: 'Aufnahmen', exact: true });
  await expect(tab).toBeInViewport({ ratio: 1 });
  // Keyboard: Tab reaches «Ändern», Enter opens LD-01.
  await resetFocus(page);
  await tabTo(page, change, 60);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('dialog', { name: 'Aufnahme ändern' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expectFocusOn(page, change);

  // LS-14: the recordings and appointments of a profile as cards as well.
  await page.goto('/live/recordings/profiles');
  const fold = page.getByRole('button', { name: /^Mia/ });
  await fold.click();
  await expect(page.getByRole('table')).toHaveCount(0);
  const remove = page.getByRole('button', { name: '«Testsendung Kinder» löschen' });
  await expect(remove).toBeVisible();
  expect(right((await remove.boundingBox())!)).toBeLessThanOrEqual(390);
  await expect(page.getByRole('list', { name: /Mia/ }).first()).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-11 on a computer: the column «Sendung» keeps its words (M1), the names start with the button (M3)', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.clock.setFixedTime(NOW);
  await stubRecordings(page);
  await page.goto('/live/scheduled');
  const head = page.getByRole('columnheader', { name: 'Sendung' }).first();
  expect((await head.boundingBox())!.width).toBeGreaterThanOrEqual(200);
  // «Testsendung Epsilon» on one line: no break inside a word.
  const title = page.getByRole('cell', { name: 'Testsendung Epsilon', exact: true }).first();
  const lines = await title.evaluate((cell) => {
    const range = document.createRange();
    range.selectNodeContents(cell);
    return new Set([...range.getClientRects()].map((rect) => Math.round(rect.top))).size;
  });
  expect(lines).toBe(1);
  // WCAG 2.5.3: the spoken name begins with the word on the button.
  await expect(page.getByRole('button', { name: /^Abbrechen: / })).toHaveCount(2);
  await expect(page.getByRole('button', { name: /^Ändern: / })).toHaveCount(2);
});

test('LS-08 on a phone: the size on its own line (N2), «Löschen» of a selection as a button (N13), lengths in «Min.» (N3)', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.clock.setFixedTime(NOW);
  await stubRecordings(page);
  await page.goto('/live/recordings');
  await expect(page.getByRole('heading', { level: 1, name: 'Meine Aufnahmen' })).toBeVisible();
  // The card of «Beta»: date and length, then size and retention on a line of their own.
  const beta = page.locator('li').filter({ hasText: 'Testsendung Beta' }).first();
  await expect(beta).toContainText('120 Min.');
  // The name of the card begins with the channel: the initials of the logo are no words (N12).
  await expect(beta.getByRole('link')).toHaveAccessibleName(/^1 Testkanal 1 Testsendung Beta/);
  // Size and retention each whole on a line of their own (review R1).
  for (const line of [beta.getByText(/^4\sGB$/), beta.getByText('Wird am 27.12. gelöscht')]) {
    await expect(line).toBeVisible();
    expect(await line.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
  }
  // The running card: its time, and «1 GB bisher» on a line of its own, nothing cut (N2).
  const alpha = page.locator('li').filter({ hasText: 'Testsendung Alpha' }).first();
  const soFar = alpha.getByText(/^1\sGB bisher$/);
  await expect(soFar).toBeVisible();
  expect(await soFar.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
  // A selection on a phone: «Löschen» stands as a button, no menu of one entry.
  await page.getByRole('button', { name: 'Auswählen' }).click();
  await page.getByRole('checkbox', { name: /Testsendung Beta/ }).click();
  const bar = page.getByRole('region', { name: 'Ausgewählte Aufnahmen' });
  await expect(bar.getByRole('button', { name: 'Löschen' })).toBeVisible();
  await expect(bar.getByRole('button', { name: /Aktionen/ })).toHaveCount(0);
});

test('LS-11: a note (overlap) has a yellow dot, not a green one (N6)', async ({ page }) => {
  await page.clock.setFixedTime(NOW);
  await stubRecordings(page);
  await page.goto('/live/scheduled');
  const note = page.getByText('Hinweis: Überschneidung');
  await expect(note).toBeVisible();
  // The dot is the one before the words; the warning colour of the tokens (#e8b65a).
  const dot = note.locator('span[aria-hidden="true"]').first();
  await expect(dot).toHaveCSS('background-color', 'rgb(232, 182, 90)');
});
