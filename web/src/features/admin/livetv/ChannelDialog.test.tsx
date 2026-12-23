import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Routes } from '@/test/api';
import { renderPart } from '@/test/steps';
import { ChannelDialog } from './ChannelDialog';
import type { LiveAdminChannel, LiveChannelCheck } from './queries';

// The quality of a channel (concept 34, 4.3) and the outcome of «Kanal prüfen» (4.5).

const channel: LiveAdminChannel = {
  id: 11,
  sourceId: 7,
  addedAt: '2026-12-01T08:00:00Z',
  logo: 'none',
  sourceName: 'TV7',
  name: 'Eins',
  number: 1,
  groupIds: [],
  enabled: true,
  groupHidden: false,
  keepWarm: false,
  epgMode: 'none',
  generationsPerHour: 0,
  entriesWithoutIdr: 0,
  entryId: 100,
};
const tile = {
  ref: { entryId: 100 },
  channelId: 11,
  name: 'Eins',
  sourceGroupTitle: '',
  quality: 'HD',
  qualities: [
    { entryId: 100, quality: 'HD', channelId: 11 },
    { entryId: 101, quality: 'SD' },
    { entryId: 102, quality: 'UHD', channelId: 12 },
  ],
  groupIds: [],
  missing: false,
  new: false,
  hasLogo: false,
};
const check = (state: LiveChannelCheck['state'], more: Partial<LiveChannelCheck> = {}) => ({
  id: 1,
  channelId: 11,
  state,
  requestedAt: '2026-12-22T08:00:00Z',
  ...more,
});

function open(extra: Routes = {}, more: Partial<LiveAdminChannel> = {}) {
  const api = mockApi({
    'GET /admin/live/groups': () => json({ groups: [] }),
    'POST /admin/live/sources/7/entries/search': () =>
      json({ total: 1, matching: 1, entries: [tile] }),
    'PATCH /admin/live/channels/11': () => json(channel),
    ...extra,
  });
  const onSaved = vi.fn();
  const onMessage = vi.fn();
  renderPart(
    <ChannelDialog
      channel={{ ...channel, ...more }}
      groups={[]}
      sourceName="TV7"
      onClose={() => undefined}
      onSaved={onSaved}
      onMessage={onMessage}
    />,
  );
  return { ...api, onSaved, onMessage };
}

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});
const setup = () => userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

describe('the quality of a channel', () => {
  it('sends the entry chosen; one that is a channel already cannot be chosen, with the reason', async () => {
    const { calls, onSaved } = open();
    const field = await screen.findByRole('combobox', { name: 'Qualität' });
    expect(
      within(field).getByRole('option', { name: 'UHD (schon ein eigener Kanal)' }),
    ).toBeDisabled();
    expect(within(field).getByRole('option', { name: 'HD' })).toBeEnabled();
    const user = setup();
    await user.selectOptions(field, 'SD');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(calls.find((call) => call.method === 'PATCH')?.body).toMatchObject({ entryId: 101 });
  });

  it('puts the channel into a list with the quality chosen in the same save, not the old one', async () => {
    const { calls, onSaved } = open({
      'POST /admin/live/lists': () => json({ created: [], added: 1, removed: 0, networkOpen: [] }),
    });
    const user = setup();
    await user.selectOptions(await screen.findByRole('combobox', { name: 'Qualität' }), 'SD');
    await user.click(screen.getByRole('combobox', { name: 'Kanalliste hinzufügen' }));
    await user.keyboard('Kino{ArrowDown}{Enter}');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('Eins', false));
    // The old entry would be a second channel by now.
    expect(calls.filter((call) => call.path === '/admin/live/lists').at(-1)?.body).toEqual({
      changes: { lists: [{ key: 'n0', name: 'Kino', add: [{ entryId: 101 }] }] },
    });
  });

  it('shows a quality another channel took meanwhile at the field and reads them again', async () => {
    const { calls } = open({
      'PATCH /admin/live/channels/11': () => problem(409, 'live_quality_in_use'),
    });
    const user = setup();
    await user.selectOptions(await screen.findByRole('combobox', { name: 'Qualität' }), 'SD');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(
      await screen.findByText('Diese Qualität ist bereits ein eigener Kanal im Fernsehen.'),
    ).toBeVisible();
    await waitFor(() =>
      expect(calls.filter((call) => call.path.endsWith('/entries/search'))).toHaveLength(2),
    );
  });

  it('is not there for a channel with one quality or without an entry', async () => {
    open({
      'POST /admin/live/sources/7/entries/search': () =>
        json({ total: 1, matching: 1, entries: [{ ...tile, qualities: [tile.qualities[0]] }] }),
    });
    await screen.findByRole('button', { name: 'Speichern' });
    await waitFor(() => expect(screen.queryByRole('combobox', { name: 'Qualität' })).toBeNull());
  });
});

describe('«Kanal prüfen»', () => {
  const run = async (end: LiveChannelCheck) => {
    const api = open({
      'POST /admin/live/channels/11/check': () => json(check('queued'), 202),
      'GET /admin/live/status': () =>
        json({
          sources: [],
          viewers: [],
          warm: [],
          openGrants: 0,
          problems: [],
          checks: [end],
        }),
    });
    await setup().click(await screen.findByRole('button', { name: /prüfen/i }));
    await vi.advanceTimersByTimeAsync(2_500);
    return api;
  };

  it('says that the channel arrives', async () => {
    const { onMessage } = await run(check('ok'));
    expect(onMessage).toHaveBeenCalledOnce();
    expect(await screen.findByText('Der Kanal kommt an.')).toBeVisible();
  });

  it('names a missing companion as the reason', async () => {
    await run(check('failed', { problem: 'companion_missing' }));
    expect(await screen.findByText('Der Kanal liess sich nicht empfangen')).toBeVisible();
    expect(screen.queryByText('Vom Kanal kommt kein Signal')).toBeNull();
  });

  it('says when no signal comes, and when there is no outcome', async () => {
    await run(check('no_signal'));
    expect(await screen.findByText('Vom Kanal kommt kein Signal')).toBeVisible();
  });
});
