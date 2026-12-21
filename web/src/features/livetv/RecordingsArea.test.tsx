import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { focusManager } from '@tanstack/react-query';
import { json, problem, renderApp, session } from '@/test/api';
import { at, channel, page, recording, recordingsApi, rule, storageOf } from '@/test/recordings';

// «Fernsehen» with recordings (concept 32, 14.2; `#web/fernsehen`, `#web/fernsehen-ohne-aufnahmen`,
// `#web/bereich-*`, `#web/speicher-fast-voll`, `#web/kontingent-erreicht`,
// `#web/ordner-nicht-verfuegbar`, `#web/tabfolge`): the area beside the list, the button after the
// star, the question before a recording stops. Without a recording folder the page stays as it was.

const channels = [
  channel(1, 'Eins', { now: { title: 'Abendnachrichten', start: at(-10), end: at(20) } }),
  channel(2, 'Zwei'),
];

const area = () => screen.findByRole('complementary', { name: 'Aufnahmen' });

describe('the recordings of «Fernsehen»', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('stays as it was without a recording folder: no area, no skip link, no button (18)', async () => {
    recordingsApi({ channels, storage: () => json(storageOf({ state: 'unset' })) });
    renderApp('/tv');
    await screen.findAllByRole('link', { name: /^1Eins/ });
    await waitFor(() => expect(screen.queryByRole('complementary')).toBeNull());
    expect(screen.queryByRole('link', { name: 'Zu den Aufnahmen' })).toBeNull();
    expect(screen.queryByRole('button', { name: /aufnehmen/ })).toBeNull();
    expect(screen.getAllByRole('button', { name: /Favorit/ })).toHaveLength(2);
  });

  // W-2 of the design review: a storage that cannot be read says so where the area stands, with
  // «Erneut versuchen»; no button «Aufnehmen» while it is unknown whether there is a folder.
  it('says where the area stands that the storage could not be read, and reads it again', async () => {
    let failing = true;
    recordingsApi({
      channels,
      storage: () => (failing ? problem(500, 'internal') : json(storageOf())),
    });
    renderApp('/tv');
    const aside = await area();
    expect(await within(aside).findByText('«Aufnahmen» liess sich nicht laden.')).toBeVisible();
    expect(within(aside).queryByRole('heading', { level: 3 })).toBeNull();
    expect(screen.queryByRole('button', { name: /aufnehmen/ })).toBeNull();
    expect(screen.queryByRole('link', { name: 'Zu den Aufnahmen' })).toBeNull();
    failing = false;
    await userEvent.click(within(aside).getByRole('button', { name: 'Erneut versuchen' }));
    expect(await screen.findByRole('button', { name: 'Eins aufnehmen' })).toBeVisible();
    expect(await within(await area()).findByRole('meter')).toBeVisible();
  });

  it('stays as it was when the server answers 404 for the storage', async () => {
    recordingsApi({ channels, storage: () => problem(404, 'not_found') });
    renderApp('/tv');
    await screen.findAllByRole('link', { name: /^1Eins/ });
    await waitFor(() => expect(screen.queryByRole('complementary')).toBeNull());
    expect(screen.queryByRole('button', { name: /aufnehmen/ })).toBeNull();
  });

  it('keeps the focused line when the storage answers after the channels', async () => {
    let answer: (response: Response) => void = () => undefined;
    const late = new Promise<Response>((resolve) => {
      answer = resolve;
    });
    recordingsApi({ channels, storage: () => late });
    renderApp('/tv');
    const line = (await screen.findAllByRole('link', { name: /^1Eins/ }))[0]!;
    line.focus();
    expect(line).toHaveFocus();
    answer(json(storageOf()));
    await area();
    expect(screen.getByRole('button', { name: 'Eins aufnehmen' })).toBeVisible();
    expect(line).toBeInTheDocument();
    expect(line).toHaveFocus();
  });

  it('keeps the focused line when the folder goes and comes back', async () => {
    let state: 'ok' | 'unset' = 'ok';
    recordingsApi({ channels, storage: () => json(storageOf({ state })) });
    const { queryClient } = renderApp('/tv');
    await area();
    const line = screen.getAllByRole('link', { name: /^1Eins/ })[0]!;
    line.focus();
    state = 'unset';
    await queryClient.invalidateQueries({ queryKey: ['live', 'recordingStorage'] });
    await waitFor(() => expect(screen.queryByRole('complementary')).toBeNull());
    expect(line).toBeInTheDocument();
    expect(line).toHaveFocus();
    state = 'ok';
    await queryClient.invalidateQueries({ queryKey: ['live', 'recordingStorage'] });
    await area();
    expect(line).toBeInTheDocument();
    expect(line).toHaveFocus();
  });

  it('puts the area after the list with its blocks in order, the skip link before the list', async () => {
    recordingsApi({
      channels,
      views: {
        running: () =>
          json(
            page([
              recording('r1', {
                state: 'recording',
                kind: 'instant',
                programme: { title: 'Abendnachrichten', start: at(-10), end: at(20) },
                start: at(-10),
                end: at(20),
                windowStart: at(-10),
                windowEnd: at(25),
                startedAt: at(-6),
                createdByProfile: 'Andrea',
              }),
              recording('r2', {
                state: 'recording',
                channelName: 'Zwei',
                programme: { title: 'Sportschau', start: at(-30), end: at(30) },
                canEdit: false,
              }),
            ]),
          ),
        upcoming: () =>
          json(
            page([
              recording('p1', {
                state: 'planned',
                programme: { title: 'Spätfilm', start: at(60), end: at(150) },
                start: at(60),
                windowStart: at(55),
              }),
              recording('p2', {
                state: 'planned',
                programme: { title: 'Morgenmagazin', start: at(600), end: at(660) },
                start: at(600),
                windowStart: at(595),
              }),
              recording('w1', {
                state: 'waiting',
                waitReason: 'no_slot',
                kind: 'series',
                programme: { title: 'Quiz am Abend', start: at(-5), end: at(40) },
                start: at(-5),
                windowStart: at(-10),
              }),
            ]),
          ),
        library: () =>
          json(
            page([
              recording('l1', {
                programme: {
                  title: 'Tatort',
                  subtitle: 'Kriminalfilm',
                  start: at(-300),
                  end: at(-210),
                },
              }),
              recording('l2', {
                state: 'incomplete',
                reason: 'gap',
                programme: { title: 'Bergdoktor', start: at(-500), end: at(-450) },
                episodes: 3,
                seriesKey: 's1',
              }),
              recording('l3', { programme: { title: 'Wetter', start: at(-600), end: at(-590) } }),
              recording('l4', { programme: { title: 'Vierter', start: at(-700), end: at(-690) } }),
            ]),
          ),
      },
      rules: () =>
        json({
          items: [
            rule('s1', 'Bergdoktor', {
              recordings: 3,
              next: { id: 'n1', start: at(1440), state: 'planned' },
            }),
            rule('s2', 'Wilder', { resting: true }),
            rule('s3', 'Dritte Regel'),
          ],
        }),
    });
    renderApp('/tv');
    const aside = await area();
    // After the list in the document (14.2): Tab through the lines never passes the area.
    const list = screen.getAllByRole('link', { name: /^1Eins/ })[0]!;
    expect(list.compareDocumentPosition(aside) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const skip = screen.getByRole('link', { name: 'Zu den Aufnahmen' });
    expect(skip).toHaveAttribute('href', '#tv-recordings');
    expect(skip.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(within(aside).getByRole('link', { name: 'Alle Aufnahmen' })).toHaveAttribute(
      'href',
      '/tv/recordings',
    );

    // The blocks in the order of 14.2.
    await within(aside).findByRole('link', { name: /^Tatort, / });
    expect(
      within(aside)
        .getAllByRole('heading', { level: 3 })
        .map((h) => h.textContent),
    ).toEqual(['Läuft gerade', 'Geplant', 'Serienaufnahmen', 'Zuletzt aufgenommen']);
    // The accessible names too: the count beside a heading is not part of it (H-1, measured again).
    const names = ['Läuft gerade', 'Geplant', 'Serienaufnahmen', 'Zuletzt aufgenommen'];
    within(aside)
      .getAllByRole('heading', { level: 3 })
      .forEach((heading, index) => expect(heading).toHaveAccessibleName(names[index]));
    expect(within(aside).getByText('2 aktiv')).toBeVisible();
    expect(within(aside).getByRole('link', { name: 'Alle anzeigen: Geplant' })).toHaveAttribute(
      'href',
      '/tv/recordings?view=upcoming',
    );

    // Storage: used of quota in GB of 2^30 bytes, free, «Alle Profile».
    expect(within(aside).getByRole('meter', { name: 'Speicher des Kontos' })).toHaveAttribute(
      'aria-valuetext',
      expect.stringMatching(/^41[.,]3\sGB von 50\sGB belegt$/),
    );
    expect(within(aside).getByText(/8[.,]7 GB frei · Alle Profile/)).toBeVisible();

    // Running: «Beenden» only with canEdit; «Erstellt von»; a late start says so.
    const own = within(aside).getByRole('article', { name: 'Abendnachrichten' });
    expect(within(own).getByRole('button', { name: 'Beenden: Abendnachrichten' })).toBeVisible();
    expect(within(own).getByText('Erstellt von Andrea')).toBeVisible();
    expect(within(own).getByText('Begann 4 Min. zu spät. Der Anfang fehlt.')).toBeVisible();
    const other = within(aside).getByRole('article', { name: 'Sportschau' });
    expect(within(other).queryByRole('button')).toBeNull();

    // Planned: the waiting one first with «Wartend» and its reason, two rows at most.
    const planned = within(aside).getByRole('region', { name: 'Geplant' });
    const rows = within(planned).getAllByRole('listitem');
    expect(rows).toHaveLength(2);
    expect(within(rows[0]!).getByText('Quiz am Abend')).toBeVisible();
    expect(within(rows[0]!).getByText('Wartend')).toBeVisible();
    expect(
      within(rows[0]!).getByText('Wartet auf einen freien Platz beim Anbieter.'),
    ).toBeVisible();
    expect(within(rows[1]!).getByText('Spätfilm')).toBeVisible();

    // Series: two rules at most, with their state word.
    const series = within(aside).getByRole('region', { name: 'Serienaufnahmen' });
    const ruleRows = within(series).getAllByRole('listitem');
    expect(ruleRows).toHaveLength(2);
    expect(within(ruleRows[0]!).getByText('Aktiv')).toBeVisible();
    expect(
      within(ruleRows[0]!).getByText(/^Nächste Folge Morgen \d\d:\d\d · 3 Folgen vorhanden$/),
    ).toBeVisible();
    expect(within(ruleRows[1]!).getByText('Ruht')).toBeVisible();

    // Recent: three cards; without a poster the stand-in names line above, title, date and length.
    const recent = within(aside).getByRole('region', { name: 'Zuletzt aufgenommen' });
    // Each card is one link (B5): its name starts with the title, then state and more.
    const cards = within(within(recent).getByRole('list')).getAllByRole('link');
    expect(cards.map((card) => card.getAttribute('aria-label')?.split(', ')[0])).toEqual([
      'Tatort',
      'Bergdoktor',
      'Wetter',
    ]);
    expect(within(cards[0]!).getByText('Kriminalfilm')).toBeInTheDocument();
    expect(within(cards[0]!).getByText('Abgeschlossen')).toBeVisible();
    expect(within(cards[1]!).getByText('Unvollständig')).toBeVisible();
    expect(within(cards[1]!).getByText('3 Folgen')).toBeVisible();
    expect(within(cards[1]!).getByText('Der Empfang war unterbrochen.')).toBeVisible();
  });

  it('says in a sentence that a block is empty', async () => {
    recordingsApi({ channels });
    renderApp('/tv');
    const aside = await area();
    expect(await within(aside).findByText('Keine laufenden Aufnahmen')).toBeVisible();
    expect(within(aside).getByText('Keine geplanten Aufnahmen')).toBeVisible();
    expect(within(aside).getByText('Keine Serienregeln')).toBeVisible();
    expect(within(aside).getByText('Noch keine fertigen Aufnahmen')).toBeVisible();
  });

  it('reports a block that failed in that block, and «Erneut versuchen» reads it again', async () => {
    let failing = true;
    recordingsApi({
      channels,
      views: {
        upcoming: () =>
          failing
            ? problem(500, 'internal')
            : json(
                page([
                  recording('p1', {
                    state: 'planned',
                    programme: { title: 'Spätfilm', start: at(60), end: at(90) },
                  }),
                ]),
              ),
      },
    });
    renderApp('/tv');
    const aside = await area();
    const planned = within(aside).getByRole('region', { name: 'Geplant' });
    const alert = await within(planned).findByText('«Geplant» liess sich nicht laden.');
    expect(alert).toBeVisible();
    // The other blocks and the list stand.
    expect(await within(aside).findByText('Keine laufenden Aufnahmen')).toBeVisible();
    expect(screen.getAllByRole('link', { name: /^1Eins/ })[0]).toBeVisible();
    failing = false;
    await userEvent.click(within(planned).getByRole('button', { name: 'Erneut versuchen' }));
    expect(await within(planned).findByText('Spätfilm')).toBeVisible();
  });

  it('warns at 90 % and at a reached quota, and says when the folder is not available', async () => {
    recordingsApi({ channels, storage: () => json(storageOf({ level: 'near' })) });
    const first = renderApp('/tv');
    expect(await within(await area()).findByText('Speicher fast voll')).toBeVisible();
    first.unmount();

    recordingsApi({
      channels,
      storage: () => json(storageOf({ level: 'reached', availableBytes: 0 })),
    });
    const second = renderApp('/tv');
    expect(
      await within(await area()).findByText(
        'Kontingent erreicht: Neue Aufnahmen beginnen erst wieder, wenn Platz frei ist.',
      ),
    ).toBeVisible();
    second.unmount();

    recordingsApi({ channels, storage: () => json(storageOf({ state: 'unavailable' })) });
    renderApp('/tv');
    const aside = await area();
    expect(await within(aside).findByText('Aufnahmeordner nicht verfügbar')).toBeVisible();
    expect(within(aside).queryByRole('meter')).toBeNull();
  });

  it('puts «Aufnehmen» after the star without a Tab stop of its own (E-M4, W6)', async () => {
    recordingsApi({ channels });
    renderApp('/tv');
    const record = await screen.findByRole('button', { name: 'Eins aufnehmen' });
    expect(record).toHaveAttribute('tabindex', '-1');
    const star = screen.getByRole('button', { name: /Eins.*Favorit|Favorit.*Eins/ });
    expect(star.compareDocumentPosition(record) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Zwei aufnehmen' })).toBeVisible();
  });

  it('says in the line that the channel is recorded, and offers to stop or to open it', async () => {
    const recorded = [
      channel(1, 'Eins', {
        now: {
          title: 'Abendnachrichten',
          start: at(-10),
          end: at(20),
          recording: { id: 'r1', state: 'recording', canEdit: true },
        },
      }),
      channel(2, 'Zwei', {
        now: {
          title: 'Sportschau',
          start: at(-10),
          end: at(20),
          recording: { id: 'r2', state: 'recording', canEdit: false },
        },
      }),
    ];
    recordingsApi({ channels: recorded });
    renderApp('/tv');
    const stop = await screen.findByRole('button', { name: 'Aufnahme beenden: Eins' });
    expect(stop).toHaveAttribute('tabindex', '-1');
    const line = screen.getAllByRole('link', { name: /^1Eins/ })[0]!;
    expect(within(line).getByText('Aufnahme läuft')).toBeVisible();
    const open = screen.getByRole('link', { name: 'Aufnahme öffnen: Zwei' });
    expect(open).toHaveAttribute('href', '/tv/recordings/r2');
    expect(open).toHaveAttribute('tabindex', '-1');
  });

  it('asks before it stops a recording, then says it stopped (14.4)', async () => {
    const recorded = [
      channel(1, 'Eins', {
        now: {
          title: 'Abendnachrichten',
          start: at(-10),
          end: at(20),
          recording: { id: 'r1', state: 'recording', canEdit: true },
        },
      }),
    ];
    const { calls } = recordingsApi({
      channels: recorded,
      routes: { 'POST /live/recordings/r1/stop': () => new Response(null, { status: 204 }) },
    });
    renderApp('/tv');
    await userEvent.click(await screen.findByRole('button', { name: 'Aufnahme beenden: Eins' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    expect(
      within(dialog).getByText(
        '«Abendnachrichten»: Was bisher aufgezeichnet ist, bleibt als «Abgebrochen» abspielbar.',
      ),
    ).toBeVisible();
    expect(within(dialog).getByRole('button', { name: 'Abbrechen' })).toHaveFocus();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Beenden' }));
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST').map((call) => call.path)).toEqual([
      '/live/recordings/r1/stop',
    ]);
  });

  it('stops a running recording from its card in the area', async () => {
    const { calls } = recordingsApi({
      channels,
      views: {
        running: () =>
          json(
            page([
              recording('r9', {
                state: 'recording',
                programme: { title: 'Doku', start: at(-5), end: at(50) },
              }),
            ]),
          ),
      },
      routes: { 'POST /live/recordings/r9/stop': () => new Response(null, { status: 204 }) },
    });
    renderApp('/tv');
    const card = await within(await area()).findByRole('article', { name: 'Doku' });
    await userEvent.click(within(card).getByRole('button', { name: 'Beenden: Doku' }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' })).getByRole(
        'button',
        { name: 'Beenden' },
      ),
    );
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(calls.some((call) => call.path === '/live/recordings/r9/stop')).toBe(true);
  });

  it('puts «Von Beginn ansehen» first on a running card, also without the right to stop (B7)', async () => {
    recordingsApi({
      channels,
      views: {
        running: () =>
          json(
            page([
              recording('r9', {
                state: 'recording',
                canEdit: false,
                programme: { title: 'Doku', start: at(-5), end: at(50) },
              }),
            ]),
          ),
      },
    });
    renderApp('/tv');
    const card = await within(await area()).findByRole('article', { name: 'Doku' });
    expect(within(card).getByRole('link', { name: 'Von Beginn ansehen: Doku' })).toHaveAttribute(
      'href',
      '/tv/recordings/r9/play?at=0',
    );
    expect(within(card).queryByRole('button', { name: 'Beenden: Doku' })).toBeNull();
  });

  it('calls the button of a waiting recording «Aufnahme absagen» (H-1)', async () => {
    recordingsApi({
      channels: [
        channel(1, 'Eins', {
          now: {
            title: 'Abendnachrichten',
            start: at(-10),
            end: at(20),
            recording: { id: 'w1', state: 'waiting', canEdit: true },
          },
        }),
      ],
    });
    renderApp('/tv');
    expect(await screen.findByRole('button', { name: 'Aufnahme absagen: Eins' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Aufnahme beenden: Eins' })).toBeNull();
  });

  it('keeps what a block shows when reading it anew fails (H-2)', async () => {
    let failing = false;
    recordingsApi({
      channels,
      views: {
        upcoming: () =>
          failing
            ? problem(500, 'internal')
            : json(
                page([
                  recording('p1', {
                    state: 'planned',
                    programme: { title: 'Spätfilm', start: at(60), end: at(90) },
                    windowStart: at(55),
                  }),
                ]),
              ),
      },
    });
    const { queryClient } = renderApp('/tv');
    const planned = within(await area()).getByRole('region', { name: 'Geplant' });
    expect(await within(planned).findByText('Spätfilm')).toBeVisible();
    failing = true;
    await queryClient.invalidateQueries({ queryKey: ['live', 'recordings', 'upcoming'] });
    await waitFor(() =>
      expect(queryClient.getQueryState(['live', 'recordings', 'upcoming', {}])?.status).toBe(
        'error',
      ),
    );
    expect(within(planned).getByText('Spätfilm')).toBeVisible();
    expect(within(planned).queryByText('«Geplant» liess sich nicht laden.')).toBeNull();
  });

  it('says the result in a live region that was there before (H-3)', async () => {
    recordingsApi({
      channels: [
        channel(1, 'Eins', {
          now: {
            title: 'Abendnachrichten',
            start: at(-10),
            end: at(20),
            recording: { id: 'r1', state: 'recording', canEdit: true },
          },
        }),
      ],
      routes: { 'POST /live/recordings/r1/stop': () => new Response(null, { status: 204 }) },
    });
    const { container } = renderApp('/tv');
    await area();
    const region = container.querySelector('main [aria-live="polite"]');
    expect(region).not.toBeNull();
    expect(region).toBeEmptyDOMElement();
    await userEvent.click(screen.getByRole('button', { name: 'Aufnahme beenden: Eins' }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Beenden' }),
    );
    await waitFor(() => expect(region).toHaveTextContent('Aufnahme beendet.'));
    expect(container.querySelector('main [aria-live="polite"]')).toBe(region);
  });

  // H-neu-1: a failure is announced at once, in a second region that is always there.
  it('says a failed stop in an assertive region, a success in the polite one (H-neu-1)', async () => {
    recordingsApi({
      channels: [
        channel(1, 'Eins', {
          now: {
            title: 'Abendnachrichten',
            start: at(-10),
            end: at(20),
            recording: { id: 'r1', state: 'recording', canEdit: true },
          },
        }),
      ],
      routes: { 'POST /live/recordings/r1/stop': () => problem(500, 'internal') },
    });
    const { container } = renderApp('/tv');
    await area();
    const polite = container.querySelector('main [aria-live="polite"]');
    const assertive = container.querySelector('main [aria-live="assertive"]');
    expect(assertive).not.toBeNull();
    expect(assertive).toBeEmptyDOMElement();
    await userEvent.click(screen.getByRole('button', { name: 'Aufnahme beenden: Eins' }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Beenden' }),
    );
    await waitFor(() => expect(assertive).not.toBeEmptyDOMElement());
    expect(polite).toBeEmptyDOMElement();
    expect(container.querySelector('main [aria-live="assertive"]')).toBe(assertive);
  });

  it('waits on «Beenden» while its stop is on its way: one call (H-7)', async () => {
    let finish: (response: Response) => void = () => undefined;
    const { calls } = recordingsApi({
      channels,
      views: {
        running: () =>
          json(
            page([
              recording('r9', {
                state: 'recording',
                programme: { title: 'Doku', start: at(-5), end: at(50) },
              }),
            ]),
          ),
      },
      routes: {
        'POST /live/recordings/r9/stop': () =>
          new Promise<Response>((resolve) => {
            finish = resolve;
          }),
      },
    });
    renderApp('/tv');
    const card = await within(await area()).findByRole('article', { name: 'Doku' });
    const button = within(card).getByRole('button', { name: 'Beenden: Doku' });
    await userEvent.click(button);
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Beenden' }),
    );
    // It ignores a press while the stop is on its way but keeps the focus (N-1: `aria-disabled`).
    await waitFor(() => expect(button).toHaveAttribute('aria-disabled', 'true'));
    await userEvent.click(button);
    expect(screen.queryByRole('alertdialog')).toBeNull();
    finish(new Response(null, { status: 204 }));
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(calls.filter((call) => call.path === '/live/recordings/r9/stop')).toHaveLength(1);
  });

  // N-1 of the second review: the question gives the focus back to the line's button; the button
  // must not drop it to the body while the stop is on its way. Still one call.
  it('keeps the focus on the button of the line after the question is confirmed by keyboard (N-1)', async () => {
    let finish: (response: Response) => void = () => undefined;
    const { calls } = recordingsApi({
      channels: [
        channel(1, 'Eins', {
          now: {
            title: 'Abendnachrichten',
            start: at(-10),
            end: at(20),
            recording: { id: 'r1', state: 'recording', canEdit: true },
          },
        }),
      ],
      routes: {
        'POST /live/recordings/r1/stop': () =>
          new Promise<Response>((resolve) => {
            finish = resolve;
          }),
      },
    });
    renderApp('/tv');
    const button = await screen.findByRole('button', { name: 'Aufnahme beenden: Eins' });
    button.focus();
    await userEvent.keyboard('{Enter}');
    const dialog = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    expect(within(dialog).getByRole('button', { name: 'Abbrechen' })).toHaveFocus();
    await userEvent.tab();
    expect(within(dialog).getByRole('button', { name: 'Beenden' })).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    await waitFor(() => expect(button).toHaveFocus());
    expect(button).toHaveAttribute('aria-disabled', 'true');
    await userEvent.keyboard('{Enter}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    finish(new Response(null, { status: 204 }));
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(calls.filter((call) => call.path === '/live/recordings/r1/stop')).toHaveLength(1);
  });

  it('does not ask for the storage without the TV right (H-9)', async () => {
    const { calls } = recordingsApi({
      channels,
      routes: {
        'GET /auth/session': () => json({ ...session, liveTv: false }),
        'GET /live/channels': () => problem(404, 'not_found'),
      },
    });
    renderApp('/tv');
    expect(await screen.findByText(/Fernsehen/, { selector: 'h1' })).toBeVisible();
    await waitFor(() => expect(calls.some((call) => call.path === '/live/channels')).toBe(true));
    expect(calls.some((call) => call.path === '/live/recordings/storage')).toBe(false);
  });

  it('reads the area anew at the next end of a window, not before, and on return to the window (H-5)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true, toFake: ['setTimeout', 'clearTimeout', 'Date'] });
    try {
      let reads = 0;
      recordingsApi({
        channels,
        views: {
          running: () => {
            reads += 1;
            return json(
              page(
                reads === 1
                  ? [
                      recording('r1', {
                        state: 'recording',
                        programme: { title: 'Doku', start: at(-5), end: at(3) },
                        windowStart: at(-5),
                        windowEnd: at(3),
                      }),
                    ]
                  : [],
              ),
            );
          },
        },
      });
      renderApp('/tv');
      await within(await area()).findByRole('article', { name: 'Doku' });
      expect(reads).toBe(1);
      await vi.advanceTimersByTimeAsync(2 * 60_000);
      expect(reads).toBe(1);
      await vi.advanceTimersByTimeAsync(70_000);
      await waitFor(() => expect(reads).toBe(2));
      expect(await within(await area()).findByText('Keine laufenden Aufnahmen')).toBeVisible();
      // No boundary known any more: no timer, no polling.
      await vi.advanceTimersByTimeAsync(60 * 60_000);
      expect(reads).toBe(2);
      // Back to the window: read anew once.
      focusManager.setFocused(false);
      focusManager.setFocused(true);
      await waitFor(() => expect(reads).toBe(3));
    } finally {
      focusManager.setFocused(undefined);
      vi.useRealTimers();
    }
  });

  // W-5 of the design review (E-M8): without a logo, or when it fails to load, a neutral mark;
  // never an empty place. H-4: below a stand-in only reasons and hints. H-5: no legend.
  it('shows a neutral mark where a channel has no logo, and the stand-in only once', async () => {
    const withLogo = [channel(1, 'Eins', { logoVersion: 'v1' }), channel(2, 'Zwei')];
    recordingsApi({
      channels: withLogo,
      views: {
        upcoming: () =>
          json(
            page([
              recording('p2', {
                state: 'planned',
                channelId: 2,
                channelName: 'Zwei',
                programme: { title: 'Spätfilm', start: at(60), end: at(90) },
                start: at(60),
                windowStart: at(55),
              }),
            ]),
          ),
        library: () =>
          json(
            page([
              recording('l2', {
                channelId: 2,
                channelName: 'Zwei',
                programme: { title: 'Krimi', start: at(-300), end: at(-210) },
              }),
            ]),
          ),
      },
      rules: () => json({ items: [rule('s1', 'Bergdoktor', { channelId: 1 })] }),
    });
    renderApp('/tv');
    const aside = await area();
    const planned = within(aside).getByRole('region', { name: 'Geplant' });
    const row = (await within(planned).findAllByRole('listitem'))[0]!;
    expect(row.querySelector('img')).toBeNull();
    expect(row.querySelector('svg')).not.toBeNull();

    // The rule's channel has a logo; when it fails to load, the mark takes its place.
    const series = within(aside).getByRole('region', { name: 'Serienaufnahmen' });
    const ruleRow = (await within(series).findAllByRole('listitem'))[0]!;
    const logo = ruleRow.querySelector('img');
    expect(logo).not.toBeNull();
    fireEvent.error(logo!);
    await waitFor(() => expect(ruleRow.querySelector('img')).toBeNull());
    expect(ruleRow.querySelector('svg')).not.toBeNull();

    // The stand-in: the mark with the channel's name; title and date not again below it.
    const card = await within(aside).findByRole('link', { name: /^Krimi, / });
    expect(within(card).getAllByText('Zwei').length).toBeGreaterThan(0);
    expect(within(card).getAllByText('Krimi')).toHaveLength(1);

    // H-5: the figure stands beside the bar; no legend repeats it.
    expect(within(aside).queryByText(/^Belegt:/)).toBeNull();
  });
});
