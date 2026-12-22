import type { Meta, StoryObj } from '@storybook/react-vite';
import type { ReactNode } from 'react';
import { BulkBar, BulkDock, type BulkAction } from './BulkBar';

const nf = new Intl.NumberFormat('de-CH');

const actions: BulkAction[] = [
  { key: 'on', label: 'Einschalten' },
  { key: 'off', label: 'Ausschalten' },
  { key: 'addGroup', label: 'In Kanalliste …', shortLabel: 'In Kanalliste' },
  { key: 'removeGroup', label: 'Aus Kanalliste …', shortLabel: 'Aus Kanalliste' },
  { key: 'warmOn', label: 'Bereithalten' },
  { key: 'warmOff', label: 'Nicht bereithalten' },
  { key: 'number', label: 'Nummerieren …', shortLabel: 'Nummerieren' },
  { key: 'guide', label: 'Programmdaten …', shortLabel: 'Programmdaten' },
  { key: 'remove', label: 'Aus dem Fernsehen nehmen …', variant: 'dangerQuiet' },
];

const meta = {
  title: 'UI/BulkBar',
  component: BulkBar,
  args: {
    label: 'Aktionen für die Auswahl',
    countLabel: `${nf.format(100)} ausgewählt`,
    selectAll: { label: `Alle ${nf.format(24903)} Treffer auswählen`, onPress: () => undefined },
    clear: { label: 'Auswahl aufheben', onPress: () => undefined },
    closeLabel: 'Schliessen',
    actions,
    onAction: () => undefined,
    pickLabel: 'Aktion',
    runLabel: 'Ausführen',
  },
  decorators: [
    (Story) => (
      <div style={{ maxWidth: '64rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof BulkBar>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Every loaded row chosen: «Alle 24'903 Treffer auswählen» is offered. */
export const LoadedRowsChosen: Story = {};

/** All hits of the filter, minus three dropped by hand. */
export const AllHits: Story = {
  args: {
    countLabel: `${nf.format(24900)} ausgewählt`,
    note: 'Alle Treffer dieses Filters, ohne 3 abgewählte.',
    selectAll: undefined,
  },
};

/** After a filter change: the line says how many fell out. */
export const AfterFilterChange: Story = {
  args: {
    countLabel: `${nf.format(1969)} ausgewählt`,
    selectAll: undefined,
    info: `${nf.format(1342)} ausgewählte Kanäle passen nicht zum neuen Filter und sind abgewählt; ${nf.format(1969)} bleiben ausgewählt.`,
  },
};

/** A refused bulk action: it stays in the bar until «Schliessen». */
export const WithRefusal: Story = {
  args: {
    countLabel: `${nf.format(12)} ausgewählt`,
    selectAll: undefined,
    refusal: {
      title: 'Bereithalten abgelehnt.',
      text: '«Kabel Haus» hat 4 Empfangsplätze, also höchstens 3 bereitgehaltene Kanäle; sie sind vergeben.',
    },
  },
};

/** Narrow (below 640 px of its own width): a select with «Ausführen». */
export const Narrow: Story = {
  decorators: [
    (Story) => (
      <div style={{ width: '22rem' }}>
        <Story />
      </div>
    ),
  ],
};

/** Rows that scroll past a dock at the end of the list, in a frame of 22rem × 30rem scrolled down. */
function ScrolledList({ children }: { children: ReactNode }) {
  return (
    <div
      style={{ width: '22rem', height: '30rem', overflow: 'auto' }}
      ref={(node) => {
        if (node) node.scrollTop = 600;
      }}
    >
      {Array.from({ length: 40 }, (_, index) => (
        <p key={index} style={{ margin: 0, padding: 'var(--sc-space-3)' }}>
          {`E2E Kanal ${String(index + 1).padStart(3, '0')}`}
        </p>
      ))}
      {children}
    </div>
  );
}

/**
 * Narrow and scrolled: the compact bar in its dock sticks at the bottom of the frame (decision of
 * 17 December 2026, like the draft bar), above the rows that scroll under it.
 */
export const NarrowSticky: Story = {
  args: {
    countLabel: `${nf.format(300)} ausgewählt`,
    note: 'Alle Treffer dieses Filters.',
    selectAll: undefined,
  },
  decorators: [
    (Story) => (
      <ScrolledList>
        <BulkDock>
          <Story />
        </BulkDock>
      </ScrolledList>
    ),
  ],
};

/** No selection left: the dock keeps the quiet line «Auswahl aufgehoben …» in the bar's place. */
export const SelectionLifted: Story = {
  render: () => (
    <ScrolledList>
      <BulkDock
        note={`${nf.format(12)} ausgewählte Kanäle passen nicht zum neuen Filter; die Auswahl ist aufgehoben.`}
        closeLabel="Schliessen"
        onCloseNote={() => undefined}
      />
    </ScrolledList>
  ),
};

/**
 * A message while rows stay chosen (round 5b): it stands above the bar as a line of the dock, in
 * the look of the quiet line, with «Schliessen»; the bar keeps its place at the bottom.
 */
export const ResultAboveBar: Story = {
  args: {
    countLabel: `${nf.format(3)} ausgewählt`,
    selectAll: undefined,
  },
  render: (args) => (
    <ScrolledList>
      <BulkDock
        note="1 Kanal in E2E Sport aufgenommen."
        noteKey={1}
        closeLabel="Schliessen"
        onCloseNote={() => undefined}
      >
        <BulkBar {...args} />
      </BulkDock>
    </ScrolledList>
  ),
};

/** The focus ring on the first action. */
export const Focused: Story = { tags: ['press:Tab+Tab+Tab'] };

/** In the administration's density. */
export const Compact: Story = { globals: { density: 'compact' } };
