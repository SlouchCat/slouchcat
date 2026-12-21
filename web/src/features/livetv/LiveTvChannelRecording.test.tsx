import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, renderApp } from '@/test/api';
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
    expect(within(heading).getByText('Aufnahme')).toBeVisible();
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
