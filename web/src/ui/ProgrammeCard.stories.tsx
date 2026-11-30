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
