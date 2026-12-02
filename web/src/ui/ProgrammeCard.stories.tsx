import type { Meta, StoryObj } from '@storybook/react-vite';
import type { ComponentProps } from 'react';
import { ProgrammeCard } from './ProgrammeCard';

// Made-up programmes, the channel's initials instead of a logo (concept 28, 14 section 0.1).
const base: ComponentProps<typeof ProgrammeCard> = {
  title: 'Beispielshow',
  channel: { number: 1, name: 'Testkanal Eins' },
  time: '20:10–22:00',
  progress: 40,
  actionLabel: 'Einschalten',
  href: '/live/watch/1',
};

const meta = {
  title: 'UI/ProgrammeCard',
  component: ProgrammeCard,
  args: base,
  decorators: [
    (Story) => (
      <div style={{ width: '16rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof ProgrammeCard>;

export default meta;
type Story = StoryObj<typeof meta>;

/** «Jetzt im Fernsehen»: running, with its progress; the channel's logo stands in for a picture. */
export const Now: Story = {};

/** «Gleich im Fernsehen»: the start instead of the progress; a press opens the details. */
export const Upcoming: Story = {
  args: { time: 'ab 21:45', progress: undefined, actionLabel: 'Details' },
};

/** On a channel whose sources are off (contract 1.54.0): as not allowed, the picture dimmed. */
export const SourceOff: Story = {
  args: {
    progress: undefined,
    actionLabel: 'Details',
    status: {
      kind: 'sourceOff',
      label: 'Ausgeschaltet',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

/** On a channel that is not allowed yet: neither progress nor «running», the time stays. */
export const NotPermitted: Story = {
  args: {
    progress: undefined,
    actionLabel: 'Details',
    status: {
      kind: 'notPermitted',
      label: 'Noch nicht freigegeben',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

export const Focused: Story = { tags: ['press:Tab'] };

/** Stage 5, a recording (LS-08): how far it was watched, its badges and its retention. */
export const Recording: Story = {
  args: {
    title: 'Testsendung Alpha',
    time: 'So., 22.11. · 1 Std. 42 Min. · 5,8 GB',
    progress: 35,
    actionLabel: 'Details',
    href: '/live/recordings/01JD0000000000000000000001',
    badges: [{ text: 'Unvollständig', tone: 'warning' }],
    note: 'Wird am 27.12. gelöscht',
  },
};

/** Stage 5, a recording being written: the dot on the picture, its progress in the record colour. */
export const RecordingWriting: Story = {
  args: {
    title: 'Testsendung Beta',
    time: 'Nimmt auf seit 20:12 · bis 21:55 · 1,2 GB bisher',
    progress: 40,
    writing: 'Nimmt auf',
    actionLabel: 'Details',
    href: '/live/recordings/01JD0000000000000000000002',
    note: 'Behalten, bis du löschst',
  },
};

/** Stage 5, LS-08 «Auswählen»: the card is a check box, the chosen one framed. */
export const RecordingSelected: Story = {
  args: {
    ...Recording.args,
    actionLabel: 'auswählen',
    selection: { selected: true, onToggle: () => undefined },
  },
};
