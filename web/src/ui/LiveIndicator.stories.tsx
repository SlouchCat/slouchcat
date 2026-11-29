import type { Meta, StoryObj } from '@storybook/react-vite';
import { LiveIndicator } from './LiveIndicator';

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
