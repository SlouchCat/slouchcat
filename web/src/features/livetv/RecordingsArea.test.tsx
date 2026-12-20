import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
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

  it('shows nothing of the recordings while the storage cannot be read', async () => {
    recordingsApi({ channels, storage: () => problem(500, 'internal') });
    renderApp('/tv');
    await screen.findAllByRole('link', { name: /^1Eins/ });
    await waitFor(() => expect(screen.queryByRole('button', { name: /aufnehmen/ })).toBeNull());
    expect(screen.queryByRole('complementary')).toBeNull();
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
    await within(aside).findByRole('article', { name: 'Tatort' });
    expect(
      within(aside)
        .getAllByRole('heading', { level: 3 })
        .map((h) => h.textContent),
    ).toEqual(['Läuft gerade2 aktiv', 'Geplant', 'Serienaufnahmen3', 'Zuletzt aufgenommen']);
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
    expect(within(own).getByRole('button', { name: 'Beenden' })).toBeVisible();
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
    const series = within(aside).getByRole('region', { name: 'Serienaufnahmen3' });
    const ruleRows = within(series).getAllByRole('listitem');
    expect(ruleRows).toHaveLength(2);
    expect(within(ruleRows[0]!).getByText('Aktiv')).toBeVisible();
    expect(
      within(ruleRows[0]!).getByText(/^Nächste Folge Morgen \d\d:\d\d · 3 Folgen vorhanden$/),
    ).toBeVisible();
    expect(within(ruleRows[1]!).getByText('Ruht')).toBeVisible();

    // Recent: three cards; without a poster the stand-in names line above, title, date and length.
    const recent = within(aside).getByRole('region', { name: 'Zuletzt aufgenommen' });
    const cards = within(recent).getAllByRole('article');
    expect(cards.map((card) => card.getAttribute('aria-label'))).toEqual([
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
        'Kontingent erreicht: Neue Aufnahmen warten, bis Platz frei ist.',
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
    expect(open).toHaveAttribute('href', '/tv/recordings?view=running');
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
    await userEvent.click(within(card).getByRole('button', { name: 'Beenden' }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' })).getByRole(
        'button',
        { name: 'Beenden' },
      ),
    );
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(calls.some((call) => call.path === '/live/recordings/r9/stop')).toBe(true);
  });
});
