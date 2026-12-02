import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';
import {
  channel,
  channelPage,
  liveRights,
  liveRule,
  MINUTE,
  recording,
  recordingPage,
  rulePage,
  stubViewer,
} from './live-stubs';

// The series and recurring recordings for viewers (concept 28, stage 6, P9) by keyboard (rule 8:
// Tab, arrows, Enter, Escape, visible focus, no focus trap): LS-11 with the tabs «Termine»,
// «Serien» and «Wiederkehrend» in `?tab=` (the rules, their filters and numbers, «Folgen nicht
// erkennbar» AK-L-133, opened the next appointments and the skipped airings with their reason,
// «Gedächtnis leeren»), LD-02 «Ändern», LD-03 «wiederkehrend» with the hint on the change of the
// clock (AK-L-134) and without an end of the repetition (AK-L-363), LD-06 for a rule (end with
// keeping or deleting and the size) and for an appointment of a rule (leave out, it does not come
// back, AK-L-196), and the rules of a profile read only on LS-14 (AK-L-364). Against stubs of
// contract 1.53.0 at a fixed clock (Saturday, 28 November 2026, 20:41 in Zurich).

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type Brief = components['schemas']['LiveRecordingBrief'];
type Rule = components['schemas']['LiveRule'];

const NOW = new Date('2026-11-28T20:41:00+01:00').getTime();
const MIDNIGHT = new Date('2026-11-28T00:00:00+01:00').getTime();
const at = (hours: number, minutes = 0) => MIDNIGHT + (hours * 60 + minutes) * MINUTE;
const GB = 1_000_000_000;

const one = channel(1);
const two = channel(2);

const BETA = '01JD0000000000000000000S01';
const GAMMA = '01JD0000000000000000000S02';
const NEWS = '01JD0000000000000000000W01';
const KID_RULE = '01JD0000000000000000000S09';
const BETA_NEXT = '01JD0000000000000000000A11';
const SINGLE = '01JD0000000000000000000A12';

const APPOINTMENT_ACTIONS: Brief['actions'] = {
  play: false,
  resume: false,
  delete: true,
  stop: false,
  extend: false,
  edit: true,
  retention: true,
};

/** The next appointment of «Testserie Beta»: Sunday 20:05 on Testkanal 1. */
const betaNext = recording(BETA_NEXT, 'Testserie Beta', at(44, 5), at(45, 35), {
  kind: 'rule',
  ruleId: BETA,
  ruleKind: 'series',
  ruleName: 'Testserie Beta',
  episodeReliable: true,
  state: 'scheduled',
  bytes: undefined,
  expectedBytes: 6_400_000_000,
  actions: APPOINTMENT_ACTIONS,
});

function rules(): Rule[] {
  return [
    liveRule(BETA, 'Testserie Beta', {
      weekdays: [7],
      windowFrom: '20:00',
      windowTo: '22:30',
      firstRunOnly: true,
      keepLast: 10,
      counts: { scheduled: 1, recordings: 6, bytes: 31_400_000_000 },
      next: betaNext,
      upcoming: [betaNext],
      skipped: [
        {
          programme: {
            ref: '2-1764443700000-0a1b2c3d',
            title: 'Testserie Beta',
            start: at(44, 15),
          },
          channelId: 2,
          channelName: 'Testkanal 2',
          reason: 'other_channel',
        },
        {
          programme: { ref: '1-1764530100000-0a1b2c3d', title: 'Testserie Beta', start: at(68, 5) },
          channelId: 1,
          channelName: 'Testkanal 1',
          episode: { label: 'S2 F5', reliable: true },
          reason: 'already_recorded',
        },
      ],
    }),
    liveRule(GAMMA, 'Testserie Gamma', {
      allChannels: true,
      channelId: undefined,
      channelName: undefined,
      episodesDetectable: false,
      actions: { edit: true, delete: true, clearEpisodes: false },
      upcoming: [],
      skipped: [],
    }),
    liveRule(NEWS, 'Abendnachrichten', {
      kind: 'recurring',
      channelId: 2,
      channelName: 'Testkanal 2',
      startLocal: '19:30',
      durationMinutes: 25,
      weekdays: [1, 2, 3, 4, 5],
      preMinutes: 0,
      postMinutes: 0,
      keepLast: 5,
      actions: { edit: true, delete: true, clearEpisodes: false },
      counts: { scheduled: 10, recordings: 4, bytes: 5_200_000_000 },
      upcoming: [],
    }),
  ];
}

