import type { Meta, StoryObj } from '@storybook/react-vite';
import { AriaButton } from './AriaButton';
import { BulkBar } from './BulkBar';

const actions = (
  <>
    <AriaButton size="sm">Aktivieren</AriaButton>
    <AriaButton size="sm">Deaktivieren</AriaButton>
    <AriaButton size="sm">Zu Gruppe hinzufügen …</AriaButton>
    <AriaButton size="sm">Aus Gruppe entfernen …</AriaButton>
    <AriaButton size="sm">Land …</AriaButton>
    <AriaButton size="sm">Sprache …</AriaButton>
    <AriaButton size="sm">Kategorie …</AriaButton>
    <AriaButton size="sm">Nummern vergeben …</AriaButton>
    <AriaButton size="sm">Zusammenführen …</AriaButton>
  </>
);

const meta = {
  title: 'UI/BulkBar',
  component: BulkBar,
  args: {
    label: 'Massenbearbeitung',
    count: '23 ausgewählt',
    clearLabel: 'Auswahl aufheben',
    onClear: () => undefined,
    children: actions,
  },
  decorators: [
    (Story) => (
      <div style={{ width: '60rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof BulkBar>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Some rows chosen: the count, the actions and «Auswahl aufheben». */
export const Chosen: Story = {};

/** The way to every match of the filters next to the count (LA-05). */
export const WidenToAll: Story = {
  args: {
    scope: (
      <AriaButton size="sm" variant="ghost">
        Alle 10’000 Treffer auswählen
      </AriaButton>
    ),
  },
};

/** On a phone the actions wrap onto more lines. */
export const Narrow: Story = {
  decorators: [
    (Story) => (
      <div style={{ width: '22rem' }}>
        <Story />
      </div>
    ),
  ],
};

export const Compact: Story = { globals: { density: 'compact' } };
