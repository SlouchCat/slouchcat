import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
import { at, channel, page, recording, recordingsApi, rule, storageOf } from '@/test/recordings';

// «Sendung aufnehmen» from a line of «Fernsehen» (concept 32, 14.5; `#web/sofortaufnahme`,
// `#web/sofortaufnahme-ohne-programmdaten`, `#web/kontingent-sofort`): an instant recording of
// the running programme, or of a length without programme data; «Serie aufnehmen» creates the rule
// and records the running episode (E-M11). The server decides; refusals are messages (E-M5).

const NEWS = { title: 'Abendnachrichten', start: at(-10), end: at(20) };
const channels = [channel(1, 'Eins', { now: NEWS }), channel(2, 'Zwei')];

const created = (title: string) =>
  json(
    recording('n1', { kind: 'instant', state: 'recording', programme: { ...NEWS, title } }),
    201,
  );

const posts = (calls: { method: string; path: string; body: unknown }[]) =>
  calls.filter((call) => call.method === 'POST').map(({ path, body }) => ({ path, body }));

const reads = (calls: { method: string; path: string }[], path: string) =>
  calls.filter((call) => call.method === 'GET' && call.path === path).length;

async function openDialog(name: string) {
  await userEvent.click(await screen.findByRole('button', { name: `${name} aufnehmen` }));
  return screen.findByRole('dialog', { name: 'Sendung aufnehmen' });
}

