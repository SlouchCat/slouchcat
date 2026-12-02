import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { GuideGrid, type GuideCell, type GuideFocus, type GuideRow } from './GuideGrid';

// Made-up channels and programmes (concept 28, 14 section 0.1); a fixed clock, 20:41 local time,
// so the screenshot never moves. Initials instead of logos.

const day = new Date(2026, 10, 28);
const at = (hours: number, minutes = 0) =>
  new Date(day.getFullYear(), day.getMonth(), day.getDate(), hours, minutes).getTime();
const NOW = at(20, 41);
const FROM = at(20);
const TO = at(23);
const time = (ms: number) =>
  new Intl.DateTimeFormat('de-CH', { hour: '2-digit', minute: '2-digit' }).format(ms);

function cell(channel: string, title: string, start: number, stop: number, reminder = false) {
  const state = stop <= NOW ? 'past' : start <= NOW ? 'live' : 'upcoming';
  return {
    key: `${channel}-${start}`,
    start,
    stop,
    title,
    time: time(start),
    label: `${channel}, ${title}, ${time(start)} bis ${time(stop)}${state === 'live' ? ', läuft' : ''}`,
    state,
    progress: state === 'live' ? ((NOW - start) / (stop - start)) * 100 : undefined,
    reminder,
  } satisfies GuideCell;
}

const rows: GuideRow[] = [
  {
    key: '1',
    number: 1,
    name: 'Testkanal Eins',
    watchHref: '/live/watch/1',
    watchLabel: 'einschalten',
    cells: [
      cell('Testkanal Eins', 'Nachrichten', at(19, 30), at(20, 10)),
      cell('Testkanal Eins', 'Beispielshow', at(20, 10), at(22)),
      cell('Testkanal Eins', 'Spätnachrichten', at(22), at(22, 15)),
      cell('Testkanal Eins', 'Sport am Abend', at(22, 15), at(23, 30), true),
    ],
  },
  {
    key: '2',
    number: 2,
    name: 'Testkanal Zwei',
    watchHref: '/live/watch/2',
    watchLabel: 'einschalten',
    cells: [
      cell('Testkanal Zwei', 'Eishockey: Beispiel – Muster', at(19), at(21, 45)),
      cell('Testkanal Zwei', 'Sport aktuell', at(21, 45), at(22, 15), true),
      cell('Testkanal Zwei', 'Der Beispielfilm', at(22, 15), at(24, 35)),
    ],
  },
  {
    key: '17',
    number: 17,
    name: 'Testkanal Lücke',
    watchHref: '/live/watch/17',
    watchLabel: 'einschalten',
    cells: [
      cell('Testkanal Lücke', 'Der Tag', at(19, 30), at(20)),
      {
        key: 'gap-17',
        start: at(20),
        stop: TO,
        title: 'Keine Programmdaten',
        label: 'Testkanal Lücke, Keine Programmdaten',
        state: 'gap',
      },
    ],
  },
  {
    key: '7',
    number: 7,
    name: 'Testkanal ohne Daten',
    watchHref: '/live/watch/7',
    watchLabel: 'einschalten',
    cells: [
      {
        key: 'gap-7',
        start: FROM,
        stop: TO,
        title: 'Keine Programmdaten · Sender läuft trotzdem',
        label: 'Testkanal ohne Daten, Keine Programmdaten · Sender läuft trotzdem',
        state: 'gap',
      },
    ],
  },
  {
    key: '8',
    number: 8,
    name: 'Testkanal lädt',
    watchHref: '/live/watch/8',
    watchLabel: 'einschalten',
  },
];

/** The same channels: one is not allowed yet (its running programme looks like a coming one). */
const rowsWithStatus: GuideRow[] = rows.slice(0, 3).map((row) => {
  if (row.key === '2') {
    return {
      ...row,
      status: {
        kind: 'notPermitted',
        label: 'Noch nicht freigegeben',
        text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
      },
      cells: row.cells?.map((cell) => ({ ...cell, blocked: true, progress: undefined })),
    };
  }
  return row.key === '17'
    ? {
        ...row,
        status: { kind: 'disturbed', label: 'Gestört', text: 'Gerade nicht erreichbar' },
      }
    : row;
});

function Guide({ rows: shown = rows }: { rows?: GuideRow[] }) {
  const [focus, setFocus] = useState<GuideFocus | null>({ row: '1', at: NOW });
  return (
    <GuideGrid
      label="Programm"
      channelsLabel="Sender"
      rows={shown}
      from={FROM}
      to={TO}
      now={NOW}
      nowLabel={time(NOW)}
      formatTime={time}
      focus={focus}
      onFocusChange={setFocus}
      onOpen={() => undefined}
      onWatch={() => undefined}
      onCommand={() => undefined}
    />
  );
}

const meta = {
  title: 'UI/GuideGrid',
  component: Guide,
  decorators: [
    (Story) => (
      <div style={{ width: '60rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof Guide>;

export default meta;
type Story = StoryObj<typeof meta>;

/** The guide at 20:41: past, running and coming programmes, a gap, a channel without data. */
export const Default: Story = {};

/** The roving focus: Tab lands on the running programme of the first channel, ↓ keeps the time. */
export const Focused: Story = { tags: ['press:Tab+ArrowDown'] };

/** A channel that is not allowed yet and one that is disturbed: the status under the name. */
export const WithStatus: Story = { args: { rows: rowsWithStatus } };

/** A channel whose sources are off (contract 1.54.0): its logo dimmed, nothing runs on it. */
export const SourceOff: Story = {
  args: {
    rows: rowsWithStatus.map((row) =>
      row.status?.kind === 'notPermitted'
        ? { ...row, status: { ...row.status, kind: 'sourceOff', label: 'Ausgeschaltet' } }
        : row,
    ),
  },
};
