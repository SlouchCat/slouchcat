import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem } from '@/test/api';
import { loadSpatialNavigation } from '@/ui';
import type { PlanProgramme } from '../recordings/planDialogs';
import type { LiveRule, LiveRulePreview } from './api';
import { useSeriesDialog } from './SeriesDialog';

// LD-02 «Serie aufnehmen» (14 section 5.2): the series of a chosen programme on its channel or on
// all channels, «Standard» of the administration, «Behalten» and the filters as the server reads
// them; «Nur Erstausstrahlungen» locked with its sentence where no channel marks reruns (Z-13),
// the sentence on the episodes from the preview, no field «Ende der Wiederholung» and no switch
// «Folgen nicht doppelt» (AK-L-363), and the change of a series with `updatedAt`.

const MINUTE = 60_000;
const start = new Date('2026-11-29T20:05:00+01:00').getTime();
const programme: PlanProgramme = {
  ref: '1-1764443100000-0a1b2c3d',
  title: 'Testserie Beta',
  subtitle: 'Die erste Folge',
  channelName: 'Testkanal 1',
  start,
  stop: start + 90 * MINUTE,
};

const rulePreview = (over: Partial<LiveRulePreview> = {}): LiveRulePreview => ({
  upcoming: [
    {
      start,
      end: start + 90 * MINUTE,
      channelId: 1,
      channelName: 'Testkanal 1',
      title: 'Testserie Beta',
      episode: { label: 'S2 F5', reliable: true },
    },
  ],
  skipped: [
    {
      programme: { ref: '2-1764443100000-0a1b2c3d', title: 'Testserie Beta', start },
      channelId: 2,
      channelName: 'Testkanal 2',
      reason: 'other_channel',
    },
  ],
  channels: [
    { id: 1, name: 'Testkanal 1' },
    { id: 2, name: 'Testkanal 2' },
  ],
  episodesDetectable: true,
  firstRunDetectable: false,
  limitReached: false,
  warnings: [],
  ...over,
});

const rule: LiveRule = {
  id: '01JD0000000000000000000S01',
  kind: 'series',
  name: 'Testserie Beta',
  state: 'active',
  updatedAt: 1_764_000_000_000,
  actions: { edit: true, delete: true, clearEpisodes: true },
  channelId: 1,
  channelName: 'Testkanal 1',
  allChannels: false,
  preMinutes: 2,
  postMinutes: 10,
  keepLast: 5,
  tz: 'Europe/Zurich',
  episodesDetectable: true,
  firstRunDetectable: true,
  limitReached: false,
  counts: { scheduled: 1, recordings: 6, bytes: 31_400_000_000 },
};

function Harness({ onEnd }: { onEnd?: (rule: LiveRule) => void }) {
  const series = useSeriesDialog(onEnd);
  return (
    <>
      <button type="button" onClick={() => series.plan(programme)}>
        Planen
      </button>
      <button type="button" onClick={() => series.change(rule)}>
        Ändern
      </button>
      {series.status}
      {series.dialog}
    </>
  );
}

function renderHarness(onEnd?: (rule: LiveRule) => void) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={queryClient}>
      <Harness onEnd={onEnd} />
    </QueryClientProvider>,
  );
}

const defaults = () =>
  json({
    start: start - 2 * MINUTE,
    end: start + 100 * MINUTE,
    warnings: [],
    defaults: { preMinutes: 2, postMinutes: 10, retentionDays: 0 },
  });

