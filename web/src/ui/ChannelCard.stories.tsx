import type { Meta, StoryObj } from '@storybook/react-vite';
import type { ComponentProps } from 'react';
import { ChannelCard } from './ChannelCard';

const noop = () => undefined;

const base: ComponentProps<typeof ChannelCard> = {
  number: 2,
  name: 'Testkanal Zwei',
  caption: 'Keine Programmdaten',
  watchLabel: '2 Testkanal Zwei einschalten',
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
  args: { disturbed: { label: 'Gestört', text: 'Gerade nicht erreichbar' } },
};

export const Focused: Story = { tags: ['press:Tab'] };
