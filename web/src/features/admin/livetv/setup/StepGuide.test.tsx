import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Call, type Routes } from '@/test/api';
import { renderPart } from '@/test/steps';
import type { LiveEpgSource, LiveSource } from '../queries';
import { StepGuide } from './StepGuide';
import type { GuideTarget, LiveEntryMatch } from './stepQueries';
import type { DraftContent } from './useDraftSave';

// Step 3, «Programm» (concept 34, 4.4): where the programme comes from, the summary first, the
// suggestions with «Stimmt», the correction by hand, and faults that hold nothing up.

const source: LiveSource = {
  id: 7,
  kind: 'list',
  name: 'TV7',
  origin: 'https://list.example',
  state: 'idle',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 2,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 0,
  onlyAtHome: true,
  userAgent: 'Slouchcat/1.62.0',
  setup: true,
};
const guide = (more: Partial<LiveEpgSource> = {}): LiveEpgSource => ({
  id: 3,
  name: 'Mein Programm',
  channels: 200,
  programmes: 9000,
  ...more,
});
const now = { title: 'Tagesschau', start: '2026-12-22T19:00:00Z', end: '2026-12-22T19:30:00Z' };
const target = (id: string, name: string, more: Partial<GuideTarget> = {}): GuideTarget => ({
  epgSourceId: 3,
  epgChannelId: id,
  name,
  ...more,
});
const names: Record<number, string> = { 1: 'Eins', 2: 'Zwei', 3: 'Drei', 4: 'Vier', 5: 'Fünf' };
const match = (entryId: number, more: Partial<LiveEntryMatch> = {}): LiveEntryMatch => ({
  ref: { entryId },
  mode: 'none',
  pin: false,
  candidates: [],
  ...more,
});
const matches: LiveEntryMatch[] = [
  match(1, { mode: 'name', hit: target('eins', 'Eins') }),
  match(2, { mode: 'name', hit: target('zwei', 'Zwei CH'), pin: true }),
  match(3, { candidates: [target('drei', 'Drei Plus', { now }), target('3sat', 'Dreisat')] }),
  match(4, { candidates: [target('vier', 'Vier TV')] }),
  match(5),
];
const empty: DraftContent = { step: 3, changes: {}, mappings: [] };
const chosen: DraftContent = { ...empty, guide: { kind: 'source', sourceId: 3 } };

interface State {
  sources: LiveEpgSource[];
  answer: { matches: LiveEntryMatch[]; loading: boolean; needsLoad: boolean };
}

function server(start: Partial<State> = {}, extra: Routes = {}) {
  const state: State = {
    sources: [guide()],
    answer: { matches, loading: false, needsLoad: false },
    ...start,
  };
  const api = mockApi({
    'GET /admin/live/epg': () => json({ sources: state.sources }),
    'POST /admin/live/epg/match': () => json(state.answer),
    'POST /admin/live/sources/7/entries/search': (call: Call) => {
      const { refs } = call.body as { refs: { entryId: number }[] };
      return json({
        total: refs.length,
        matching: refs.length,
        entries: refs.map((ref) => ({
          ref,
          name: names[ref.entryId],
          sourceGroupTitle: '',
          quality: 'HD',
          qualities: [],
          groupIds: [],
          missing: false,
          new: false,
          hasLogo: false,
        })),
      });
    },
    'POST /admin/live/epg/refresh': () => new Response(null, { status: 202 }),
    'POST /admin/live/epg/sources/*/refresh': () => new Response(null, { status: 202 }),
    ...extra,
  });
  return { ...api, state };
}

const refs = [1, 2, 3, 4, 5].map((entryId) => ({ entryId }));

/** The step with its draft, as the page of the steps holds it. */
function renderStep(setup: DraftContent, of: LiveSource = source) {
  const latest = { setup, isDone: false };
  function Holder() {
    const [value, setValue] = useState(setup);
    return (
      <StepGuide
        source={of}
        setup={value}
        refs={refs}
        onChange={(next) => {
          latest.setup = next;
          setValue(next);
        }}
        onNone={() => {
          latest.isDone = true;
        }}
        noneLabel="Ohne Programm weiter"
      />
    );
  }
  renderPart(<Holder />);
  return latest;
}

