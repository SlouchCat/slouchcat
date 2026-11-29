import type { Meta, StoryObj } from '@storybook/react-vite';
import { ChannelNumberEntry } from './ChannelNumberEntry';

const meta = {
  title: 'UI/ChannelNumberEntry',
  component: ChannelNumberEntry,
  args: { digits: '1', label: 'Sendernummer', preview: '1 Testkanal Eins' },
} satisfies Meta<typeof ChannelNumberEntry>;

export default meta;
type Story = StoryObj<typeof meta>;

/** The first digit with the channel it names so far (concept 28, 14 section 4.8). */
export const Typing: Story = {};

export const Match: Story = { args: { digits: '12', preview: '12 Kultur Beispiel' } };

export const NoChannel: Story = {
  args: { digits: '812', preview: 'Kein Sender mit Nummer 812', missing: true },
};