async function stubRules(page: Page, opts: { rules?: Rule[]; profileRecordings?: boolean } = {}) {
  let own = opts.rules ?? rules();
  // By start, as the server sends them.
  let appointments: Brief[] = [
    recording(SINGLE, 'Testsendung Epsilon', at(21, 0), at(22, 0), {
      state: 'scheduled',
      bytes: undefined,
      actions: APPOINTMENT_ACTIONS,
    }),
    betaNext,
  ];
  const kidRule = liveRule(KID_RULE, 'Testserie Kinder', {
    actions: { edit: false, delete: false, clearEpisodes: false },
    ownedByOtherProfile: { profileId: 7, profileName: 'Mia' },
    counts: { scheduled: 2, recordings: 1, bytes: 900_000_000 },
    upcoming: [],
    skipped: [],
  });
  await liveRights(page, {
    tv: true,
    recordings: true,
    profileRecordings: opts.profileRecordings ?? false,
  });
  const calls = await stubViewer(page, (method, path, url) => {
    const profileId = url.searchParams.get('profileId');
    if (method === 'GET' && path === '/channels') return channelPage([one, two], url);
    if (method === 'GET' && path === '/home') return { recent: [], favorites: [] };
    if (method === 'GET' && path === '/warnings') return { items: [], total: 0 };
    if (method === 'GET' && path === '/recordings') {
      return recordingPage(profileId === '7' ? [] : appointments, url);
    }
    if (method === 'GET' && path === '/recordings/usage') {
      return { quotaBytes: 20 * GB, ownBytes: 9 * GB, otherProfilesBytes: 0, freeBytes: 11 * GB };
    }
    if (method === 'GET' && path === '/profile-recordings') {
      if (!opts.profileRecordings) return undefined;
      return {
        items: [{ profileId: 7, name: 'Mia', count: 0, bytes: 0, scheduled: 2, rules: 1 }],
        total: 1,
        offset: 0,
      } satisfies components['schemas']['LiveProfileRecordingsPage'];
    }
    if (method === 'GET' && path === '/rules') {
      return rulePage(profileId === '7' ? [kidRule] : own, url);
    }
    if (method === 'POST' && path === '/rules/preview') {
      return {
        upcoming: [
          {
            start: at(67, 30),
            end: at(67, 55),
            channelId: 2,
            channelName: 'Testkanal 2',
            title: 'Abendnachrichten',
            expectedBytes: 1_300_000_000,
          },
        ],
        skipped: [],
        channels: [{ id: 2, name: 'Testkanal 2' }],
        episodesDetectable: true,
        firstRunDetectable: true,
        limitReached: false,
        warnings: [],
      } satisfies components['schemas']['LiveRulePreview'];
    }
    if (method === 'POST' && path === '/rules') {
      const created = liveRule('01JD0000000000000000000W02', 'Neu', { kind: 'recurring' });
      own = [...own, created];
      return created;
    }
    const episodes = /^\/rules\/(\w+)\/episodes$/.exec(path);
    if (method === 'DELETE' && episodes) return 204;
    const oneRule = /^\/rules\/(\w+)$/.exec(path);
    if (oneRule) {
      const rule = [...own, kidRule].find((entry) => entry.id === oneRule[1]);
      if (!rule) return undefined;
      if (method === 'GET') return rule;
      if (method === 'PATCH') return rule;
      if (method === 'DELETE') {
        own = own.filter((entry) => entry.id !== rule.id);
        appointments = appointments.filter((entry) => entry.ruleId !== rule.id);
        return 204;
      }
    }
    const oneRecording = /^\/recordings\/(\w+)$/.exec(path);
    if (method === 'DELETE' && oneRecording) {
      appointments = appointments.filter((entry) => entry.id !== oneRecording[1]);
      return 204;
    }
    return undefined;
  });
  return calls;
}

