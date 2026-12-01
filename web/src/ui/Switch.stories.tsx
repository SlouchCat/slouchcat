import type { Meta, StoryObj } from '@storybook/react-vite';
import { Switch } from './Switch';

const meta = {
  title: 'UI/Switch',
  component: Switch,
  args: { children: 'Aktiv' },
} satisfies Meta<typeof Switch>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Off: Story = {};

export const On: Story = { args: { defaultSelected: true } };

export const Disabled: Story = { args: { isDisabled: true } };

/** Tab, then Space switches it on. */
export const Focused: Story = { tags: ['press:Tab+Space'] };

/** Locked (LS-21): in the Tab order with `aria-disabled` and its reason; Space changes nothing. */
export const Locked: Story = {
  args: { isLocked: true, isSelected: false, 'aria-describedby': 'switch-locked-reason' },
  tags: ['press:Tab+Space'],
  render: (args) => (
    <span style={{ display: 'grid', gap: 'var(--sc-space-2)', justifyItems: 'start' }}>
      <Switch {...args} />
      <span id="switch-locked-reason">Zuerst Live-TV einschalten.</span>
    </span>
  ),
};
