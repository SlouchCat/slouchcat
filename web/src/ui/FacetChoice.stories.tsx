import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState, type ComponentProps } from 'react';
import { FacetChoice } from './FacetSelect';

// The facet «Gruppe» of live TV (concept 28, 14 LS-02): every channel, «Meine Sender» or one
// group, each with its count. Made-up groups.
const options = [
  { value: 'all', label: 'Alle Sender', count: 87 },
  { value: 'fav', label: 'Meine Sender', count: 4 },
  { value: '1', label: 'Testgruppe Nord', count: 43 },
  { value: '2', label: 'Testgruppe Süd mit einem sehr langen Namen', count: 44 },
  { value: '3', label: 'Testgruppe Leer', count: 0 },
];

function Demo(props: Partial<ComponentProps<typeof FacetChoice>>) {
  const [value, setValue] = useState(props.value ?? 'all');
  return (
    <FacetChoice
      label="Gruppe"
      options={options}
      allValue="all"
      fallbackLabel="Gruppe"
      doneLabel="Fertig"
      {...props}
      value={value}
      onChange={setValue}
    />
  );
}

const meta = {
  title: 'UI/FacetChoice',
  component: FacetChoice,
  args: {
    label: 'Gruppe',
    options,
    value: 'all',
    onChange: () => undefined,
    allValue: 'all',
    fallbackLabel: 'Gruppe',
    doneLabel: 'Fertig',
  },
  render: () => <Demo />,
} satisfies Meta<typeof FacetChoice>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Closed: the button names the facet and the chosen value. */
export const Closed: Story = {};

/** A group chosen: the button takes the accent and names it, cut when long. */
export const Chosen: Story = { render: () => <Demo value="2" /> };

/** Open under its button: one value at a time, with the counts; a value without channels recedes. */
export const Open: Story = { render: () => <Demo value="1" />, tags: ['press:Tab+Enter'] };

/** On a phone the values open in a sheet from below. */
export const Sheet: Story = {
  render: () => <Demo sheet={{ closeLabel: 'Filter schliessen', showLabel: '87 Sender zeigen' }} />,
  tags: ['press:Tab+Enter'],
};
