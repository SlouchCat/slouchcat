import type { Meta, StoryObj } from '@storybook/react-vite';
import { AriaButton } from './AriaButton';
import { BulkBar } from './BulkBar';

const actions = [
  { id: 'enable', label: 'Aktivieren' },
  { id: 'disable', label: 'Deaktivieren' },
  { id: 'add_group', label: 'Zu Gruppe hinzufügen …' },
  { id: 'remove_group', label: 'Aus Gruppe entfernen …' },
  { id: 'country', label: 'Land …' },
  { id: 'language', label: 'Sprache …' },
  { id: 'category', label: 'Kategorie …' },
  { id: 'numbers', label: 'Nummern vergeben …' },
  { id: 'merge', label: 'Zusammenführen …', disabled: true },
];

const meta = {
  title: 'UI/BulkBar',
  component: BulkBar,
  // The bar measures its own width (container query): a wide frame shows the buttons.
  args: {
    label: 'Massenbearbeitung',
    count: '23 ausgewählt',
    actions,
    onAction: () => undefined,
    menuLabel: 'Aktionen …',
    clearLabel: 'Auswahl aufheben',
    onClear: () => undefined,
  },
  decorators: [
    (Story) => (
      <div style={{ width: '60rem', maxWidth: '100%' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof BulkBar>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Some rows chosen: the count, the actions as buttons and «Auswahl aufheben». */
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

/** A bar narrower than 48 rem (a phone): the actions in one menu «Aktionen …». */
export const Phone: Story = {
  decorators: [
    (Story) => (
      <div style={{ width: '22rem' }}>
        <Story />
      </div>
    ),
  ],
};

export const Compact: Story = { globals: { density: 'compact' } };
