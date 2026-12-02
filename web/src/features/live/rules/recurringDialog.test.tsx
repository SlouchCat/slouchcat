import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { json, mockApi } from '@/test/api';
import { loadSpatialNavigation } from '@/ui';
import { useManualDialog } from '../recordings/planDialogs';
import type { LiveRule } from './api';

// LD-03 «wiederkehrend» (14 section 5.3, 11 3.5): «Wiederholen» Mo–Fr makes a recurring rule with
// the weekdays, the start in local time and the duration in minutes, «Behalten» all or the last N,
// the hint on the change of the clock (AK-L-134) and no end of the repetition (AK-L-363); the
// change of a recurring rule offers no «einmal» and sends `updatedAt`.

const MINUTE = 60_000;
// 19:30 in the zone of the test run (CI runs in UTC): the form shows the start in the browser's zone.
const start = new Date(2026, 10, 30, 19, 30).getTime();

const channels = () =>
  json({
    items: [
      { id: 3, number: 3, name: 'Testkanal 3', state: 'ok', favorite: false, logo: { url: '/x' } },
    ],
    total: 1,
    offset: 0,
  });

const preview = () =>
  json({
    upcoming: [
      {
        start,
        end: start + 25 * MINUTE,
        channelId: 3,
        channelName: 'Testkanal 3',
        title: 'Testkanal 3, Mo–Fr 19:30',
        expectedBytes: 1_300_000_000,
      },
    ],
    skipped: [],
    channels: [{ id: 3, name: 'Testkanal 3' }],
    episodesDetectable: false,
    firstRunDetectable: false,
    limitReached: false,
    warnings: [{ kind: 'dst_gap', severity: 'info' }],
  });

const rule: LiveRule = {
  id: '01JD0000000000000000000W01',
  kind: 'recurring',
  name: 'Abendnachrichten',
  state: 'active',
  updatedAt: 1_764_000_000_000,
  actions: { edit: true, delete: true, clearEpisodes: false },
  channelId: 3,
  channelName: 'Testkanal 3',
  allChannels: false,
  startLocal: '19:30',
  durationMinutes: 25,
  weekdays: [1, 2, 3, 4, 5],
  preMinutes: 0,
  postMinutes: 0,
  keepLast: 5,
  tz: 'Europe/Zurich',
  episodesDetectable: false,
  firstRunDetectable: false,
  limitReached: false,
  counts: { scheduled: 10, recordings: 4, bytes: 5_200_000_000 },
};

function Harness() {
  const manual = useManualDialog(undefined, () => undefined);
  return (
    <>
      <button
        type="button"
        onClick={() => manual.create({ channelId: 3, start, end: start + 25 * MINUTE })}
      >
        Neu
      </button>
      <button type="button" onClick={() => manual.changeRule(rule)}>
        Regel ändern
      </button>
      {manual.status}
      {manual.dialog}
    </>
  );
}

function renderHarness() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={queryClient}>
      <Harness />
    </QueryClientProvider>,
  );
}

describe('LD-03 wiederkehrend', () => {
  beforeAll(() => loadSpatialNavigation());
  afterEach(() => vi.unstubAllGlobals());

  it('records Monday to Friday from a local time for a duration, with the hint on the clock', async () => {
    const { calls } = mockApi({
      'GET /live/channels': channels,
      'POST /live/recordings/preview': () =>
        json({ start, end: start + 25 * MINUTE, warnings: [], defaults: {} }),
      'POST /live/rules/preview': preview,
      'POST /live/rules': () => json(rule, 201),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Neu' }));
    const dialog = await screen.findByRole('dialog', { name: 'Manuelle Aufnahme' });
    await within(dialog).findByRole('option', { name: '3 Testkanal 3' });
    await user.click(within(dialog).getByRole('radio', { name: 'Mo–Fr' }));
    // Recurring: no date and no end, the duration from begin and end of the form.
    expect(within(dialog).queryByLabelText('Datum')).toBeNull();
    expect(within(dialog).queryByLabelText('Ende')).toBeNull();
    expect(within(dialog).getByLabelText('Dauer in Minuten')).toHaveValue(25);
    expect(within(dialog).getByLabelText('Name')).toHaveValue('Testkanal 3, Mo–Fr 19:30');
    expect(
      within(dialog).getByText(/Eine Aufnahme in dieser Stunde beginnt um 03:00/),
    ).toBeVisible();
    expect(
      await within(dialog).findByText(/Ein Termin fällt in die Umstellung auf Sommerzeit/),
    ).toBeVisible();
    expect(within(dialog).queryByText(/Ende der Wiederholung/)).toBeNull();
    await user.selectOptions(within(dialog).getByLabelText('Behalten'), '5');
    await user.click(within(dialog).getByRole('button', { name: 'Aufnahme planen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(
      calls.find((call) => call.method === 'POST' && call.path === '/live/rules')?.body,
    ).toEqual({
      kind: 'recurring',
      allChannels: false,
      matchOnscreen: false,
      matchSubtitle: false,
      firstRunOnly: false,
      channelId: 3,
      weekdays: [1, 2, 3, 4, 5],
      startLocal: '19:30',
      durationMinutes: 25,
      name: 'Testkanal 3, Mo–Fr 19:30',
      preMinutes: 0,
      postMinutes: 0,
      keepLast: 5,
    });
    expect(calls.some((call) => call.path === '/live/recordings')).toBe(false);
    expect(screen.getByText('Wiederkehrende Aufnahme «Abendnachrichten» angelegt.')).toBeVisible();
  });

  it('changes a recurring rule without «einmal» and with its updatedAt', async () => {
    const { calls } = mockApi({
      'GET /live/channels': channels,
      'POST /live/rules/preview': preview,
      'PATCH /live/rules/01JD0000000000000000000W01': () => json(rule),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Regel ändern' }));
    const dialog = await screen.findByRole('dialog', { name: 'Wiederkehrende Aufnahme ändern' });
    expect(within(dialog).queryByRole('radio', { name: 'einmal' })).toBeNull();
    expect(within(dialog).getByRole('radio', { name: 'Mo–Fr' })).toBeChecked();
    const minutes = within(dialog).getByLabelText('Dauer in Minuten');
    await user.clear(minutes);
    await user.type(minutes, '30');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
      updatedAt: rule.updatedAt,
      name: 'Abendnachrichten',
      channelId: 3,
      weekdays: [1, 2, 3, 4, 5],
      startLocal: '19:30',
      durationMinutes: 30,
      preMinutes: 0,
      postMinutes: 0,
      retentionDays: 0,
      keepLast: 5,
    });
  });
});
