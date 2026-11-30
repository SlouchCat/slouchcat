import type { Meta, StoryObj } from '@storybook/react-vite';
import { ChannelZapList, type ZapChannel } from './ChannelZapList';

const noop = () => undefined;

const disturbed: ZapChannel['status'] = {
  kind: 'disturbed',
  label: 'Gestört',
  text: 'Gerade nicht erreichbar',
};

// Made-up channels with initials (concept 28, 14 section 0.1); no programme data before stage 2.
const channels = [
  { id: 1, number: 1, name: 'Testkanal Eins' },
  { id: 2, number: 2, name: 'Testkanal Zwei' },
  { id: 3, number: 3, name: 'Testkanal Info', status: disturbed },
  { id: 10, number: 10, name: 'Beispiel Erstes' },
  { id: 13, number: 13, name: 'Kultur Beispiel' },
].map((channel) => ({
  ...channel,
  caption: 'Keine Programmdaten',
  actionLabel: 'Einschalten',
}));

const meta = {
  title: 'UI/ChannelZapList',
  component: ChannelZapList,
  args: {
    label: 'Senderliste',
    title: 'Senderliste',
    closeLabel: 'Schliessen',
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

export const Empty: Story = { args: { channels: [] } };
