import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button } from './Button';
import { Chip } from './Chip';
import { DataTable, type DataColumn } from './DataTable';
import { SelectCheck } from './SelectCheck';

interface Stream {
  id: string;
  profile: string;
  device: string;
  title: string;
  quality: string;
  mode: string;
}

const rows: Stream[] = [
  {
    id: 'ps-1',
    profile: 'Marco',
    device: 'Chrome 156 · Linux',
    title: 'Slouchcat Test Multi Audio',
    quality: '1080p · 8 Mbit/s',
    mode: 'Transcode (HW)',
  },
  {
    id: 'ps-2',
    profile: 'Lena',
    device: 'Safari 19 · iOS',
    title: 'Slouchcat Test Show – S01E02',
    quality: 'Original',
    mode: 'Direct',
  },
];

const columns: DataColumn<Stream>[] = [
  { key: 'profile', header: 'Profil', rowHeader: true, cell: (row) => row.profile },
  { key: 'device', header: 'Gerät', cell: (row) => row.device },
  { key: 'title', header: 'Titel', cell: (row) => row.title },
  { key: 'quality', header: 'Qualität', cell: (row) => row.quality },
  { key: 'mode', header: 'Modus', cell: (row) => <Chip tone="outline">{row.mode}</Chip> },
  {
    key: 'actions',
    header: 'Aktionen',
    hideHeader: true,
    align: 'end',
    cell: () => <Button variant="secondary">Beenden</Button>,
  },
];

const meta = {
  title: 'UI/DataTable',
  component: DataTable<Stream>,
  args: { caption: 'Laufende Streams', columns, rows, rowKey: (row: Stream) => row.id },
  decorators: [
    (Story) => (
      <div style={{ width: '60rem', padding: 'var(--sc-space-6)' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof DataTable<Stream>>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Rows: Story = {};

/** Tab to the first row's button; ↓ moves to the same button in the next row. */
export const RowFocus: Story = { tags: ['press:Tab+ArrowDown'] };

export const RowsCompact: Story = { globals: { density: 'compact' } };

/** Rows that fold out: Tab to the first row's name, Enter opens its row below it. */
export const Expandable: Story = {
  args: {
    expand: {
      render: (row: Stream) => (
        <>
          <p
            style={{ margin: 0 }}
          >{`${row.title}: ${row.quality}, ${row.mode}, seit 12 Minuten.`}</p>
          <label>
            Qualität begrenzen{' '}
            <select defaultValue="1080p">
              <option>720p</option>
              <option>1080p</option>
              <option>Original</option>
            </select>
          </label>
        </>
      ),
    },
  },
  tags: ['press:Tab+Enter'],
};

export const ExpandableCompact: Story = { ...Expandable, globals: { density: 'compact' } };

/**
 * `layout="fixed"` with a lower least width (--sc-table-fixed-min-width): the table stays at
 * 36rem beside another panel instead of 48rem, and scrolls sideways only below that.
 */
export const FixedNarrow: Story = {
  args: { layout: 'fixed' },
  decorators: [
    (Story) => (
      <div style={{ width: '38rem', ['--sc-table-fixed-min-width' as string]: '36rem' }}>
        <Story />
      </div>
    ),
  ],
};

/** A column of row boxes with «Alle auswählen» in its header cell (LA-05, stage 1b). */
export const WithChoice: Story = {
  args: {
    columns: [
      {
        key: 'choose',
        header: 'Auswahl',
        headerContent: (
          <SelectCheck
            label="Alle Streams auswählen"
            isSelected={false}
            onChange={() => undefined}
          />
        ),
        cell: (row: Stream) => (
          <SelectCheck
            label={`${row.profile} auswählen`}
            isSelected={row.id === 'ps-1'}
            onChange={() => undefined}
          />
        ),
      },
      ...columns,
    ],
  },
};
