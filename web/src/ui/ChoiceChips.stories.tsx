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

const days = ['Jetzt', 'Heute', 'Morgen', 'Mi 23.12.', 'Do 24.12.', 'Fr 25.12.', 'Sa 26.12.'].map(
  (label) => ({ value: label, label }),
);

function Days() {
  const [value, setValue] = useState('Fr 25.12.');
  return (
    <div style={{ maxWidth: '24rem' }}>
      <ChoiceChips
        label="Tag"
        options={days}
        value={value}
        onChange={setValue}
        variant="tabs"
        roving
      />
    </div>
  );
}

/** One stop of Tab (`roving`) in a row that scrolls: the chosen day stands in view (the guide). */
export const Roving: Story = { render: () => <Days /> };

/** The same by keyboard: Tab reaches the chosen day, → the next one, with the focus ring. */
export const RovingTabAndArrow: Story = {
  render: () => <Days />,
  tags: ['press:Tab+ArrowRight'],
};
