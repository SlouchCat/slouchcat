import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button } from './Button';
import { Chip } from './Chip';
import { DataCards } from './DataCards';
import type { DataColumn } from './DataTable';

interface Appointment {
  id: string;
  time: string;
  channel: string;
  title: string;
  kind: string;
}

const rows: Appointment[] = [
  {
    id: 'a-1',
    time: '20:15–21:45',
    channel: '1 Testkanal 1',
    title: 'Testsendung Alpha',
    kind: 'Einzeln',
  },
  {
    id: 'a-2',
    time: '22:00–23:00',
    channel: '2 Testkanal 2',
    title: 'Testkanal 2, Sa., 28.11., 22:00',
    kind: 'Manuell',
  },
];

const columns: DataColumn<Appointment>[] = [
  { key: 'time', header: 'Zeit', rowHeader: true, cell: (row) => row.time },
  { key: 'channel', header: 'Sender', cell: (row) => row.channel },
  { key: 'title', header: 'Sendung', cell: (row) => row.title },
  { key: 'kind', header: 'Art', cell: (row) => <Chip tone="info">{row.kind}</Chip> },
  {
    key: 'actions',
    header: 'Aktionen',
    hideHeader: true,
    cell: () => (
      <>
        <Button variant="secondary" size="sm" icon="pen">
          Ändern
        </Button>
        <Button variant="ghost" size="sm" icon="close">
          Abbrechen
        </Button>
      </>
    ),
  },
];

const meta = {
  title: 'UI/DataCards',
  component: DataCards<Appointment>,
  args: {
    label: 'Termine',
    columns,
    rows,
    rowKey: (row: Appointment) => row.id,
    detail: () => <p>Aufbewahren: bis du löschst</p>,
    detailLabel: 'Details',
  },
  decorators: [
    (Story) => (
      <div style={{ width: '22rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof DataCards<Appointment>>;

export default meta;
type Story = StoryObj<typeof meta>;

/** The appointments of LS-11 on a phone: one card per row, the actions at the end. */
export const Default: Story = {};
