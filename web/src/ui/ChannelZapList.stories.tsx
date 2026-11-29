import type { Meta, StoryObj } from '@storybook/react-vite';
import { ChannelZapList } from './ChannelZapList';

const noop = () => undefined;

const channels = [
  { id: 1, number: 1, name: 'Testkanal Eins', caption: 'Schweiz · Deutsch' },
  { id: 2, number: 2, name: 'Testkanal Zwei', caption: 'Schweiz · Deutsch · Sport' },
  { id: 3, number: 3, name: 'Testkanal Info', caption: 'Schweiz · Deutsch · Nachrichten' },
  { id: 10, number: 10, name: 'Beispiel Erstes', caption: 'Deutschland · Deutsch' },
  { id: 13, number: 13, name: 'Kultur Beispiel', caption: 'Deutschland · Französisch · Kultur' },
].map((channel) => ({ ...channel, watchLabel: `${channel.number} ${channel.name} einschalten` }));

const meta = {
  title: 'UI/ChannelZapList',
  component: ChannelZapList,
  args: {
    label: 'Senderliste',
    title: 'Liste: Alle Sender',
    channels,
    currentId: 2,
    currentLabel: 'Läuft gerade',
    emptyText: 'Diese Liste hat keine Sender.',
    onChoose: noop,
    onClose: noop,
  },
  decorators: [
    (Story) => (
      <div style={{ height: '32rem', display: 'flex' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof ChannelZapList>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Opens on the channel that plays (it has the focus). */
export const Default: Story = {};

export const Empty: Story = { args: { title: 'Liste: Meine Sender', channels: [] } };
