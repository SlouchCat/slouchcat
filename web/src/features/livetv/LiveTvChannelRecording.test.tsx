import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
import { at, channel, recordingsApi, storageOf } from '@/test/recordings';
import type { LiveProgramme } from './programme';

// Recording from the live player (concept 32, 14.5; package 6 step B7; `#web/player-live-aufnahme`):
// with a recording folder the frame has «Aufnehmen» after the guide, `r` opens «Aufnahme
// programmieren», a programme that records shows «● Aufnahme» beside «LIVE» and the button ends it
// (with `canEdit`) or opens it. The guide over the picture gets the choice at a cell as on
// «Fernsehen» (E-M1); Escape closes only the choice. Without a folder nothing changes (E-M9).

const news: LiveProgramme = { title: 'Abendnachrichten', start: at(-10), end: at(20) };

function setup(
  now: LiveProgramme = news,
  {
    folder = true,
    routes = {},
  }: { folder?: boolean; routes?: Record<string, () => Response> } = {},
) {
  return recordingsApi({
    channels: [channel(7, 'Sieben', { now }), channel(8, 'Acht')],
    storage: () => json(storageOf(folder ? {} : { state: 'unset' })),
    routes: {
      'GET /live/guide': () =>
        json({
          channels: [
            { id: 7, programmes: [now] },
            { id: 8, programmes: [] },
          ],
        }),
      ...routes,
    },
  });
}

/** The frame names the channel: it is there. */
const frame = () => screen.findByRole('heading', { level: 1, name: /Sieben/ });

