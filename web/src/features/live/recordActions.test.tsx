import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem } from '@/test/api';
import { loadSpatialNavigation } from '@/ui';
import { useInstantDialog, useRecordEntries, type InstantTarget } from './recordActions';

// LD-04 «Jetzt aufnehmen» of the live player (concept 28 stage 5, 14 section 5.4, 11 1, AK-L-130
// UI part) and «Aufnehmen» of a programme that is planned already (AK-L-131 UI part): until the end
// of the programme with the post-roll or «bis ich stoppe» up to the longest time, no fixed
// durations (X-1), behind live «Ab jetzt aufnehmen (live)», a full quota as a notice instead of the
// choice; a planned programme opens its recording to change, no second appointment.

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const clock = (ms: number) =>
  new Intl.DateTimeFormat('de-CH', { hour: '2-digit', minute: '2-digit' }).format(ms);
const stop = new Date('2026-11-28T21:45:00+01:00').getTime();
const GB = 1_000_000_000;
const RECORDING = '01JD0000000000000000000R01';

const target = (extra: Partial<InstantTarget> = {}): InstantTarget => ({
  channelId: 1,
  channelName: 'Testkanal 1',
  now: { title: 'Testsendung Alpha', stop },
  shifted: false,
  ...extra,
});

function Instant({ of }: { of: InstantTarget }) {
  const [said, setSaid] = useState('');
  const instant = useInstantDialog(setSaid);
  return (
    <>
      <button type="button" onClick={() => instant.start(of)}>
        Öffnen
      </button>
      <p>{said}</p>
      {instant.dialog}
    </>
  );
}

function renderWith(children: React.ReactNode) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={queryClient}>{children}</QueryClientProvider>);
}

/** The preview of an instant recording: until the programme ends (+10) or the longest time (4 h). */
function previews(now: number) {
  return {
    'POST /live/recordings/preview': (call: { body: unknown }) => {
      const until = (call.body as { until: string }).until;
      return json({
        start: now,
        end: until === 'programme_end' ? stop + 10 * MINUTE : now + 4 * HOUR,
        warnings: [],
        defaults: { preMinutes: 0, postMinutes: 10, retentionDays: 0 },
      });
    },
  };
}

const usage = (freeBytes: number) =>
  json({ quotaBytes: 20 * GB, ownBytes: 20 * GB - freeBytes, otherProfilesBytes: 0, freeBytes });

