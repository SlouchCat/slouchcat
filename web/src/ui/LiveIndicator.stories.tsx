import type { Meta, StoryObj } from '@storybook/react-vite';
import { LiveIndicator, LiveShiftIndicator } from './LiveIndicator';

const meta = {
  title: 'UI/LiveIndicator',
  component: LiveIndicator,
  args: { text: 'LIVE', label: 'Live', time: '20:41' },
} satisfies Meta<typeof LiveIndicator>;

export default meta;
type Story = StoryObj<typeof meta>;

/** At the live edge with the wall-clock time (concept 28, 14 section 4.6). */
export const Default: Story = {};

export const WithoutTime: Story = { args: { time: undefined } };

/** Behind live: an outlined button back to live, the time is that of the position. */
export const Shifted: Story = {
  render: () => (
    <LiveShiftIndicator
      text="−12:30 · Zurück zu Live"
      label="−12:30 · Zurück zu Live, 12 Minuten 30 Sekunden zeitversetzt"
      time="20:28"
      onPress={() => undefined}
    />
  ),
};

export const Paused: Story = {
  tags: ['press:Tab'],
  render: () => (
    <LiveShiftIndicator
      text="Pausiert · −3:10"
      label="Pausiert · −3:10, 3 Minuten 10 Sekunden zeitversetzt, zurück zu Live"
      time="20:37"
      onPress={() => undefined}
    />
  ),
};
