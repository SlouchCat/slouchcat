import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { Choices } from './Choices';

const meta = {
  title: 'UI/Choices',
  component: Choices,
  args: {
    legend: 'Was aufnehmen?',
    choices: [
      { value: 'once', label: 'Nur diese Sendung', help: 'Aufnahme startet sofort' },
      {
        value: 'series',
        label: 'Serie aufnehmen',
        help: 'Jede Folge einmal · nur Kanal Vellen',
      },
    ],
    value: 'once',
    onChange: () => undefined,
    description: 'Originalqualität · gemeinsames Kontingent des Kontos',
  },
  render: function Render(args) {
    const [value, setValue] = useState(args.value);
    return <Choices {...args} value={value} onChange={setValue} />;
  },
  decorators: [
    (Story) => (
      <div style={{ width: '28rem', padding: 'var(--sc-space-6)' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof Choices>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** Arrow keys move focus and choice together inside the group. */
export const Focused: Story = { tags: ['press:Tab+ArrowDown'] };

/** A required choice that is missing names it under the choices. */
export const Invalid: Story = {
  args: { value: null, isRequired: true, errorMessage: 'Wähle, was aufgenommen wird.' },
};