const user = () => userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const posts = (calls: Call[], path: string) =>
  calls.filter((call) => call.method === 'POST' && call.path === path);

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('where the programme comes from', () => {
  it('offers what is there, an own address and none; TV7 EPG only with the hint', async () => {
    server();
    renderStep(empty);
    const group = await screen.findByRole('radiogroup', { name: 'Programm' });
    expect(within(group).getAllByRole('radio')).toHaveLength(3);
    expect(within(group).queryByText('TV7 EPG')).toBeNull();
    // Nothing is preselected: nobody chose yet.
    for (const radio of within(group).getAllByRole('radio')) expect(radio).not.toBeChecked();
    await user().click(screen.getByRole('button', { name: 'Laden und zuordnen' }));
    expect(await screen.findByText('Wähle, woher das Programm kommt.')).toBeVisible();
  });

  it('takes a source that is there', async () => {
    const { calls } = server();
    const latest = renderStep(empty);
    const events = user();
    await events.click(await screen.findByRole('radio', { name: /Mein Programm/ }));
    await events.click(screen.getByRole('button', { name: 'Laden und zuordnen' }));
    await waitFor(() => expect(latest.setup.guide).toEqual({ kind: 'source', sourceId: 3 }));
    await waitFor(() => expect(posts(calls, '/admin/live/epg/sources/3/refresh')).toHaveLength(0));
  });

  it('adds TV7 EPG through the hint alone, without an address', async () => {
    const { calls } = server(
      {},
      { 'POST /admin/live/sources': () => json({ ...source, id: 9, kind: 'guide' }, 201) },
    );
    const latest = renderStep(empty, { ...source, guideHint: 'tv7' });
    const events = user();
    await events.click(await screen.findByRole('radio', { name: /TV7 EPG/ }));
    await events.click(screen.getByRole('button', { name: 'Laden und zuordnen' }));
    await waitFor(() => expect(latest.setup.guide).toEqual({ kind: 'source', sourceId: 9 }));
    expect(posts(calls, '/admin/live/sources')[0]?.body).toEqual({
      name: 'TV7 EPG',
      guideHint: 'tv7',
    });
    expect(posts(calls, '/admin/live/epg/sources/9/refresh')).toHaveLength(1);
  });

  it('takes a source it made although its first load fails, and makes no second one', async () => {
    const { calls } = server(
      { sources: [] },
      {
        'POST /admin/live/sources': () => json({ ...source, id: 50, kind: 'guide' }, 201),
        'POST /admin/live/epg/sources/*/refresh': () => problem(500, 'internal'),
      },
    );
    const latest = renderStep(empty, { ...source, guideHint: 'tv7' });
    const events = user();
    await events.click(await screen.findByRole('radio', { name: /TV7 EPG/ }));
    await events.click(screen.getByRole('button', { name: 'Laden und zuordnen' }));
    await waitFor(() => expect(latest.setup.guide).toEqual({ kind: 'source', sourceId: 50 }));
    expect(posts(calls, '/admin/live/sources')).toHaveLength(1);
  });

  it('refuses an address of channels at its field and creates nothing', async () => {
    const { calls } = server(
      {},
      { 'POST /admin/live/sources/probe': () => json({ kind: 'list', localRead: false }) },
    );
    const latest = renderStep(empty);
    const events = user();
    await events.click(await screen.findByRole('radio', { name: /Eigene Programmquelle/ }));
    const field = screen.getByRole('textbox', { name: /Link zur Programmquelle/ });
    await events.type(field, 'https://list.example/x.m3u');
    await events.click(screen.getByRole('button', { name: 'Laden und zuordnen' }));
    expect(await screen.findByText('Unter diesem Link liegen keine Programmdaten.')).toBeVisible();
    await waitFor(() => expect(field).toHaveAttribute('aria-invalid', 'true'));
    expect(posts(calls, '/admin/live/sources')).toHaveLength(0);
    expect(latest.setup.guide).toBeUndefined();
  });

  it('goes straight on without a programme and forgets the mappings', async () => {
    server();
    const latest = renderStep({ ...empty, mappings: [{ ref: { entryId: 1 } }] });
    const events = user();
    await events.click(await screen.findByRole('radio', { name: /Ohne Programm/ }));
    await events.click(screen.getByRole('button', { name: 'Ohne Programm weiter' }));
    await waitFor(() => expect(latest.setup.guide).toEqual({ kind: 'none' }));
    expect(latest.setup.mappings).toEqual([]);
    expect(latest.isDone).toBe(true);
    expect(await screen.findByRole('button', { name: 'Andere Programmquelle' })).toBeVisible();
  });
});

