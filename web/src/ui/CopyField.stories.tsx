import type { Meta, StoryObj } from '@storybook/react-vite';
import { CopyField } from './CopyField';

const meta = {
  title: 'UI/CopyField',
  component: CopyField,
  args: {
    label: 'Einladungslink',
    value: 'https://medien.example.org/invite/Beispiel-Token',
    copyLabel: 'Link kopieren',
    copiedMessage: 'Link kopiert.',
    copyFailedMessage: 'Kopieren nicht möglich. Der Link ist markiert, kopiere ihn mit Strg+C.',
  },
  decorators: [
    (Story) => (
      <div style={{ maxWidth: '34rem', padding: 'var(--sc-space-6)' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof CopyField>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** A link that is shown once: the button is the main action, the text is selected. */
export const Primary: Story = { args: { primary: true, takesFocus: true } };

/** On a phone the button stands below the field. */
export const Narrow: Story = {
  decorators: [
    (Story) => (
      <div style={{ width: '18rem' }}>
        <Story />
      </div>
    ),
  ],
};
