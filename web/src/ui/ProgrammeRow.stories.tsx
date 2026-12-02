import type { Meta, StoryObj } from '@storybook/react-vite';
import type { ComponentProps } from 'react';
import { Button } from './Button';
import { ProgrammeRow } from './ProgrammeRow';

// Made-up programmes on made-up channels, initials instead of logos (concept 28, 14 section 0.1).
const base: ComponentProps<typeof ProgrammeRow> = {
  time: '20:15–21:45',
  title: 'Beispielkrimi',
  subtitle: 'Die erfundene Folge',
  meta: 'Krimi · Neu',
  href: '/live/programs/2-1764357300000-0a1b2c3d',
};

const meta = {
  title: 'UI/ProgrammeRow',
  component: ProgrammeRow,
  args: base,
  decorators: [
    (Story) => (
      <div style={{ width: '56rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof ProgrammeRow>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** In the search and the further airings: with the channel, a reminder and its buttons. */
export const WithChannel: Story = {
  args: {
    channel: { number: 2, name: 'Testkanal Zwei' },
    reminder: 'Erinnert 5 Min. vorher',
    actions: (
      <Button variant="ghost" size="sm" icon="reminder">
        Erinnerung ändern
      </Button>
    ),
  },
};

/** On a channel whose sources are off (contract 1.54.0): its logo dimmed, the status beside. */
export const SourceOff: Story = {
  args: {
    channel: { number: 2, name: 'Testkanal Zwei' },
    status: {
      kind: 'sourceOff',
      label: 'Ausgeschaltet',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

/** On a channel that is not allowed yet: the status takes a line of its own. */
export const NotPermitted: Story = {
  args: {
    channel: { number: 2, name: 'Testkanal Zwei' },
    status: {
      kind: 'notPermitted',
      label: 'Noch nicht freigegeben',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
    actions: (
      <Button variant="ghost" size="sm" icon="reminder">
        Erinnern
      </Button>
    ),
  },
};

/** The day of a channel that is not allowed yet: what is on is marked, nothing «läuft». */
export const OnNotPermitted: Story = {
  args: {
    state: 'live',
    stateText: 'Jetzt',
    status: {
      kind: 'notPermitted',
      label: 'Noch nicht freigegeben',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

/** A coming one there: the sign and the word, the rest is spoken. */
export const ComingNotPermitted: Story = {
  args: {
    statusMark: {
      kind: 'notPermitted',
      label: 'Noch nicht freigegeben',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

/** Running now: the ground of the guide's running cell and the progress. */
export const Live: Story = {
  args: {
    state: 'live',
    stateText: 'Läuft · noch 64 Min.',
    progress: { value: 30, label: 'Läuft, 30 %' },
  },
};

/** Over: the ground darker, the text stays bright. */
export const Past: Story = { args: { state: 'past', stateText: 'Vorbei' } };

/** A stretch without programme data (LS-15): no link. */
export const Gap: Story = {
  args: {
    time: '20:00–24:00',
    title: 'Keine Programmdaten',
    subtitle: undefined,
    meta: undefined,
    href: undefined,
  },
};

export const Focused: Story = { tags: ['press:Tab'] };