describe('the summary and the suggestions', () => {
  it('says the sum first and takes the pin along with the draft', async () => {
    server();
    const latest = renderStep(chosen);
    expect(await screen.findByText('2 von 5 Kanälen haben ein Programm')).toBeVisible();
    expect(screen.getByRole('heading', { name: 'Bitte kurz prüfen (2)' })).toBeVisible();
    expect(await screen.findByText(/^Jetzt: Tagesschau/)).toBeVisible();
    expect(screen.getAllByText('Gerade keine Sendung gemeldet')[0]).toBeVisible();
    expect(
      screen.getByRole('heading', { name: 'Nicht in dieser Programmquelle (1)' }),
    ).toBeVisible();
    await waitFor(() =>
      expect(latest.setup.mappings).toEqual([
        {
          ref: { entryId: 2 },
          epgSourceId: 3,
          epgChannelId: 'zwei',
          epgName: 'Zwei CH',
          pinned: true,
        },
      ]),
    );
  });

  it('confirms one, says it, and puts the focus on the next', async () => {
    server();
    const latest = renderStep(chosen);
    await user().click(await screen.findByRole('button', { name: 'Stimmt: Drei ist Drei Plus' }));
    expect(await screen.findByText('Drei bekommt das Programm von Drei Plus.')).toBeVisible();
    expect(screen.getByText('3 von 5 Kanälen haben ein Programm')).toBeVisible();
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Stimmt: Vier ist Vier TV' })).toHaveFocus(),
    );
    expect(latest.setup.mappings).toContainEqual({
      ref: { entryId: 3 },
      epgSourceId: 3,
      epgChannelId: 'drei',
      epgName: 'Drei Plus',
    });
    await user().keyboard('{Enter}');
    await waitFor(() =>
      expect(screen.getByRole('heading', { name: 'Nichts zu prüfen' })).toHaveFocus(),
    );
  });

  it('confirms all at once', async () => {
    server();
    renderStep(chosen);
    await user().click(await screen.findByRole('button', { name: 'Alle 2 bestätigen' }));
    expect(await screen.findByText('2 Vorschläge übernommen.')).toBeVisible();
    expect(screen.getByText('4 von 5 Kanälen haben ein Programm')).toBeVisible();
  });

  it('takes back what was confirmed at once, and nothing else', async () => {
    server();
    const latest = renderStep(chosen);
    const events = user();
    await events.click(await screen.findByRole('button', { name: 'Alle 2 bestätigen' }));
    expect(screen.getByRole('button', { name: /^Von dir bestätigt/ })).toBeVisible();
    expect(screen.queryByRole('button', { name: /^Von Hand geändert/ })).toBeNull();
    expect(screen.queryByText(/noch offen/)).toBeNull();
    await events.click(screen.getByRole('button', { name: 'Rückgängig' }));
    expect(await screen.findByRole('button', { name: 'Alle 2 bestätigen' })).toBeVisible();
    expect(
      screen.getByText('2 Vorschläge noch offen. Du kannst sie auch später prüfen.'),
    ).toBeVisible();
    // The server's own hit of the second channel keeps its pin.
    expect(latest.setup.mappings.map((entry) => entry.ref.entryId)).toEqual([2]);
  });

  it('puts the sentence in the singular for one channel with a programme', async () => {
    server({
      answer: {
        matches: [match(1, { mode: 'name', hit: target('eins', 'Eins') })],
        loading: false,
        needsLoad: false,
      },
    });
    renderStep(chosen);
    expect(await screen.findByText('1 von 5 Kanälen hat ein Programm')).toBeVisible();
  });

  it('corrects by hand with a search', async () => {
    server(
      {},
      {
        'GET /admin/live/epg/channels': () =>
          json({ channels: [{ sourceId: 3, sourceName: 'x', id: 'f5', name: 'Fünf Gold' }] }),
      },
    );
    const latest = renderStep(chosen);
    const events = user();
    await events.click(await screen.findByRole('button', { name: 'Programm für Fünf auswählen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Programm für Fünf' });
    await events.type(within(dialog).getByRole('textbox'), 'gold');
    await advance(1_000);
    await events.click(await within(dialog).findByRole('radio', { name: /Fünf Gold/ }));
    await events.click(within(dialog).getByRole('button', { name: 'Übernehmen' }));
    expect(await screen.findByText('Fünf bekommt das Programm von Fünf Gold.')).toBeVisible();
    expect(latest.setup.mappings).toContainEqual({
      ref: { entryId: 5 },
      epgSourceId: 3,
      epgChannelId: 'f5',
      epgName: 'Fünf Gold',
    });
  });

  it('leaves a channel without a programme on purpose', async () => {
    server();
    const latest = renderStep(chosen);
    const events = user();
    await events.click(await screen.findByRole('button', { name: 'Programm für Vier ändern' }));
    const dialog = await screen.findByRole('dialog', { name: 'Programm für Vier' });
    await events.click(within(dialog).getByRole('button', { name: 'Ohne Programm lassen' }));
    expect(await screen.findByText('Vier bleibt ohne Programm.')).toBeVisible();
    expect(latest.setup.mappings).toContainEqual({ ref: { entryId: 4 } });
    expect(screen.getByText('2 von 5 Kanälen haben ein Programm')).toBeVisible();
  });

  it('keeps choices by hand and drops the pins for another programme source', async () => {
    server({ sources: [guide(), guide({ id: 4, name: 'Anderes' })] });
    const latest = renderStep(chosen);
    const events = user();
    await events.click(await screen.findByRole('button', { name: 'Stimmt: Vier ist Vier TV' }));
    await events.click(screen.getByRole('button', { name: 'Andere Programmquelle' }));
    await events.click(await screen.findByRole('radio', { name: /Anderes/ }));
    await events.click(screen.getByRole('button', { name: 'Laden und zuordnen' }));
    await waitFor(() => expect(latest.setup.guide?.sourceId).toBe(4));
    expect(latest.setup.mappings.filter((entry) => entry.ref.entryId === 4)).toHaveLength(1);
  });

  it('tells pins from choices by hand also while a reload knows no matches', async () => {
    const { state } = server({
      sources: [guide(), guide({ id: 4, name: 'Anderes' })],
      answer: { matches: [], loading: true, needsLoad: false },
    });
    const latest = renderStep({
      ...chosen,
      mappings: [
        { ref: { entryId: 2 }, epgSourceId: 3, epgChannelId: 'zwei', pinned: true },
        { ref: { entryId: 4 } },
        { ref: { entryId: 5 }, epgSourceId: 3, epgChannelId: 'von-hand' },
      ],
    });
    const events = user();
    await events.click(await screen.findByRole('button', { name: 'Andere Programmquelle' }));
    await events.click(await screen.findByRole('radio', { name: /Anderes/ }));
    state.answer = { matches: [], loading: false, needsLoad: false };
    await events.click(screen.getByRole('button', { name: 'Laden und zuordnen' }));
    await waitFor(() => expect(latest.setup.guide?.sourceId).toBe(4));
    expect(latest.setup.mappings).toEqual([
      { ref: { entryId: 4 } },
      { ref: { entryId: 5 }, epgSourceId: 3, epgChannelId: 'von-hand' },
    ]);
  });

  it('says when more channels leave than the preview can count', async () => {
    const { calls } = server();
    renderPart(
      <StepGuide
        source={source}
        setup={chosen}
        refs={refs}
        removed={Array.from({ length: 5001 }, (_, n) => ({ entryId: 100 + n }))}
        onChange={() => undefined}
        onNone={() => undefined}
        noneLabel="Ohne Programm weiter"
      />,
    );
    expect(await screen.findByText(/^Du nimmst mehr als 5.?000 Kanäle heraus/)).toBeVisible();
    const [asked] = posts(calls, '/admin/live/epg/match');
    expect((asked?.body as { removed: unknown[] }).removed).toHaveLength(5000);
  });
});