describe('recording from the live player', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('stays as it was without a recording folder: no button, `r` does nothing (E-M9)', async () => {
    setup(news, { folder: false });
    renderApp('/tv/7');
    await frame();
    expect(screen.queryByRole('button', { name: 'Aufnehmen' })).toBeNull();
    await userEvent.keyboard('r');
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('offers «Aufnehmen» after the guide; it and `r` open «Aufnahme programmieren»', async () => {
    setup();
    renderApp('/tv/7');
    await frame();
    const record = await screen.findByRole('button', { name: 'Aufnehmen' });
    const guide = screen.getByRole('button', { name: 'Programmführer' });
    // After the guide in the document (and so in the row of buttons).
    expect(guide.compareDocumentPosition(record) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await userEvent.click(record);
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(/Abendnachrichten/)).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    // The player is still there: Escape closed only the dialog.
    expect(screen.getByRole('heading', { level: 1, name: /Sieben/ })).toBeVisible();

    document.body.focus();
    await userEvent.keyboard('r');
    expect(await screen.findByRole('dialog')).toBeVisible();
  });

  it('leaves Ctrl+R and Cmd+R to the browser', async () => {
    setup();
    renderApp('/tv/7');
    await screen.findByRole('button', { name: 'Aufnehmen' });
    document.body.focus();
    await userEvent.keyboard('{Control>}r{/Control}');
    await userEvent.keyboard('{Meta>}r{/Meta}');
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('shows «● Aufnahme» while the programme records and ends it after the question', async () => {
    const { calls } = setup(
      { ...news, recording: { id: 'r1', state: 'recording', canEdit: true } },
      { routes: { 'POST /live/recordings/r1/stop': () => new Response(null, { status: 204 }) } },
    );
    renderApp('/tv/7');
    const heading = await frame();
    // Beside the heading, not in it (H-6): the heading names the channel only.
    const mark = await screen.findByText('Aufnahme', { selector: 'span' });
    expect(mark).toBeVisible();
    expect(heading.contains(mark)).toBe(false);
    expect(heading.parentElement?.contains(mark)).toBe(true);
    // `r` says that it records already.
    document.body.focus();
    await userEvent.keyboard('r');
    expect(await screen.findByText('Diese Sendung wird schon aufgenommen.')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Aufnahme beenden' }));
    const ask = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await userEvent.click(within(ask).getByRole('button', { name: 'Beenden' }));
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(calls.some((call) => call.path === '/live/recordings/r1/stop')).toBe(true);
  });

  it('leaves the answer of a stop on its way with the channel it was given on (hint 18)', async () => {
    let answer: (() => void) | undefined;
    setup(
      { ...news, recording: { id: 'r1', state: 'recording', canEdit: true } },
      {
        routes: {
          'POST /live/recordings/r1/stop': (() =>
            new Promise<Response>((resolve) => {
              answer = () => resolve(new Response(null, { status: 204 }));
            })) as unknown as () => Response,
        },
      },
    );
    renderApp('/tv/7');
    await frame();
    await userEvent.click(await screen.findByRole('button', { name: 'Aufnahme beenden' }));
    const ask = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await userEvent.click(within(ask).getByRole('button', { name: 'Beenden' }));
    await waitFor(() => expect(answer).toBeDefined());
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    // Another channel while the stop is on its way: its answer is not said on this one.
    act(() => document.body.focus());
    await userEvent.keyboard('{ArrowDown}');
    await screen.findByRole('heading', { level: 1, name: /Acht/ });
    await act(async () => {
      answer?.();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(screen.queryByText('Aufnahme beendet.')).toBeNull();
  });

  it('keeps the refusal for the quota with its way to «Aufnahmen», said at once (W-6)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      setup(news, {
        routes: { 'POST /live/recordings': () => problem(409, 'recording_quota_reached') },
      });
      renderApp('/tv/7');
      await frame();
      await userEvent.click(await screen.findByRole('button', { name: 'Aufnehmen' }));
      const dialog = await screen.findByRole('dialog');
      await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
      const message = await screen.findByText(
        'Das Aufnahmekontingent des Kontos ist erreicht. Aufgenommen wird erst wieder, wenn Platz frei ist.',
      );
      expect(message.closest('[aria-live]')).toHaveAttribute('aria-live', 'assertive');
      // No announcement is left that names the closed dialog's button (axe `role-img-alt`, W-7).
      const orphans = [...document.querySelectorAll('[role="img"][aria-labelledby]')].filter(
        (node) => !document.getElementById(node.getAttribute('aria-labelledby') ?? ''),
      );
      expect(orphans).toEqual([]);
      // No timer takes the way away: 20 s later it is still there.
      await act(() => vi.advanceTimersByTimeAsync(20_000));
      expect(screen.getByRole('link', { name: 'Aufnahmen' })).toBeVisible();
    } finally {
      vi.useRealTimers();
    }
  });

  const QUOTA =
    'Das Aufnahmekontingent des Kontos ist erreicht. Aufgenommen wird erst wieder, wenn Platz frei ist.';

  /** «Aufnehmen» of the frame, refused for the quota: the message with its way. */
  async function refuseForQuota() {
    await userEvent.click(await screen.findByRole('button', { name: 'Aufnehmen' }));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    await screen.findByText(QUOTA);
    // The page's keys come back once the dialog is gone.
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  }

  it('shows the message with its way over the guide, once, and leaves the focus on the cell (N-3)', async () => {
    setup(news, {
      routes: { 'POST /live/recordings': () => problem(409, 'recording_quota_reached') },
    });
    renderApp('/tv/7');
    await frame();
    await userEvent.click(await screen.findByRole('button', { name: 'Programmführer' }));
    const guide = await screen.findByRole('region', { name: 'Programmführer' });
    const cell = await within(guide).findByRole('gridcell', { name: /Abendnachrichten/ });
    act(() => cell.focus());
    await userEvent.keyboard('r');
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    // One message, said once, seen over the guide with the way to make room.
    const message = await screen.findByText(QUOTA);
    expect(message.closest('[aria-live]')).toHaveAttribute('aria-live', 'assertive');
    expect(message.closest('[data-covered]')).toBeNull();
    expect(screen.getByRole('link', { name: 'Aufnahmen' })).toBeVisible();
    await waitFor(() => expect(cell).toHaveFocus());
  });

  describe('a message with a way over the guide lasts until the next action (W-6)', () => {
    /** The guide over the picture with two groups and two days; `r` at the news was refused. */
    async function refusedInGuide() {
      const later: LiveProgramme = { title: 'Spätfilm', start: at(20), end: at(90) };
      setup(news, {
        routes: {
          'GET /live/channels': () =>
            json({
              channels: [
                channel(7, 'Sieben', { now: news, groupIds: [1] }),
                channel(8, 'Acht', { groupIds: [2] }),
              ],
              groups: [
                { id: 1, name: 'Eins' },
                { id: 2, name: 'Zwei' },
              ],
            }),
          'GET /live/guide': () =>
            json({
              dataUntil: at(3 * 24 * 60),
              channels: [
                { id: 7, programmes: [news, later] },
                { id: 8, programmes: [] },
              ],
            }),
          'POST /live/recordings': () => problem(409, 'recording_quota_reached'),
        },
      });
      const app = renderApp('/tv/7');
      await frame();
      await userEvent.click(await screen.findByRole('button', { name: 'Programmführer' }));
      const guide = await screen.findByRole('region', { name: 'Programmführer' });
      const cell = await within(guide).findByRole('gridcell', { name: /Abendnachrichten/ });
      await waitFor(() => expect(cell).toHaveFocus());
      await userEvent.keyboard('r');
      const dialog = await screen.findByRole('dialog');
      await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
      await screen.findByText(QUOTA);
      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
      await waitFor(() => expect(cell).toHaveFocus());
      return { ...app, guide, cell };
    }
    const gone = () => waitFor(() => expect(screen.queryByText(QUOTA)).toBeNull());

    it('stays while the focus goes to the way, at the edge of the grid and with new data', async () => {
      const { queryClient } = await refusedInGuide();
      // ↑ in the first row and ← at the first programme reach no other cell.
      await userEvent.keyboard('{ArrowUp}{ArrowLeft}');
      const way = screen.getByRole('link', { name: 'Aufnahmen' });
      for (let i = 0; i < 6 && document.activeElement !== way; i += 1) {
        await userEvent.tab({ shift: true });
      }
      expect(way).toHaveFocus();
      await act(() => queryClient.refetchQueries({ queryKey: ['live'] }));
      expect(screen.getByText(QUOTA)).toBeVisible();
      expect(way).toHaveFocus();
    });

    it.each(['{ArrowRight}', '{ArrowDown}', '{PageDown}', '{End}', '8'])(
      'goes with a key to another cell: %s',
      async (key) => {
        await refusedInGuide();
        await userEvent.keyboard(key);
        await gone();
      },
    );

    it('goes with a click on a cell', async () => {
      const { guide } = await refusedInGuide();
      await userEvent.click(within(guide).getByRole('gridcell', { name: /Spätfilm/ }));
      await gone();
    });

    it.each(['Morgen', 'Zwei'])('goes with another day or group: %s', async (name) => {
      const { guide } = await refusedInGuide();
      await userEvent.click(within(guide).getByRole('button', { name }));
      await gone();
    });

    it.each(['Escape', 'button'])('goes when the guide closes: %s', async (how) => {
      const { guide } = await refusedInGuide();
      if (how === 'Escape') await userEvent.keyboard('{Escape}');
      else {
        await userEvent.click(
          within(guide).getByRole('button', { name: 'Programmführer schliessen' }),
        );
      }
      await waitFor(() => expect(guide).not.toBeInTheDocument());
      await gone();
    });
  });

  it('keeps a message without a way through a move in the guide and its closing (W-6)', async () => {
    setup({ ...news, recording: { id: 'r1', state: 'recording', canEdit: true } });
    renderApp('/tv/7');
    await frame();
    await userEvent.click(await screen.findByRole('button', { name: 'Programmführer' }));
    const guide = await screen.findByRole('region', { name: 'Programmführer' });
    const cell = await within(guide).findByRole('gridcell', { name: /Abendnachrichten/ });
    await waitFor(() => expect(cell).toHaveFocus());
    await userEvent.keyboard('r');
    expect(await screen.findByText('Diese Sendung wird schon aufgenommen.')).toBeVisible();
    await userEvent.keyboard('{ArrowDown}');
    await waitFor(() => expect(cell).not.toHaveFocus());
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(guide).not.toBeInTheDocument());
    expect(screen.getByText('Diese Sendung wird schon aufgenommen.')).toBeInTheDocument();
  });

  it('hides the message with the controls and drops it with a change of channel (N-3)', async () => {
    setup(news, {
      routes: { 'POST /live/recordings': () => problem(409, 'recording_quota_reached') },
    });
    const { container } = renderApp('/tv/7');
    await frame();
    await refuseForQuota();
    // The dialog gave the focus back to «Aufnehmen» (a focus in the frame shows the controls).
    await waitFor(() => expect(screen.getByRole('button', { name: 'Aufnehmen' })).toHaveFocus());
    // Escape hides the controls: the message goes with them, its way is not focusable.
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(container.querySelector('[data-covered]')).not.toBeNull());
    expect(screen.queryByRole('link', { name: 'Aufnahmen' })).toBeNull();
    expect(screen.getByText(QUOTA)).toBeInTheDocument();
    // The controls come back, the message with them.
    await userEvent.keyboard('i');
    expect(await screen.findByRole('link', { name: 'Aufnahmen' })).toBeVisible();
    // Another channel: the message of the last one goes.
    act(() => document.body.focus());
    await userEvent.keyboard('{ArrowDown}');
    await screen.findByRole('heading', { level: 1, name: /Acht/ });
    await waitFor(() => expect(screen.queryByText(QUOTA)).toBeNull());
  });

  it('hides «● Aufnahme» under the open guide, not the message (H-5, N-3)', async () => {
    setup({ ...news, recording: { id: 'r1', state: 'recording', canEdit: true } });
    const { container } = renderApp('/tv/7');
    await frame();
    expect(await screen.findByText('Aufnahme', { selector: 'span' })).toBeVisible();
    document.body.focus();
    await userEvent.keyboard('r');
    expect(await screen.findByText('Diese Sendung wird schon aufgenommen.')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Programmführer' }));
    await screen.findByRole('region', { name: 'Programmführer' });
    expect(screen.queryByText('Aufnahme', { selector: 'span' })).toBeNull();
    const message = screen.getByText('Diese Sendung wird schon aufgenommen.');
    expect(message.closest('[data-covered]')).toBeNull();
    // Under the list over the picture it is unseen, still in the page for its regions.
    await userEvent.keyboard('{Escape}');
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: 'Programmführer' })).toBeNull(),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Senderliste' }));
    await waitFor(() => expect(container.querySelector('[data-covered]')).not.toBeNull());
    expect(message.closest('[data-covered]')).not.toBeNull();
  });

  it('opens a recording the profile may not change, and shows no mark for a waiting one', async () => {
    setup({ ...news, recording: { id: 'r2', state: 'recording', canEdit: false } });
    renderApp('/tv/7');
    await frame();
    expect(await screen.findByRole('link', { name: 'Aufnahme öffnen' })).toHaveAttribute(
      'href',
      '/tv/recordings/r2',
    );
    expect(screen.queryByRole('button', { name: 'Aufnahme beenden' })).toBeNull();
  });

  it('calls a waiting recording off after the question, without the mark', async () => {
    setup({ ...news, recording: { id: 'w1', state: 'waiting', canEdit: true } });
    renderApp('/tv/7');
    const heading = await frame();
    await userEvent.click(await screen.findByRole('button', { name: 'Aufnahme absagen' }));
    expect(await screen.findByRole('alertdialog', { name: 'Aufnahme absagen?' })).toBeVisible();
    expect(within(heading).queryByText('Aufnahme')).toBeNull();
  });

  it('the guide over the picture opens the choice at a cell; Escape closes only the choice (E-M1)', async () => {
    setup();
    renderApp('/tv/7');
    await frame();
    await userEvent.click(await screen.findByRole('button', { name: 'Programmführer' }));
    const target = await screen.findByRole('gridcell', { name: /^Abendnachrichten, / });
    target.focus();
    await userEvent.keyboard('{Enter}');
    const menu = await screen.findByRole('menu');
    await waitFor(() => expect(within(menu).getAllByRole('menuitem')[0]).toHaveFocus());
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => within(item).getAllByText(/./)[0]?.textContent),
    ).toEqual(['Schauen', 'Aufnehmen']);
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
    // The guide and the player stay.
    expect(screen.getByRole('region', { name: 'Programmführer' })).toBeVisible();
    expect(screen.getByRole('heading', { level: 1, name: /Sieben/ })).toBeInTheDocument();

    // «Schauen» switches as Enter on a cell did before, and the guide closes.
    const other = await screen.findByRole('gridcell', { name: /^Abendnachrichten, / });
    other.focus();
    await userEvent.keyboard('{Enter}');
    await userEvent.click(await screen.findByRole('menuitem', { name: /Schauen/ }));
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: 'Programmführer' })).toBeNull(),
    );
  });

  it('the guide over the picture orders nothing on an empty cell later than now (C-1)', async () => {
    const { calls } = setup();
    renderApp('/tv/7');
    await frame();
    await userEvent.click(await screen.findByRole('button', { name: 'Programmführer' }));
    (await screen.findByRole('gridcell', { name: /^Abendnachrichten, / })).focus();
    await userEvent.keyboard('{ArrowRight}');
    const rest = document.activeElement as HTMLElement;
    expect(rest).toHaveAccessibleName('Sieben: Keine Programmdaten');
    await userEvent.keyboard('r');
    expect(screen.queryByRole('dialog')).toBeNull();
    const said = screen.getByText('Keine Programmdaten', { selector: '[aria-live] *' });
    expect(said.closest('[data-covered]')).toBeNull();
    await userEvent.click(rest);
    const menu = await screen.findByRole('menu');
    expect(within(menu).queryByRole('menuitem', { name: /Aufnehmen/ })).toBeNull();
    expect(calls.filter((call) => call.method === 'POST' && /recordings/.test(call.path))).toEqual(
      [],
    );
  });

  it('hides the controls of the player under the guide, as under the list (D-7)', async () => {
    setup();
    renderApp('/tv/7');
    await frame();
    const button = await screen.findByRole('button', { name: 'Programmführer' });
    expect(button.closest('[data-hidden]')).toBeNull();
    await userEvent.click(button);
    await screen.findByRole('region', { name: 'Programmführer' });
    expect(button.closest('[data-hidden]')).not.toBeNull();
  });

  it('the guide over the picture without a folder: Enter on a cell switches (E-M9)', async () => {
    setup(news, { folder: false });
    renderApp('/tv/7');
    await frame();
    await userEvent.click(await screen.findByRole('button', { name: 'Programmführer' }));
    const target = await screen.findByRole('gridcell', { name: /^Abendnachrichten/ });
    target.focus();
    await userEvent.keyboard('{Enter}');
    expect(screen.queryByRole('menu')).toBeNull();
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: 'Programmführer' })).toBeNull(),
    );
  });
});
