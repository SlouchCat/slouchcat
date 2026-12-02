import type { Meta, StoryObj } from '@storybook/react-vite';
import type { ComponentProps } from 'react';
import { ChannelRow } from './ChannelRow';

const noop = () => undefined;

// Made-up channels, initials instead of logos (concept 28, 14 section 0.1).
const base: ComponentProps<typeof ChannelRow> = {
  number: 3,
  name: 'Testkanal Info',
  caption: 'Keine Programmdaten',
  actionLabel: 'Einschalten',
  href: '/live/watch/3',
  favorite: { pressed: false, label: 'Testkanal Info zu Meine Sender', onPress: noop },
};

const meta = {
  title: 'UI/ChannelRow',
  component: ChannelRow,
  args: base,
  decorators: [
    (Story) => (
      <ul style={{ width: '44rem', listStyle: 'none', margin: 0, padding: 0 }}>
        <li>
          <Story />
        </li>
      </ul>
    ),
  ],
} satisfies Meta<typeof ChannelRow>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** A favourite: the heart is filled. */
export const Favorite: Story = {
  args: { favorite: { pressed: true, label: 'Testkanal Info aus Meine Sender', onPress: noop } },
};

/** The server reports the channel disturbed; it stays visible and can be tuned (LS-02). */
export const Disturbed: Story = {
  args: { status: { kind: 'disturbed', label: 'Gestört', text: 'Gerade nicht erreichbar' } },
};

/** Every source is off (contract 1.54.0): the word, who can change it, the logo dimmed. */
export const SourceOff: Story = {
  args: {
    status: {
      kind: 'sourceOff',
      label: 'Ausgeschaltet',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

/** A missing confirmation, not an outage (contract 1.50.0): a lock, no warning colour. */
export const NotPermitted: Story = {
  args: {
    status: {
      kind: 'notPermitted',
      label: 'Noch nicht freigegeben',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

/** A channel without a number comes at the end of the list. */
export const WithoutNumber: Story = {
  args: { number: undefined, name: 'Beispiel Regional', caption: 'Keine Programmdaten · Nur Ton' },
};

/** In the player's channel list: compact, a button, the channel that plays marked. */
export const CurrentCompact: Story = {
  args: {
    href: undefined,
    onWatch: noop,
    favorite: undefined,
    variant: 'compact',
    current: { label: 'Läuft gerade' },
  },
};

/** Stage 2: what runs now and next, with the progress of the running programme. */
export const WithProgramme: Story = {
  args: {
    caption: 'Jetzt 20:10–22:00 Beispielshow · Danach 22:00 Nachrichten',
    progress: { value: 40, label: 'Läuft, 40 %' },
  },
};

export const Focused: Story = { tags: ['press:Tab'] };