test('LS-11: the tabs in the address, a series opened, «Gedächtnis leeren» and LD-02 @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  await page.setViewportSize({ width: 1440, height: 900 });
  const calls = await stubRules(page);
  await page.goto('/live/scheduled');
  await expect(page.getByRole('heading', { level: 1, name: 'Geplant' })).toBeVisible();
  const tabs = page.getByRole('tablist', { name: 'Geplante Aufnahmen' });
  await expect(tabs.getByRole('tab', { name: /Termine/ })).toHaveAttribute('aria-selected', 'true');

  // ← and → move between the tabs and select them; the address follows.
  await resetFocus(page);
  await tabTo(page, tabs.getByRole('tab', { name: /Termine/ }), 40);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, tabs.getByRole('tab', { name: /Serien/ }));
  await expect(page).toHaveURL('/live/scheduled?tab=series');
  await expect(tabs.getByRole('tab', { name: /Serien/ })).toContainText('2');

  // The rows as in the mockup (design review M4): the name, below it the rule in one line with
  // channel, filters, «behalte 10» and numbers, then the state and the buttons in the row; a
  // series without episode marks says that reruns are recorded too (AK-L-133).
  await expect(
    page.getByText(
      'Testkanal 1 · So · 20:00–22:30 · nur Erstausstrahlungen · behalte 10 · 1 Termin geplant · 6 Aufnahmen',
      { exact: true },
    ),
  ).toBeVisible();
  await expect(
    page.getByText('alle Sender · alle behalten · 0 Termine geplant · 0 Aufnahmen', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    page.getByText('Folgen nicht erkennbar, Wiederholungen werden mit aufgenommen.'),
  ).toBeVisible();
  await expect(page.getByRole('columnheader')).toHaveCount(2);
  // A name has room for one line, the rule too.
  for (const text of ['Testserie Beta', 'Testkanal 1 · So · 20:00–22:30']) {
    const lines = await page
      .getByText(text, { exact: text === 'Testserie Beta' })
      .first()
      .evaluate(
        (element) =>
          element.getBoundingClientRect().height / parseFloat(getComputedStyle(element).lineHeight),
      );
    expect(lines, text).toBeLessThan(1.5);
  }

  // Enter on the name opens the row: next appointments, skipped airings with their reason.
  const beta = page.getByRole('button', { name: /^Testserie Beta/ });
  await tabTo(page, beta, 10);
  await page.keyboard.press('Enter');
  await expect(beta).toHaveAttribute('aria-expanded', 'true');
  // Below the page heading the fold-out has headings of level 2 (design review N6).
  await expect(page.getByRole('heading', { level: 2, name: 'Nächste Termine' })).toBeVisible();
  await expect(
    page.getByText('So., 29.11., 20:05–21:35 · Testkanal 1 · Testserie Beta'),
  ).toBeVisible();
  await expect(
    page.getByText(
      'So., 29.11., 20:15 · Testkanal 2: gleiche Sendung auf einem anderen Sender schon geplant',
    ),
  ).toBeVisible();
  await expect(
    page.getByText('Mo., 30.11., 20:05 · Testkanal 1 · S2 F5: Folge schon aufgenommen'),
  ).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, page.getByRole('button', { name: /^Testserie Gamma/ }));
  await page.keyboard.press('ArrowUp');
  await expectFocusOn(page, beta);

  // «Gedächtnis leeren» asks first; the focus starts on «Abbrechen». Its name begins with what it
  // shows (WCAG 2.5.3, design review M2).
  const memory = page.getByRole('button', { name: 'Gedächtnis leeren: «Testserie Beta»' });
  await expect(memory).toHaveText('Gedächtnis leeren');
  // Every button of the rules begins its name with the words it shows (WCAG 2.5.3, as axe
  // label-content-name-mismatch asks; the names of stage 5 do the same).
  const mismatched = await page.getByRole('main').evaluate((main) =>
    [...main.querySelectorAll('button[aria-label]')]
      .map((button) => ({
        name: button.getAttribute('aria-label') ?? '',
        text: (button as HTMLElement).innerText.trim(),
      }))
      .filter(
        ({ name, text }) => text !== '' && !name.toLowerCase().startsWith(text.toLowerCase()),
      ),
  );
  expect(mismatched).toEqual([]);
  await tabTo(page, memory, 20);
  await page.keyboard.press('Enter');
  const clear = page.getByRole('dialog', { name: 'Gedächtnis leeren?' });
  await expect(
    clear.getByText(
      'Folgen, die du noch als Aufnahme hast, bleiben übersprungen, bis du sie löschst.',
    ),
  ).toBeVisible();
  await expectFocusOn(page, clear.getByRole('button', { name: 'Abbrechen' }));
  await page.keyboard.press('Tab');
  await page.keyboard.press('Enter');
  await expect(clear).toHaveCount(0);
  await expect(page.getByText('Das Gedächtnis von «Testserie Beta» ist leer.')).toBeVisible();
  expect(
    calls.some((call) => call.method === 'DELETE' && call.url === `/rules/${BETA}/episodes`),
  ).toBe(true);

  // «Ändern»: LD-02 in the change mode, the focus on the chosen channel; Escape goes back.
  const edit = page.getByRole('button', { name: 'Ändern: «Testserie Beta»' });
  await edit.focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Serienaufnahme ändern' });
  await expectFocusOn(page, dialog.getByRole('radio', { name: /nur der Sender dieser Sendung/ }));
  await expect(dialog.getByRole('switch', { name: 'Nur Erstausstrahlungen' })).toBeChecked();
  await expect(dialog.getByLabel('Behalten')).toHaveValue('10');
  await expect(dialog.getByText(/Ende der Wiederholung/)).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, edit);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-11: ending a series keeps or deletes its recordings with their size (LD-06) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRules(page);
  await page.goto('/live/scheduled?tab=series');
  const end = page.getByRole('button', { name: 'Beenden: «Testserie Beta»' });
  await resetFocus(page);
  await tabTo(page, end, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Serienaufnahme beenden' });
  await expect(dialog.getByText('Serienaufnahme «Testserie Beta» beenden?')).toBeVisible();
  await expect(dialog.getByText(/1 geplanter Termin entfällt\./)).toBeVisible();
  await expectFocusOn(page, dialog.getByRole('button', { name: 'Behalten' }));
  await expect(dialog.getByRole('radio', { name: 'behalten' })).toBeChecked();
  await dialog.getByText('auch löschen (31.4 GB)', { exact: true }).click();
  await expect(
    dialog.getByText('Gelöschte Aufnahmen lassen sich nicht wiederherstellen.'),
  ).toBeVisible();
  await dialog.getByRole('button', { name: 'Beenden' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(
    page.getByText('Serienaufnahme «Testserie Beta» beendet, 6 Aufnahmen gelöscht.'),
  ).toBeVisible();
  expect(
    calls.some(
      (call) => call.method === 'DELETE' && call.url === `/rules/${BETA}?recordings=delete`,
    ),
  ).toBe(true);
});

test('LS-11: an appointment of a series is left out and does not come back (AK-L-196) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRules(page);
  await page.goto('/live/scheduled');
  // The kind of the row is «Serie», its origin the series.
  await expect(page.getByRole('cell', { name: 'Serie', exact: true })).toBeVisible();
  const cancel = page.getByRole('button', { name: '«Testserie Beta» nicht aufnehmen' });
  await resetFocus(page);
  await tabTo(page, cancel, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Aufnahme nicht machen?' });
  await expectFocusOn(page, dialog.getByRole('button', { name: 'Behalten' }));
  await expect(dialog.getByRole('radio', { name: 'Nur diesen Termin auslassen' })).toBeChecked();
  // The whole series: the numbers of the rule and the choice for its recordings.
  // The title follows the choice (design review M3).
  await dialog.getByText('Ganze Serienaufnahme «Testserie Beta» beenden', { exact: true }).click();
  const whole = page.getByRole('dialog', { name: 'Serienaufnahme beenden' });
  // The question follows as well: no longer «Aufnahme … nicht machen?» (re-check 1).
  await expect(whole.getByText('Serienaufnahme «Testserie Beta» beenden?')).toBeVisible();
  await expect(whole.getByText(/nicht machen\?/)).toHaveCount(0);
  await expect(whole.getByText(/1 geplanter Termin entfällt\./)).toBeVisible();
  await expect(whole.getByRole('button', { name: 'Beenden' })).toBeVisible();
  await whole.getByText('Nur diesen Termin auslassen', { exact: true }).click();
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Nicht aufnehmen' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByText('Der Termin wird ausgelassen und kommt nicht wieder.')).toBeVisible();
  expect(
    calls.some(
      (call) => call.method === 'DELETE' && call.url === `/recordings/${BETA_NEXT}?skip=true`,
    ),
  ).toBe(true);
  expect(calls.some((call) => call.method === 'DELETE' && call.url.startsWith('/rules/'))).toBe(
    false,
  );
});

test('LS-11 «Wiederkehrend»: the rule in words and LD-03 «wiederkehrend» (AK-L-134, AK-L-363) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRules(page);
  await page.goto('/live/scheduled?tab=recurring');
  await expect(page.getByRole('tab', { name: /Wiederkehrend/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await expect(
    page.getByText('Testkanal 2 · Mo–Fr ab 19:30, 25 Min. · behalte 5 · kein Termin im Programm', {
      exact: true,
    }),
  ).toBeVisible();

  // «Neue Aufnahme» here starts with «täglich».
  const create = page.getByRole('button', { name: 'Neue Aufnahme' });
  await resetFocus(page);
  await tabTo(page, create, 40);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Manuelle Aufnahme' });
  await expect(dialog.getByRole('radio', { name: 'täglich' })).toBeChecked();
  await expect(dialog.getByLabel('Datum')).toHaveCount(0);
  await expect(dialog.getByText(/Eine Aufnahme in dieser Stunde beginnt um 03:00/)).toBeVisible();
  await expect(dialog.getByText(/läuft, bis du sie beendest/)).toBeVisible();
  await expect(dialog.getByText(/Ende der Wiederholung/)).toHaveCount(0);
  // No channel yet: nothing to preview, no empty box «Demnächst» (design review N3).
  await expect(dialog.getByRole('heading', { name: 'Demnächst' })).toHaveCount(0);
  await dialog.getByLabel('Sender', { exact: true }).selectOption('2');
  await expect(dialog.getByRole('heading', { name: 'Demnächst' })).toBeVisible();
  await dialog.getByText('an Wochentagen', { exact: true }).click();
  await expect(dialog.getByText('Wähle mindestens einen Tag.')).toBeVisible();
  await dialog.getByRole('button', { name: 'Samstag' }).click();
  await dialog.getByLabel('Beginn', { exact: true }).fill('19:30');
  await dialog.getByLabel('Dauer in Minuten').fill('25');
  await expect(dialog.getByLabel('Name', { exact: true })).toHaveValue('Testkanal 2, Sa 19:30');
  await expect(dialog.getByText('etwa 1.3 GB je Aufnahme')).toBeVisible();
  await dialog.getByRole('button', { name: 'Aufnahme planen' }).click();
  await expect(dialog).toHaveCount(0);
  expect(calls.find((call) => call.method === 'POST' && call.url === '/rules')?.body).toMatchObject(
    {
      kind: 'recurring',
      channelId: 2,
      weekdays: [6],
      startLocal: '19:30',
      durationMinutes: 25,
      name: 'Testkanal 2, Sa 19:30',
    },
  );

  // «Ändern» of the rule: LD-03 without «einmal»; «Wiederkehrende Aufnahme beenden» opens LD-06.
  await page.getByRole('button', { name: 'Ändern: «Abendnachrichten»' }).click();
  const change = page.getByRole('dialog', { name: 'Wiederkehrende Aufnahme ändern' });
  await expect(change.getByRole('radio', { name: 'Mo–Fr' })).toBeChecked();
  await expect(change.getByRole('radio', { name: 'einmal' })).toHaveCount(0);
  await change.getByRole('button', { name: 'Wiederkehrende Aufnahme beenden' }).focus();
  await page.keyboard.press('Enter');
  const end = page.getByRole('dialog', { name: 'Wiederkehrende Aufnahme beenden' });
  await expect(end.getByText(/10 geplante Termine entfallen\./)).toBeVisible();
  await expectFocusOn(page, end.getByRole('button', { name: 'Behalten' }));
  await page.keyboard.press('Escape');
  await expect(end).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-11: empty tabs say what to do', async ({ page }) => {
  await page.clock.setFixedTime(NOW);
  await stubRules(page, { rules: [] });
  await page.goto('/live/scheduled?tab=series');
  await expect(page.getByText('Keine Serienaufnahmen.')).toBeVisible();
  await expect(page.getByText('Öffne eine Sendung und wähle «Serie aufnehmen».')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Zum Programm' })).toBeVisible();
  await page.getByRole('tab', { name: /Wiederkehrend/ }).click();
  await expect(page).toHaveURL('/live/scheduled?tab=recurring');
  await expect(page.getByText('Keine wiederkehrenden Aufnahmen.')).toBeVisible();
  await page.getByRole('tab', { name: /Termine/ }).click();
  await expect(page).toHaveURL('/live/scheduled');
});

test('LS-14: the rules of a profile only to read (AK-L-364) @keyboard', async ({ page }) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubRules(page, { profileRecordings: true });
  await page.goto('/live/recordings/profiles');
  const fold = page.getByRole('button', { name: /^Mia/ });
  await expect(page.getByText('0 Aufnahmen · 0 Byte · 2 geplant · 1 Regel')).toBeVisible();
  await resetFocus(page);
  await tabTo(page, fold, 40);
  await page.keyboard.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  const rule = page.getByRole('button', { name: /^Testserie Kinder/ });
  await expect(rule).toBeVisible();
  // The rules apart from the appointments under their own heading (design review N7), with the
  // kind first in their line.
  await expect(
    page.getByRole('heading', { level: 3, name: 'Serien und wiederkehrende Aufnahmen' }),
  ).toBeVisible();
  await expect(page.getByText(/^Serie · Testkanal 1 · alle behalten/)).toBeVisible();
  await expect(page.getByText('Planungen ändert nur Mia selbst.')).toBeVisible();
  // Only to read: no «Ändern», no «Beenden», no «Gedächtnis leeren».
  await tabTo(page, rule, 20);
  await page.keyboard.press('Enter');
  await expect(rule).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText('Gerade kein Termin im Programm.')).toBeVisible();
  // Below the heading of the rules (level 3) the fold-out has level 4 (design review N6).
  await expect(page.getByRole('heading', { level: 4, name: 'Nächste Termine' })).toBeVisible();
  // What the rule of another profile skips stays with that profile (07 4.3).
  await expect(page.getByRole('heading', { name: 'Übersprungen' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /ändern|beenden|Gedächtnis/i })).toHaveCount(0);
  expect(
    calls.some(
      (call) =>
        call.method === 'GET' &&
        call.url.startsWith('/rules?kind=series&') &&
        call.url.endsWith('&profileId=7'),
    ),
  ).toBe(true);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-11 and LS-14 on a phone: the rules as cards, every button within 390 px (design review H1) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  await page.setViewportSize({ width: 390, height: 844 });
  await stubRules(page, { profileRecordings: true });
  const inView = async (name: string) => {
    const box = await page.getByRole('button', { name }).boundingBox();
    expect(box, name).not.toBeNull();
    expect(box!.x, name).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width, name).toBeLessThanOrEqual(390);
  };
  const noOverflow = async () =>
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      ),
    ).toBe(0);

  for (const tab of ['series', 'recurring'] as const) {
    await page.goto(`/live/scheduled?tab=${tab}`);
    const cards = page.getByRole('list', {
      name: tab === 'series' ? 'Serienaufnahmen' : 'Wiederkehrende Aufnahmen',
    });
    await expect(cards).toBeVisible();
    await expect(page.getByRole('table')).toHaveCount(0);
    const name = tab === 'series' ? 'Testserie Beta' : 'Abendnachrichten';
    await inView(`Ändern: «${name}»`);
    await inView(`Beenden: «${name}»`);
    await noOverflow();
  }

  // The details of a card open with Enter on «Details»: the next appointments and the memory.
  await page.goto('/live/scheduled?tab=series');
  const details = page.getByText('Details', { exact: true }).first();
  await resetFocus(page);
  await tabTo(page, details, 60);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: 'Nächste Termine' }).first()).toBeVisible();
  await inView('Gedächtnis leeren: «Testserie Beta»');
  await noOverflow();

  // LS-14: the rules of Mia as cards as well.
  await page.goto('/live/recordings/profiles');
  await page.getByRole('button', { name: /^Mia/ }).click();
  await expect(
    page.getByRole('list', { name: 'Serien und wiederkehrende Aufnahmen von Mia' }),
  ).toBeVisible();
  await noOverflow();
});