describe('loading', () => {
  it('asks once for a load when the server knows no programmes, and follows it', async () => {
    const { state, calls } = server(
      { answer: { matches: [], loading: false, needsLoad: true } },
      {
        'POST /admin/live/epg/refresh': () => {
          state.answer = { matches: [], loading: true, needsLoad: false };
          state.sources = [guide({ load: 'running', progress: 40 })];
          return new Response(null, { status: 202 });
        },
      },
    );
    renderStep(chosen);
    await waitFor(() => expect(posts(calls, '/admin/live/epg/refresh')).toHaveLength(1));
    expect(
      await screen.findByText('Das Programm wird geladen und deinen 5 Kanälen zugeordnet …'),
    ).toBeVisible();
    expect(screen.getByText(/Du kannst trotzdem weitergehen/)).toBeVisible();
    state.answer = { matches, loading: false, needsLoad: false };
    await advance(2_000);
    expect(await screen.findByText('2 von 5 Kanälen haben ein Programm')).toBeVisible();
    expect(posts(calls, '/admin/live/epg/refresh')).toHaveLength(1);
  });

  it('names a failed load, loads again on demand, and goes on meanwhile', async () => {
    const { calls } = server({
      sources: [
        guide({
          lastFetch: { at: '2026-12-22T08:00:00Z', result: 'failed', problem: 'timeout' },
        }),
      ],
    });
    renderStep(chosen);
    expect(await screen.findByText('Das Programm liess sich nicht laden')).toBeVisible();
    expect(screen.getByText(/Du kannst trotzdem weitergehen/)).toBeVisible();
    await user().click(screen.getByRole('button', { name: 'Nochmals laden' }));
    await waitFor(() => expect(posts(calls, '/admin/live/epg/sources/3/refresh')).toHaveLength(1));
  });

  it('shows a failed matching with a way to another source', async () => {
    server({}, { 'POST /admin/live/epg/match': () => problem(500, 'internal') });
    renderStep(chosen);
    expect(await screen.findByRole('alert')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Erneut versuchen' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'Andere Programmquelle' })).toBeVisible();
  });
});
