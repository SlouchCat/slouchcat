import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem } from '@/test/api';
import { loadSpatialNavigation } from '@/ui';
import { usePlanDialog, type PlanProgramme } from './planDialogs';

// LD-01 «Aufnahme planen» for a programme of the guide (14 section 5.1): «Standard» keeps the
// defaults of the administration (nothing sent), the suggestion of the retention only fills the
// field, the preview tells times, size and warnings (LD-07) and a running programme starts now.

const MINUTE = 60_000;
/** The clock as the dialog writes it, in the time zone of the run. */
const clock = (ms: number) =>
  new Intl.DateTimeFormat('de-CH', { hour: '2-digit', minute: '2-digit' }).format(ms);
const start = new Date('2026-11-28T20:15:00+01:00').getTime();
const programme: PlanProgramme = {
  ref: '1-1764357300000-0a1b2c3d',
  title: 'Testsendung Alpha',
  channelName: 'Testkanal 1',
  start,
  stop: start + 90 * MINUTE,
};

function Harness() {
  const plan = usePlanDialog();
  return (
    <>
      <button type="button" onClick={() => plan.plan(programme)}>
        Öffnen
      </button>
      {plan.status}
      {plan.dialog}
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

const preview = (startsNow: boolean, retentionDays: 0 | 30 = 0) =>
  json({
    start: start - 2 * MINUTE,
    end: start + 100 * MINUTE,
    ...(startsNow && { startsNow: true }),
    expectedBytes: 6_400_000_000,
    warnings: [{ kind: 'overlap', severity: 'info' }],
    defaults: { preMinutes: 2, postMinutes: 10, retentionDays },
  });

describe('LD-01 Aufnahme planen', () => {
  beforeAll(() => loadSpatialNavigation());
  afterEach(() => vi.unstubAllGlobals());

  it('plans with the defaults: nothing sent for «Standard», the suggested retention filled in', async () => {
    const { calls } = mockApi({
      'POST /live/recordings/preview': () => preview(false, 30),
      'POST /live/recordings': () => json({ recording: {}, warnings: [] }, 201),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Öffnen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme planen' });
    await within(dialog).findByText(
      `Aufnahme von ${clock(start - 2 * MINUTE)} bis ${clock(start + 100 * MINUTE)} · etwa 6.4 GB`,
    );
    expect(within(dialog).getByRole('option', { name: 'Standard (2 Min.)' })).toBeInTheDocument();
    expect(within(dialog).getByRole('radio', { name: '30 Tage' })).toBeChecked();
    expect(within(dialog).getByText(/überschneidet sich mit einer anderen Aufnahme/)).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Aufnahme planen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.path === '/live/recordings')?.body).toEqual({
      kind: 'single',
      programmeRef: programme.ref,
      retentionDays: 30,
    });
    expect(screen.getByText('«Testsendung Alpha» wird aufgenommen.')).toBeVisible();
  });

  it('sends a chosen pre-roll and «bis du löschst» as no retention; a running programme starts now', async () => {
    const { calls } = mockApi({
      'POST /live/recordings/preview': () => preview(true),
      'POST /live/recordings': () => json({ recording: {}, warnings: [] }, 201),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Öffnen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme planen' });
    await within(dialog).findByText(
      `Die Sendung läuft seit ${clock(start)}. Die Aufnahme beginnt jetzt.`,
    );
    // From now on a pre-roll has nothing to add: it cannot be chosen (review N4).
    expect(within(dialog).getByLabelText('Vorlauf')).toBeDisabled();
    await user.selectOptions(within(dialog).getByLabelText('Nachlauf'), '30');
    await user.click(within(dialog).getByRole('button', { name: 'Ab jetzt aufnehmen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.path === '/live/recordings')?.body).toEqual({
      kind: 'single',
      programmeRef: programme.ref,
      postMinutes: 30,
    });
  });

  it('says why the server refuses: the programme is over', async () => {
    mockApi({
      'POST /live/recordings/preview': () => problem(422, 'live_programme_past'),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Öffnen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme planen' });
    expect(await within(dialog).findByText('Diese Sendung ist schon vorbei.')).toBeVisible();
  });

  it('offers LD-02 instead in the wording of the programme and hands it over (Z-27)', async () => {
    mockApi({ 'POST /live/recordings/preview': () => preview(false) });
    const onSeries = vi.fn();
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    function SeriesHarness() {
      const plan = usePlanDialog(undefined, onSeries);
      return (
        <>
          <button type="button" onClick={() => plan.plan({ ...programme, seriesLink: 'series' })}>
            Serie
          </button>
          <button type="button" onClick={() => plan.plan({ ...programme, seriesLink: 'title' })}>
            Titel
          </button>
          <button type="button" onClick={() => plan.plan(programme)}>
            Ohne
          </button>
          {plan.dialog}
        </>
      );
    }
    render(
      <QueryClientProvider client={queryClient}>
        <SeriesHarness />
      </QueryClientProvider>,
    );
    const user = userEvent.setup();

    await user.click(screen.getByRole('button', { name: 'Titel' }));
    let dialog = await screen.findByRole('dialog', { name: 'Aufnahme planen' });
    expect(
      within(dialog).queryByRole('button', { name: 'Stattdessen die Serie aufnehmen' }),
    ).not.toBeInTheDocument();
    await user.click(
      within(dialog).getByRole('button', {
        name: 'Stattdessen jede Ausstrahlung dieses Titels aufnehmen',
      }),
    );
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(onSeries).toHaveBeenCalledWith(expect.objectContaining({ ref: programme.ref }));

    await user.click(screen.getByRole('button', { name: 'Serie' }));
    dialog = await screen.findByRole('dialog', { name: 'Aufnahme planen' });
    await user.click(
      within(dialog).getByRole('button', { name: 'Stattdessen die Serie aufnehmen' }),
    );
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(onSeries).toHaveBeenCalledTimes(2);

    // Without the hint of the page (a channel without programme data never gets here): no link.
    await user.click(screen.getByRole('button', { name: 'Ohne' }));
    dialog = await screen.findByRole('dialog', { name: 'Aufnahme planen' });
    expect(within(dialog).queryByRole('button', { name: /^Stattdessen/ })).not.toBeInTheDocument();
  });
});
