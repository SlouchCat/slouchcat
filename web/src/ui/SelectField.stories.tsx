import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { SelectField } from './SelectField';
import { SpatialPage } from './spatial';

const sorts = [
  { value: 'title', label: 'Titel' },
  { value: 'added', label: 'Zuletzt hinzugefügt' },
  { value: 'released', label: 'Erscheinungsjahr' },
  { value: 'vote', label: 'Bewertung' },
];

function Sort() {
  const [value, setValue] = useState('title');
  return (
    <SpatialPage defaultFocusKey="sort">
      <SelectField
        label="Sortieren"
        value={value}
        options={sorts}
        onChange={setValue}
        focusKey="sort"
      />
    </SpatialPage>
  );
}

const meta = {
  title: 'UI/SelectField',
  component: SelectField,
  args: { label: 'Sortieren', value: 'title', options: sorts, onChange: () => undefined },
  render: () => <Sort />,
} satisfies Meta<typeof SelectField>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** Focused by Tab: the ring sits on the select. */
export const Focused: Story = { tags: ['press:Tab'] };

const ruleOptions = [
  { value: '', label: 'Merkmal wählen …' },
  {
    group: 'Genre',
    options: [
      { value: 'genre:pop', label: 'Genre: Pop' },
      { value: 'genre:oldies', label: 'Genre: Oldies' },
    ],
  },
  {
    group: 'Sendeart',
    options: [
      { value: 'kind:news', label: 'Sendeart: News' },
      { value: 'kind:talk', label: 'Sendeart: Talk' },
    ],
  },
  { value: 'ignore', label: 'Ignorieren (kein Merkmal)' },
];

/**
 * A select in a table row (as in an administration list): the label for
 * screen readers only, the options in groups.
 */
export const GroupedHiddenLabel: Story = {
  render: function Render() {
    const [value, setValue] = useState('');
    return (
      <SelectField
        label="Merkmal für das Schlagwort 80s"
        hideLabel
        value={value}
        options={ruleOptions}
        onChange={setValue}
      />
    );
  },
};

/**
 * With a description (a form field of the administration): the label above the select, the
 * sentence under it and linked to it, so a long label does not squeeze the select on a phone.
 */
export const WithDescription: Story = {
  render: function Render() {
    const [value, setValue] = useState('');
    return (
      <SelectField
        label="Schnittstelle für UDP, RTP und Multicast"
        description="Slouchcat lauscht nur an der Adresse dieser Schnittstelle, nie an allen, und sendet dort nichts."
        value={value}
        options={[
          { value: '', label: 'keine gewählt' },
          { value: 'eth0', label: 'eth0 · 192.168.1.5' },
        ]}
        onChange={setValue}
      />
    );
  },
};
