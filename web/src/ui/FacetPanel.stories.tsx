import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import {
  FacetPanel,
  FacetSummary,
  type Facet,
  type FacetPanelLabels,
  type FacetSummaryLabels,
} from './FacetPanel';

const nf = new Intl.NumberFormat('de-CH');

const labels: FacetPanelLabels = {
  panel: 'Filter',
  toggle: (n) => (n ? `Filter · ${n} aktiv` : 'Filter'),
  none: 'alle',
  summary: (names) =>
    names.length > 2 ? `${names.slice(0, 2).join(', ')} +${names.length - 2}` : names.join(', '),
  searchIn: (title) => `${title} durchsuchen`,
  showAll: (n) => `Alle ${nf.format(n)} zeigen`,
  showLess: 'Weniger zeigen',
  noMatch: 'Kein Wert passt.',
};

const summaryLabels: FacetSummaryLabels = {
  group: 'Aktive Filter',
  chip: (title, value) => `${title}: ${value}`,
  remove: (title, value) => `${title}: ${value} entfernen`,
  reset: 'Alle Filter zurücksetzen',
  noFilter: 'Kein Filter aktiv.',
};

const facets: Facet[] = [
  {
    key: 'mark',
    title: 'Markierung',
    values: [
      { value: 'on', label: 'Im Fernsehen', count: 1969 },
      { value: 'off', label: 'Nicht im Fernsehen', count: 22843 },
      { value: 'except', label: 'Ausgenommen', count: 12 },
    ],
    selected: [],
  },
  {
    key: 'quality',
    title: 'Qualität',
    values: [
      { value: 'hd', label: 'HD', count: 9806 },
      { value: 'sd', label: 'SD', count: 8120 },
      { value: 'fhd', label: 'FHD', count: 5210 },
      { value: 'uhd', label: '4K', count: 1676 },
    ],
    selected: [],
  },
  {
    key: 'group',
    title: 'Gruppe der Quelle',
    hint: 'Mehrere Werte: einer muss passen.',
    values: [
      { value: 'alpin', label: 'CH| SPORT ALPIN', count: 412 },
      { value: 'kino', label: 'DE| KINO', count: 388 },
      ...Array.from({ length: 469 }, (_, i) => ({
        value: `g${i}`,
        label: `XX| GRUPPE ${String(i + 1).padStart(3, '0')}`,
        count: 360 - Math.floor(i / 2),
      })),
    ],
    selected: [],
  },
  {
    key: 'backup',
    title: 'Ersatzsender',
    values: [
      { value: 'no', label: 'Ohne', count: 23102 },
      { value: 'yes', label: 'Ersatzsender', count: 1710 },
    ],
    selected: [],
  },
];

function Demo({
  initial = facets,
  layout = 'auto',
  width = '20rem',
}: {
  initial?: Facet[];
  layout?: 'auto' | 'compact';
  width?: string;
}) {
  const [state, setState] = useState(initial);
  const change = (key: string, selected: string[]) =>
    setState((all) => all.map((f) => (f.key === key ? { ...f, selected } : f)));
  return (
    <div style={{ display: 'grid', gap: '1rem', width }}>
      <FacetPanel
        facets={state}
        onChange={change}
        labels={labels}
        formatCount={(n) => nf.format(n)}
        layout={layout}
        search={
          <label style={{ display: 'grid', gap: '0.25rem' }}>
            Suchen
            <input type="search" placeholder="Name" style={{ minHeight: '2.75rem' }} />
          </label>
        }
      />
      <FacetSummary
        hitCount={`${nf.format(1969)} Kanäle`}
        hitContext="in «Alle Kanäle»"
        facets={state}
        onChange={change}
        onReset={() => setState((all) => all.map((f) => ({ ...f, selected: [] })))}
        labels={summaryLabels}
      />
    </div>
  );
}

const meta = {
  title: 'UI/FacetPanel',
  component: FacetPanel,
  args: {
    facets,
    onChange: () => undefined,
    labels,
    formatCount: (n: number) => nf.format(n),
  },
  render: () => <Demo />,
} satisfies Meta<typeof FacetPanel>;

export default meta;
type Story = StoryObj<typeof meta>;

/** No filter: every facet folded with «alle», «Kein Filter aktiv.» under the column. */
export const Empty: Story = {};

/**
 * A facet with 471 values opened: its search, the top eight values with their counts and
 * «Alle 471 zeigen».
 */
export const ManyValues: Story = {
  render: () => (
    <Demo initial={facets.map((f) => (f.key === 'group' ? { ...f, selected: ['kino'] } : f))} />
  ),
  tags: ['press:Tab+Tab+Tab+Tab+Enter'],
};

/** Active filters: the facets with a choice framed in the accent, their summary, the chips. */
export const ActiveFilters: Story = {
  render: () => (
    <Demo
      initial={facets.map((f) =>
        f.key === 'quality'
          ? { ...f, selected: ['hd', 'fhd', 'uhd'] }
          : f.key === 'mark'
            ? { ...f, selected: ['on'] }
            : f,
      )}
    />
  ),
};

/** Narrow: one button «Filter · 2 aktiv»; the facets open below it. */
export const Narrow: Story = {
  render: () => (
    <Demo
      layout="compact"
      width="22rem"
      initial={facets.map((f) =>
        f.key === 'quality' || f.key === 'backup'
          ? { ...f, selected: f.values.slice(0, 1).map((v) => v.value) }
          : f,
      )}
    />
  ),
};

/** Narrow and opened with the keyboard. */
export const NarrowOpen: Story = {
  render: () => <Demo layout="compact" width="22rem" />,
  tags: ['press:Tab+Tab+Enter'],
};

/** In the administration's density. */
export const Compact: Story = {
  globals: { density: 'compact' },
  render: () => (
    <Demo initial={facets.map((f) => (f.key === 'mark' ? { ...f, selected: ['on'] } : f))} />
  ),
};