describe('the dialog «Sendung aufnehmen»', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('records the running programme from now, then says so on the page', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: { 'POST /live/recordings': () => created('Abendnachrichten') },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    expect(within(dialog).getByText('Abendnachrichten')).toBeVisible();
    expect(within(dialog).getByText('Eins · Ab sofort bis 5 Min. nach Sendungsende')).toBeVisible();
    expect(within(dialog).getByRole('radio', { name: /Nur diese Sendung/ })).toBeChecked();
    expect(
      within(dialog).getByText('Originalqualität · gemeinsames Kontingent des Kontos'),
    ).toBeVisible();
    // No warning while the quota has room.
    expect(within(dialog).queryByText(/Kontingent erreicht/)).toBeNull();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(await screen.findByText('«Abendnachrichten» wird aufgenommen.')).toBeVisible();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(posts(calls)).toEqual([
      {
        path: '/live/recordings',
        body: { channelId: 1, instant: true, programmeStart: NEWS.start },
      },
    ]);
  });

  it('says politely that the order is on its way while the button waits (H-h)', async () => {
    let answer: (() => void) | undefined;
    recordingsApi({
      channels,
      routes: {
        'POST /live/recordings': () =>
          new Promise<Response>((resolve) => {
            answer = () => resolve(created('Abendnachrichten'));
          }),
      },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    const waiting = await within(dialog).findByRole('button', { name: 'Wird bestellt …' });
    expect(waiting).toHaveAttribute('aria-busy', 'true');
    expect(
      within(dialog)
        .getAllByRole('status')
        .some((region) => region.textContent === 'Wird bestellt …'),
    ).toBe(true);
    answer?.();
    expect(await screen.findByText('«Abendnachrichten» wird aufgenommen.')).toBeVisible();
    // No announcement is left that names the closed dialog's button (axe `role-img-alt`, W-7).
    const orphans = [...document.querySelectorAll('[role="img"][aria-labelledby]')].filter(
      (node) => !document.getElementById(node.getAttribute('aria-labelledby') ?? ''),
    );
    expect(orphans).toEqual([]);
  });

  it('asks for the length on a channel without programme data (7.5)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: { 'POST /live/recordings': () => created('Zwei') },
    });
    renderApp('/tv');
    const dialog = await openDialog('Zwei');
    expect(within(dialog).getByText('Zwei · Keine Programmdaten')).toBeVisible();
    expect(within(dialog).queryByRole('radio', { name: /Nur diese Sendung/ })).toBeNull();
    const lengths = within(dialog).getByRole('radiogroup', { name: 'Dauer' });
    expect(
      within(lengths)
        .getAllByRole('radio')
        .map((radio) => radio.closest('label')?.textContent),
    ).toEqual(['30 Min.', '60 Min.', '90 Min.', '120 Min.', '180 Min.']);
    expect(within(lengths).getByRole('radio', { name: '60 Min.' })).toBeChecked();
    expect(lengths).toHaveAccessibleDescription(
      'Die Aufnahme beginnt sofort und endet nach der gewählten Dauer.',
    );
    await userEvent.click(within(lengths).getByRole('radio', { name: '90 Min.' }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(posts(calls)).toEqual([
      { path: '/live/recordings', body: { channelId: 2, instant: true, minutes: 90 } },
    ]);
  });

  it('orders nothing for a programme that ended while the dialog stood open (R-2)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const { calls } = recordingsApi({
        channels,
        routes: { 'POST /live/recordings': () => created('Danach') },
      });
      renderApp('/tv');
      for (const what of [/Nur diese Sendung/, /Serie aufnehmen/]) {
        const dialog = await openDialog('Eins');
        await userEvent.click(within(dialog).getByRole('radio', { name: what }));
        // Ended a second ago: «from now» would record the programme after it.
        const before = Date.now();
        vi.setSystemTime(Date.parse(NEWS.end) + 1000);
        await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
        expect(await screen.findByText('Diese Sendung ist vorbei.')).toBeVisible();
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        vi.setSystemTime(before);
      }
      expect(posts(calls)).toEqual([]);
    } finally {
      vi.useRealTimers();
    }
  });

  it('warns at a reached quota but keeps the button; the refusal is a message (E-M5)', async () => {
    const { calls } = recordingsApi({
      channels,
      storage: () => json(storageOf({ level: 'reached', availableBytes: 0 })),
      routes: { 'POST /live/recordings': () => problem(409, 'recording_quota_reached') },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    expect(within(dialog).getByText('Kontingent erreicht')).toBeVisible();
    expect(
      within(dialog).getByText(
        'Im Moment kann keine Aufnahme beginnen. Lösche eine Aufnahme, um Platz zu schaffen.',
      ),
    ).toBeVisible();
    const submit = within(dialog).getByRole('button', { name: 'Aufnehmen' });
    expect(submit).toBeEnabled();
    await userEvent.click(submit);
    // The refusal of the server is a message of the page with the way to «Aufnahmen», where room
    // is made (`#web/kontingent-sofort`, B6); the dialog closes.
    const message = await screen.findByText(
      'Das Aufnahmekontingent des Kontos ist erreicht. Aufgenommen wird erst wieder, wenn Platz frei ist.',
    );
    expect(message).toBeVisible();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const notice = message.closest('[role="status"], [aria-live]') as HTMLElement;
    expect(within(notice).getByRole('link', { name: 'Aufnahmen' })).toHaveAttribute(
      'href',
      '/tv/recordings',
    );
    expect(posts(calls)).toHaveLength(1);
  });

  it('records the series and the running episode from now (E-M11)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: {
        'POST /live/recordings/rules': () => json(rule('s1', 'Abendnachrichten'), 201),
        'POST /live/recordings': () => created('Abendnachrichten'),
      },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    const series = within(dialog).getByRole('radio', { name: /Serie aufnehmen/ });
    expect(
      within(dialog).getByText(
        'Jede Folge einmal · nur Eins. Diese Folge beginnt ab jetzt; eine spätere Ausstrahlung derselben Folge wird nochmals aufgenommen.',
      ),
    ).toBeVisible();
    await userEvent.click(series);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(
      await screen.findByText('Serienregel angelegt; die laufende Folge wird aufgenommen.'),
    ).toBeVisible();
    expect(posts(calls)).toEqual([
      { path: '/live/recordings/rules', body: { channelId: 1, programmeStart: NEWS.start } },
      {
        path: '/live/recordings',
        body: { channelId: 1, instant: true, programmeStart: NEWS.start },
      },
    ]);
  });

  it('keeps the rule when the episode is refused and says so with the reason (E-M11)', async () => {
    recordingsApi({
      channels,
      routes: {
        'POST /live/recordings/rules': () => json(rule('s1', 'Abendnachrichten'), 201),
        'POST /live/recordings': () => problem(409, 'recording_quota_reached'),
      },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.click(within(dialog).getByRole('radio', { name: /Serie aufnehmen/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    const half = await screen.findByText(
      'Serienregel angelegt, aber die laufende Folge wird nicht aufgenommen: Das Aufnahmekontingent des Kontos ist erreicht. Aufgenommen wird erst wieder, wenn Platz frei ist.',
    );
    expect(half).toBeVisible();
    expect(screen.queryByRole('dialog')).toBeNull();
    // The half success offers the way to «Aufnahmen» too (`#web/weiche-serie-laufend~a`, B6).
    const notice = half.closest('[aria-live]') as HTMLElement;
    expect(within(notice).getByRole('link', { name: 'Aufnahmen' })).toHaveAttribute(
      'href',
      '/tv/recordings',
    );
  });

  it('makes no second call when the rule is refused, and names the limit (E-M11)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: {
        'POST /live/recordings/rules': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'programmeStart', code: 'rule_limit_reached' }],
          }),
      },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.click(within(dialog).getByRole('radio', { name: /Serie aufnehmen/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(
      await within(dialog).findByText('Das Konto hat schon 100 Serienregeln. Mehr gehen nicht.'),
    ).toBeVisible();
    expect(posts(calls).map((call) => call.path)).toEqual(['/live/recordings/rules']);
  });

  it('says that the order stands when the profile may not see it (202)', async () => {
    recordingsApi({
      channels,
      routes: { 'POST /live/recordings': () => new Response(null, { status: 202 }) },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(
      await screen.findByText('Die Aufnahme ist bestellt; dieses Profil darf sie nicht sehen.'),
    ).toBeVisible();
  });

  it('orders nothing more when the server no longer runs the programme (409)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: { 'POST /live/recordings': () => problem(409, 'programme_changed') },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    const channelReads = reads(calls, '/live/channels');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(
      await within(dialog).findByText('Diese Sendung steht nicht mehr in den Programmdaten.'),
    ).toBeVisible();
    // No length is asked: that would record whatever runs now.
    expect(within(dialog).queryByRole('radiogroup', { name: 'Dauer' })).toBeNull();
    expect(posts(calls).map((call) => call.body)).toEqual([
      { channelId: 1, instant: true, programmeStart: NEWS.start },
    ]);
    // «Jetzt» of the channel list is read anew too, not only the guide (W-1).
    await waitFor(() => expect(reads(calls, '/live/channels')).toBe(channelReads + 1));
  });

  it('keeps the rule and names the reason when the running episode is refused (409)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: {
        'POST /live/recordings/rules': () => json(rule('s1', 'Abendnachrichten'), 201),
        'POST /live/recordings': () => problem(409, 'programme_changed'),
      },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.click(within(dialog).getByRole('radio', { name: /Serie aufnehmen/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(
      await screen.findByText(
        'Serienregel angelegt, aber die laufende Folge wird nicht aufgenommen: Diese Sendung steht nicht mehr in den Programmdaten.',
      ),
    ).toBeVisible();
    expect(posts(calls)).toEqual([
      { path: '/live/recordings/rules', body: { channelId: 1, programmeStart: NEWS.start } },
      {
        path: '/live/recordings',
        body: { channelId: 1, instant: true, programmeStart: NEWS.start },
      },
    ]);
  });

  it('closes with «Abbrechen» and returns the focus to the button', async () => {
    recordingsApi({ channels });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Abbrechen' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Eins aufnehmen' })).toHaveFocus(),
    );
  });

  it('orders once more without the length when the server knows a programme (H-4)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: {
        'POST /live/recordings': (call) =>
          (call.body as { minutes?: number }).minutes === undefined
            ? created('Spätausgabe')
            : problem(422, 'validation_failed', {
                errors: [{ field: 'minutes', code: 'not_allowed' }],
              }),
      },
    });
    renderApp('/tv');
    const dialog = await openDialog('Zwei');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(await screen.findByText('«Spätausgabe» wird aufgenommen.')).toBeVisible();
    expect(posts(calls).map((call) => call.body)).toEqual([
      { channelId: 2, instant: true, minutes: 60 },
      { channelId: 2, instant: true },
    ]);
  });

  it('tries without the length only once (H-4)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: {
        'POST /live/recordings': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'minutes', code: 'not_allowed' }],
          }),
      },
    });
    renderApp('/tv');
    const dialog = await openDialog('Zwei');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    await waitFor(() => expect(within(dialog).getByRole('alert')).toBeVisible());
    expect(posts(calls)).toHaveLength(2);
  });

  it('sends one order for a double click (H-6)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: { 'POST /live/recordings': () => created('Abendnachrichten') },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.dblClick(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(await screen.findByText('«Abendnachrichten» wird aufgenommen.')).toBeVisible();
    expect(posts(calls)).toHaveLength(1);
  });

  it('reports on the page an order that fails after «Abbrechen» (H-6)', async () => {
    let answer: (response: Response) => void = () => undefined;
    recordingsApi({
      channels,
      routes: {
        'POST /live/recordings': () =>
          new Promise<Response>((resolve) => {
            answer = resolve;
          }),
      },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Abbrechen' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    answer(problem(409, 'recording_storage_unavailable'));
    expect(
      await screen.findByText(
        'Der Aufnahmeordner ist gerade nicht verfügbar. Es kann nicht aufgenommen werden.',
      ),
    ).toBeVisible();
  });

  it('reads the storage anew when the quota refuses (H-8)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: { 'POST /live/recordings': () => problem(409, 'recording_quota_reached') },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    const before = calls.filter((call) => call.path === '/live/recordings/storage').length;
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    await waitFor(() =>
      expect(
        calls.filter((call) => call.path === '/live/recordings/storage').length,
      ).toBeGreaterThan(before),
    );
  });

  it('closes and says so before the lists are read anew (W-2)', async () => {
    let reads = 0;
    const { calls } = recordingsApi({
      channels,
      views: {
        running: () => {
          reads += 1;
          // The read after the order never answers in this test.
          return reads === 1 ? json(page([])) : new Promise<Response>(() => undefined);
        },
      },
      routes: { 'POST /live/recordings': () => created('Abendnachrichten') },
    });
    renderApp('/tv');
    const dialog = await openDialog('Eins');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(await screen.findByText('«Abendnachrichten» wird aufgenommen.')).toBeVisible();
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(() => expect(reads).toBe(2));
    expect(posts(calls)).toHaveLength(1);
  });
});