describe('LD-04 Jetzt aufnehmen', () => {
  beforeAll(() => loadSpatialNavigation());
  afterEach(() => vi.unstubAllGlobals());

  it('records until the programme ends with its post-roll, and says until when it runs', async () => {
    const now = Date.now();
    const { calls } = mockApi({
      ...previews(now),
      'GET /live/recordings/usage': () => usage(9 * GB),
      'POST /live/recordings': () =>
        json(
          {
            recording: {
              id: RECORDING,
              end: stop,
              postMinutes: 10,
              untilStopped: false,
            },
            warnings: [],
          },
          201,
        ),
    });
    renderWith(<Instant of={target()} />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Öffnen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Jetzt aufnehmen' });
    expect(
      within(dialog).getByText(`Testkanal 1 · Testsendung Alpha (bis ${clock(stop)})`),
    ).toBeVisible();
    const toEnd = await within(dialog).findByRole('radio', {
      name: `Bis Sendungsende (${clock(stop)}, mit Nachlauf bis ${clock(stop + 10 * MINUTE)})`,
    });
    expect(toEnd).toBeChecked();
    expect(
      await within(dialog).findByRole('radio', { name: 'Bis ich stoppe (höchstens 4 Stunden)' }),
    ).not.toBeChecked();
    expect(within(dialog).queryByRole('radio', { name: /Minuten|Stunde\b/ })).toBeNull();
    expect(within(dialog).getByText(/nicht am Anfang der Sendung/)).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.path === '/live/recordings')?.body).toEqual({
      kind: 'instant',
      channelId: 1,
      until: 'programme_end',
    });
    expect(screen.getByText(`Aufnahme läuft bis ${clock(stop + 10 * MINUTE)}.`)).toBeVisible();
  });

  it('behind live it records from the live point and says so; without data only «bis ich stoppe»', async () => {
    const now = Date.now();
    const { calls } = mockApi({
      ...previews(now),
      'GET /live/recordings/usage': () => usage(9 * GB),
      'POST /live/recordings': () =>
        json({ recording: { id: RECORDING, untilStopped: true }, warnings: [] }, 201),
    });
    renderWith(<Instant of={target({ now: undefined, shifted: true })} />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Öffnen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Jetzt aufnehmen' });
    expect(within(dialog).getByText('Testkanal 1 · Keine Programmdaten')).toBeVisible();
    const howLong = within(dialog).getByRole('radiogroup', { name: 'Wie lange' });
    expect(within(howLong).getAllByRole('radio')).toHaveLength(1);
    expect(
      await within(dialog).findByRole('radio', { name: 'Bis ich stoppe (höchstens 4 Stunden)' }),
    ).toBeChecked();
    expect(within(dialog).getByText('Du schaust zeitversetzt.')).toBeVisible();
    expect(within(dialog).getByText('Aufgenommen wird ab dem Live-Zeitpunkt.')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Ab jetzt aufnehmen (live)' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.path === '/live/recordings')?.body).toEqual({
      kind: 'instant',
      channelId: 1,
      until: 'until_stopped',
    });
    expect(screen.getByText('Aufnahme läuft, bis du sie beendest.')).toBeVisible();
  });

  it('a full quota shows the notice instead of the choice, with the way to the recordings', async () => {
    mockApi({ ...previews(Date.now()), 'GET /live/recordings/usage': () => usage(0) });
    renderWith(<Instant of={target()} />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Öffnen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Jetzt aufnehmen' });
    expect(
      await within(dialog).findByText(
        /Im Speicher deines Kontos ist kein Platz frei \(20 GB von 20 GB\)/,
      ),
    ).toBeVisible();
    expect(within(dialog).queryByRole('radio')).toBeNull();
    expect(within(dialog).getByRole('link', { name: 'Meine Aufnahmen' })).toHaveAttribute(
      'href',
      '/live/recordings?sort=size',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Schliessen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
  });

  it('a refusal of the server for the quota turns the dialog into the notice (507)', async () => {
    mockApi({
      ...previews(Date.now()),
      'GET /live/recordings/usage': () => usage(1 * GB),
      'POST /live/recordings': () => problem(507, 'live_quota_full'),
    });
    renderWith(<Instant of={target()} />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Öffnen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Jetzt aufnehmen' });
    await within(dialog).findByRole('radio', { name: /Bis Sendungsende/ });
    await user.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(await within(dialog).findByText('Kein Platz frei')).toBeVisible();
  });
});

function Entries() {
  const entries = useRecordEntries();
  return (
    <>
      <button
        type="button"
        onClick={() =>
          void entries.record({
            ref: '1-1764360900000-0a1b2c3d',
            title: 'Testsendung Alpha',
            start: stop - 90 * MINUTE,
            stop,
            channelName: 'Testkanal 1',
          })
        }
      >
        Aufnehmen
      </button>
      {entries.dialogs}
    </>
  );
}

describe('Aufnehmen of a programme', () => {
  beforeAll(() => loadSpatialNavigation());
  afterEach(() => vi.unstubAllGlobals());

  it('a planned programme opens its recording to change it: no second appointment', async () => {
    const { calls } = mockApi({
      'GET /live/programmes/*': () =>
        json({ mine: { recordingId: RECORDING, recordingState: 'scheduled' } }),
      [`GET /live/recordings/${RECORDING}`]: () =>
        json({
          id: RECORDING,
          kind: 'single',
          state: 'scheduled',
          rev: 3,
          createdAt: 0,
          title: 'Testsendung Alpha',
          channelName: 'Testkanal 1',
          start: stop - 90 * MINUTE,
          end: stop,
          preMinutes: 2,
          postMinutes: 10,
          retention: { mode: 'unlimited' },
          gaps: [],
          actions: {
            play: false,
            resume: false,
            delete: true,
            stop: false,
            extend: false,
            edit: true,
            retention: true,
          },
        }),
    });
    renderWith(<Entries />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Aufnehmen' }));
    expect(await screen.findByRole('dialog', { name: 'Aufnahme ändern' })).toBeVisible();
    expect(screen.getByText('«Testsendung Alpha» ist schon geplant.')).toBeInTheDocument();
    expect(calls.some((call) => call.method === 'POST')).toBe(false);
  });

  it('a programme not planned yet opens LD-01 to plan it', async () => {
    mockApi({
      'GET /live/programmes/*': () => json({}),
      'POST /live/recordings/preview': () =>
        json({
          start: stop - 92 * MINUTE,
          end: stop + 10 * MINUTE,
          warnings: [],
          defaults: { preMinutes: 2, postMinutes: 10, retentionDays: 0 },
        }),
    });
    renderWith(<Entries />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Aufnehmen' }));
    expect(await screen.findByRole('dialog', { name: 'Aufnahme planen' })).toBeVisible();
  });
});
