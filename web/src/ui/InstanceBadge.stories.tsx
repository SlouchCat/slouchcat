import type { Meta, StoryObj } from '@storybook/react-vite';
import { InstanceBadge } from './InstanceBadge';
import { Logo } from './Logo';

const meta = {
  title: 'UI/InstanceBadge',
  component: InstanceBadge,
  args: { name: 'Test' },
  decorators: [
    (Story) => (
      <div style={{ display: 'flex', gap: 'var(--sc-space-2)', alignItems: 'center' }}>
        <Logo name="Slouchcat" />
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof InstanceBadge>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Next to the logo, as in the header of a copy (concept 29, 9). */
export const Default: Story = {};

/** The longest name the server takes (20 characters) still fits whole. */
export const Longest: Story = { args: { name: 'Testumgebung Zürich2' } };

/** In a phone-wide row the longest name is cut inside the pill; `title` keeps it whole. */
export const Phone: Story = {
  args: { name: 'Testumgebung Zürich2' },
  decorators: [
    (Story) => (
      <div style={{ width: '9rem' }}>
        <Story />
      </div>
    ),
  ],
};