test('LD-02: «Behalten», «Vorlauf» and «Nachlauf» stay in one row, the hint below it (design review N2)', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  await page.setViewportSize({ width: 1440, height: 900 });
  await stubRules(page);
  await page.goto('/live/scheduled?tab=series');
  await page.getByRole('button', { name: 'Ändern: «Testserie Gamma»' }).click();
  const dialog = page.getByRole('dialog', { name: 'Serienaufnahme ändern' });
  await expect(dialog.getByRole('heading', { name: 'Demnächst' })).toBeVisible();
  // The tops within the form (the dialog is centred, grows and scrolls).
  const tops = () =>
    dialog.locator('form').evaluate((form) => {
      const base = form.getBoundingClientRect().top;
      return ['Behalten', 'Vorlauf', 'Nachlauf'].map((label) => {
        const select = [...form.querySelectorAll('select')].find(
          (element) => element.labels?.[0]?.textContent?.trim() === label,
        );
        return (select?.getBoundingClientRect().top ?? Number.NaN) - base;
      });
    });
  const before = await tops();
  await dialog.getByLabel('Behalten', { exact: true }).selectOption('3');
  await expect(dialog.getByText(/löscht Slouchcat die älteste/)).toBeVisible();
  const after = await tops();
  // The three fields share a row, and choosing a number moves none of them.
  for (const [index, top] of after.entries()) {
    expect(Math.abs(top - after[0])).toBeLessThan(2);
    expect(Math.abs(top - before[index])).toBeLessThan(2);
  }
});

test('LS-11: an opened rule stays open when the width crosses 768 px (table and cards)', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  await page.setViewportSize({ width: 1440, height: 900 });
  await stubRules(page);
  await page.goto('/live/scheduled?tab=series');
  const beta = page.getByRole('button', { name: /^Testserie Beta/ });
  await beta.click();
  await expect(beta).toHaveAttribute('aria-expanded', 'true');
  // A phone: the card of the rule has its details open.
  await page.setViewportSize({ width: 390, height: 844 });
  const cards = page.getByRole('list', { name: 'Serienaufnahmen' });
  await expect(cards).toBeVisible();
  await expect(cards.locator('details').first()).toHaveAttribute('open', '');
  await expect(cards.locator('details').nth(1)).not.toHaveAttribute('open', '');
  await expect(cards.getByRole('heading', { name: 'Nächste Termine' })).toBeVisible();
  // Closed on the phone, it is closed in the table again.
  await cards.getByText('Details', { exact: true }).first().click();
  await expect(cards.locator('details').first()).not.toHaveAttribute('open', '');
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(beta).toHaveAttribute('aria-expanded', 'false');
});