describe('LD-02 Serie aufnehmen', () => {
  beforeAll(() => loadSpatialNavigation());
  afterEach(() => vi.unstubAllGlobals());

  it('records the series on all channels with filters; reruns locked where nothing marks them', async () => {
    const { calls } = mockApi({
      'POST /live/recordings/preview': defaults,
      'POST /live/rules/preview': () => json(rulePreview()),
      'POST /live/rules': () => json({ ...rule, keepLast: 3 }, 201),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Planen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Serie aufnehmen' });
    expect(
      within(dialog).getByText('Slouchcat nimmt jede Sendung mit dem Titel «Testserie Beta» auf.'),
    ).toBeVisible();
    // The focus starts on the chosen channel; the defaults of the administration are offered.
    expect(
      within(dialog).getByRole('radio', { name: /nur der Sender dieser Sendung/ }),
    ).toHaveFocus();
    expect(
      await within(dialog).findByRole('option', { name: 'Standard (2 Min.)' }),
    ).toBeInTheDocument();
    // The preview: the next airing with its episode and the skipped one with its reason.
    expect(await within(dialog).findByText(/Testkanal 1 · S2 F5/)).toBeVisible();
    expect(
      within(dialog).getByText(/gleiche Sendung auf einem anderen Sender schon geplant/),
    ).toBeVisible();
    expect(
      within(dialog).getByText(
        'Folgen werden erkannt (Staffel und Folge). Schon aufgenommene Folgen werden übersprungen.',
      ),
    ).toBeVisible();
    // «Nur Erstausstrahlungen» is locked with its sentence (Z-13).
    const firstRun = within(dialog).getByRole('switch', { name: 'Nur Erstausstrahlungen' });
    expect(firstRun).toHaveAttribute('aria-disabled', 'true');
    expect(firstRun).toHaveAccessibleDescription(
      'Das Programm kennzeichnet Wiederholungen bei diesem Sender nicht.',
    );
    // AK-L-363: no end of the repetition, no switch against double episodes.
    expect(within(dialog).queryByText(/Ende der Wiederholung/)).toBeNull();
    expect(within(dialog).queryByRole('switch', { name: /doppelt/ })).toBeNull();

    await user.click(
      within(dialog).getByRole('radio', { name: 'alle Sender, die du sehen kannst' }),
    );
    expect(await within(dialog).findByText('Gefunden: Testkanal 1, Testkanal 2')).toBeVisible();
    await user.selectOptions(within(dialog).getByLabelText('Behalten'), '3');
    expect(
      within(dialog).getByText(/löscht Slouchcat die älteste \(nach Sendebeginn\)/),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('radio', { name: 'nur zu bestimmten Zeiten' }));
    await user.click(within(dialog).getByRole('button', { name: 'Sonntag' }));
    await user.click(within(dialog).getByRole('button', { name: 'Serie aufnehmen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(
      calls.find((call) => call.method === 'POST' && call.path === '/live/rules')?.body,
    ).toEqual({
      kind: 'series',
      programmeRef: programme.ref,
      allChannels: true,
      matchOnscreen: false,
      matchSubtitle: false,
      weekdays: [7],
      windowFrom: '20:00',
      windowTo: '22:30',
      firstRunOnly: false,
      keepLast: 3,
    });
    expect(screen.getByText('Serienaufnahme «Testserie Beta» angelegt.')).toBeVisible();
  });

  it('says that a series without reliable episodes records reruns too and offers the uncertain marks', async () => {
    mockApi({
      'POST /live/recordings/preview': defaults,
      'POST /live/rules/preview': () => json(rulePreview({ episodesDetectable: false })),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Planen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Serie aufnehmen' });
    expect(
      await within(dialog).findByText(
        'Folgen nicht identifizierbar: Wiederholungen werden mit aufgenommen.',
      ),
    ).toBeVisible();
    expect(
      within(dialog).getByRole('switch', { name: 'Auch unsichere Folgenangaben nutzen' }),
    ).toBeVisible();
  });

  it('refuses two equal window ends before it asks the server', async () => {
    const { calls } = mockApi({
      'POST /live/recordings/preview': defaults,
      'POST /live/rules/preview': () => json(rulePreview()),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Planen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Serie aufnehmen' });
    await user.click(within(dialog).getByRole('radio', { name: 'nur zu bestimmten Zeiten' }));
    const to = within(dialog).getByLabelText('und');
    await user.clear(to);
    await user.type(to, '20:00');
    expect(
      await within(dialog).findByText('Wähle zwei verschiedene Zeiten für das Zeitfenster.'),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Serie aufnehmen' }));
    expect(calls.some((call) => call.method === 'POST' && call.path === '/live/rules')).toBe(false);
  });

  it('names the limit of 100 rules of a profile', async () => {
    mockApi({
      'POST /live/recordings/preview': defaults,
      'POST /live/rules/preview': () => json(rulePreview()),
      'POST /live/rules': () =>
        problem(422, 'validation_failed', { errors: [{ field: 'kind', code: 'too_many_rules' }] }),
    });
    renderHarness();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Planen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Serie aufnehmen' });
    await within(dialog).findByText(/Testkanal 1 · S2 F5/);
    await user.click(within(dialog).getByRole('button', { name: 'Serie aufnehmen' }));
    expect(
      await within(dialog).findByText('Mehr als 100 Regeln pro Profil sind nicht möglich.'),
    ).toBeVisible();
  });

  it('changes a series with its updatedAt; a smaller N names what goes; «beenden» opens LD-06', async () => {
    const onEnd = vi.fn();
    const { calls } = mockApi({
      'POST /live/rules/preview': () => json(rulePreview({ dropsOnKeepLast: 2 })),
      'PATCH /live/rules/01JD0000000000000000000S01': () => json(rule),
    });
    renderHarness(onEnd);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Ändern' }));
    const dialog = await screen.findByRole('dialog', { name: 'Serienaufnahme ändern' });
    await user.selectOptions(within(dialog).getByLabelText('Behalten'), '3');
    expect(
      await within(dialog).findByText('Nach dem Speichern werden 2 ältere Aufnahmen gelöscht.'),
    ).toBeVisible();
    expect(calls.find((call) => call.path === '/live/rules/preview')?.body).not.toHaveProperty(
      'programmeRef',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).toMatchObject({
      updatedAt: rule.updatedAt,
      keepLast: 3,
      preMinutes: 2,
      postMinutes: 10,
      weekdays: [],
      windowFrom: '',
      windowTo: '',
    });
    expect(calls.find((call) => call.method === 'PATCH')?.body).not.toHaveProperty('allChannels');

    await user.click(screen.getByRole('button', { name: 'Ändern' }));
    const again = await screen.findByRole('dialog', { name: 'Serienaufnahme ändern' });
    await user.click(within(again).getByRole('button', { name: 'Serienaufnahme beenden' }));
    expect(onEnd).toHaveBeenCalledWith(rule);
  });
});
