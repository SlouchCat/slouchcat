import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { ChoiceChips } from './ChoiceChips';
import { SpatialPage } from './spatial';

const seasons = [
  { value: '1', label: 'Staffel 1' },
  { value: '2', label: 'Staffel 2' },
  { value: '0', label: 'Specials' },
];

function Seasons() {
  const [value, setValue] = useState('1');
  return (
    <SpatialPage defaultFocusKey="season-1">
      <ChoiceChips
        label="Staffeln"
        options={seasons}
        value={value}
        onChange={setValue}
        focusKey="season"
      />
    </SpatialPage>
  );
}

const parts = [
  { value: '', label: 'Fertig', count: '12' },
  { value: 'running', label: 'Läuft gerade', count: '1' },
  { value: 'upcoming', label: 'Geplant', count: '3' },
  { value: 'rules', label: 'Serienregeln', count: '2' },
];

function Parts() {
  const [value, setValue] = useState('');
  return (
    <SpatialPage defaultFocusKey="part-">
      <ChoiceChips
        label="Bereich"
        options={parts}
        value={value}
        onChange={setValue}
        focusKey="part"
        variant="tabs"
      />
    </SpatialPage>
  );
}

const meta = {
  title: 'UI/ChoiceChips',
  component: ChoiceChips,
  args: { label: 'Staffeln', options: seasons, value: '1', onChange: () => undefined },
  render: () => <Seasons />,
} satisfies Meta<typeof ChoiceChips>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** Arrow keys move between the chips, Enter picks the focused one. */
export const ArrowAndEnter: Story = { tags: ['press:ArrowDown+ArrowRight+Enter'] };

/** The look of tabs with a number each, for the parts of a page («Aufnahmen», concept 32). */
export const Tabs: Story = { render: () => <Parts /> };

/** The same by keyboard: → reaches the next part, Enter picks it, the focus ring shows. */
export const TabsArrowAndEnter: Story = {
  render: () => <Parts />,
  tags: ['press:ArrowDown+ArrowRight+Enter'],
};
