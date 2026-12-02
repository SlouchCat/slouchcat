import type { Meta, StoryObj } from '@storybook/react-vite';
import { ChannelStatus } from './ChannelStatus';

const meta = {
  title: 'UI/ChannelStatus',
  component: ChannelStatus,
  args: {
    status: { kind: 'disturbed', label: 'Gestört', text: 'Gerade nicht erreichbar' },
  },
} satisfies Meta<typeof ChannelStatus>;

export default meta;
type Story = StoryObj<typeof meta>;

/** An outage: the warning dot and colour (concept 28, 14 section 3.2). */
export const Disturbed: Story = {};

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

/** Every source of the channel is off (contract 1.54.0): the sign of a switch, no warning colour. */
export const SourceOff: Story = {
  args: {
    status: {
      kind: 'sourceOff',
      label: 'Ausgeschaltet',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};
