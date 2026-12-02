import type { Meta, StoryObj } from '@storybook/react-vite';
import type { ComponentProps } from 'react';
import { ChannelCard } from './ChannelCard';

const noop = () => undefined;

const base: ComponentProps<typeof ChannelCard> = {
  number: 2,
  name: 'Testkanal Zwei',
  caption: 'Keine Programmdaten',
  actionLabel: 'Einschalten',
  href: '/live/watch/2',
  favorite: { pressed: false, label: 'Testkanal Zwei zu Meine Sender', onPress: noop },
};

const meta = {
  title: 'UI/ChannelCard',
  component: ChannelCard,
  args: base,
  decorators: [
    (Story) => (
      <div style={{ width: '14rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof ChannelCard>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const Favorite: Story = {
  args: { favorite: { pressed: true, label: 'Testkanal Zwei aus Meine Sender', onPress: noop } },
};

/** The server reports it disturbed (concept 28, 14 section 3.2). */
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

/** Stage 2: the title running now with its progress (LS-01 «Zuletzt gesehen»). */
export const WithProgramme: Story = {
  args: { caption: 'Beispielshow', progress: { value: 40, label: 'Läuft, 40 %' } },
};

export const Focused: Story = { tags: ['press:Tab'] };
