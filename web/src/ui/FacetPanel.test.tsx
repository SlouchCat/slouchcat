import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import {
  FacetPanel,
  FacetSummary,
  type Facet,
  type FacetPanelLabels,
  type FacetSummaryLabels,
} from './FacetPanel';

// The filter column of the big lists (concept 31, 20.3.8): folded facets with their summary,
// values with counts, the top values and a search in a facet with many values, the narrow button;
// and the summary above the list: hit count, chips, reset.

const labels: FacetPanelLabels = {
  panel: 'Filter',
  toggle: (n) => (n ? `Filter · ${n} aktiv` : 'Filter'),
  none: 'alle',
  summary: (names) =>
    names.length > 2 ? `${names.slice(0, 2).join(', ')} +${names.length - 2}` : names.join(', '),
  searchIn: (title) => `${title} durchsuchen`,
  showAll: (n) => `Alle ${n} zeigen`,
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

const quality: Facet = {
  key: 'quality',
  title: 'Qualität',
  values: [
    { value: 'hd', label: 'HD', count: 1204 },
    { value: 'sd', label: 'SD', count: 812 },
    { value: 'uhd', label: '4K', count: 0 },
  ],
  selected: [],
};

const group: Facet = {
  key: 'group',
  title: 'Gruppe der Quelle',
  values: Array.from({ length: 30 }, (_, i) => ({
    value: `g${i}`,
    label: `Gruppe ${i + 1}`,
    count: 300 - i,
  })),
  selected: [],
};

function Page({ initial = [quality, group] }: { initial?: Facet[] }) {
  const [facets, setFacets] = useState(initial);
  const change = (key: string, selected: string[]) =>
    setFacets((all) => all.map((f) => (f.key === key ? { ...f, selected } : f)));
  return (
    <>
      <FacetPanel
        facets={facets}
        onChange={change}
        labels={labels}
        formatCount={(n) => String(n)}
        search={<input aria-label="Suchen" />}
      />
      <FacetSummary
        hitCount="42 Sender"
        facets={facets}
        onChange={change}
        onReset={() => setFacets((all) => all.map((f) => ({ ...f, selected: [] })))}
        labels={summaryLabels}
      />
    </>
  );
}

/** The head of a facet (a disclosure button; the chips' names start with the title too). */
const facetButton = (name: RegExp): HTMLElement => {
  const head = screen.getAllByRole('button', { name }).find((b) => b.hasAttribute('aria-expanded'));
  if (!head) throw new Error(`no facet head ${String(name)}`);
  return head;
};

describe('FacetPanel', () => {
  it('starts with every facet folded and its summary in the head', () => {
    render(<Page />);
    const head = facetButton(/^Qualität/);
    expect(head).toHaveAttribute('aria-expanded', 'false');
    expect(head).toHaveTextContent('Qualitätalle');
    expect(screen.queryByRole('checkbox', { name: /HD/ })).toBeNull();
    expect(screen.getByText('Kein Filter aktiv.')).toBeVisible();
  });

  it('opens a facet, picks values with their counts, and shows the choice as summary and chips', async () => {
    const user = userEvent.setup();
    render(<Page />);
    await user.click(facetButton(/^Qualität/));
    const values = screen.getByRole('group', { name: 'Qualität' });
    expect(within(values).getAllByRole('checkbox')).toHaveLength(3);
    expect(within(values).getByText('1204')).toBeVisible();
    await user.click(within(values).getByRole('checkbox', { name: /HD/ }));
    await user.click(within(values).getByRole('checkbox', { name: /SD/ }));
    expect(facetButton(/^Qualität/)).toHaveTextContent('HD, SD');
    // The facet stays open after a pick.
    expect(facetButton(/^Qualität/)).toHaveAttribute('aria-expanded', 'true');
    const chips = screen.getByRole('group', { name: 'Aktive Filter' });
    expect(within(chips).getByRole('button', { name: 'Qualität: HD entfernen' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'Filter · 1 aktiv' })).toBeInTheDocument();
  });

  it('shows the top values of a long facet, «Alle n zeigen», and a search inside it', async () => {
    const user = userEvent.setup();
    render(<Page />);
    await user.click(facetButton(/^Gruppe der Quelle/));
    const box = () => screen.getByRole('group', { name: 'Gruppe der Quelle' });
    expect(within(box()).getAllByRole('checkbox')).toHaveLength(8);
    await user.click(screen.getByRole('button', { name: 'Alle 30 zeigen' }));
    expect(within(box()).getAllByRole('checkbox')).toHaveLength(30);
    await user.click(screen.getByRole('button', { name: 'Weniger zeigen' }));
    expect(within(box()).getAllByRole('checkbox')).toHaveLength(8);

    // A chosen value beyond the top stays at the top of the list.
    await user.type(screen.getByRole('searchbox', { name: 'Gruppe der Quelle durchsuchen' }), '27');
    await user.click(within(box()).getByRole('checkbox', { name: /Gruppe 27/ }));
    await user.clear(screen.getByRole('searchbox', { name: 'Gruppe der Quelle durchsuchen' }));
    const first = within(box()).getAllByRole('checkbox')[0];
    expect(first).toHaveAccessibleName(/Gruppe 27/);
    expect(first).toBeChecked();
    expect(within(box()).getAllByRole('checkbox')).toHaveLength(9);

    await user.type(
      screen.getByRole('searchbox', { name: 'Gruppe der Quelle durchsuchen' }),
      'xyz',
    );
    expect(screen.getByText('Kein Wert passt.')).toBeVisible();
  });

  it('reports changes to the caller (controlled)', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(
      <FacetPanel
        facets={[{ ...quality, selected: ['sd'] }]}
        onChange={onChange}
        labels={labels}
        formatCount={String}
      />,
    );
    await user.click(facetButton(/^Qualität/));
    await user.click(screen.getByRole('checkbox', { name: /HD/ }));
    expect(onChange).toHaveBeenCalledWith('quality', ['sd', 'hd']);
    // Controlled: the box follows the prop, not the click.
    expect(screen.getByRole('checkbox', { name: /HD/ })).not.toBeChecked();
  });

  it('opens the facets behind the narrow button', async () => {
    const user = userEvent.setup();
    render(
      <FacetPanel
        facets={[quality]}
        onChange={() => undefined}
        labels={labels}
        formatCount={String}
        layout="compact"
      />,
    );
    const toggle = screen.getByRole('button', { name: 'Filter' });
    const panel = screen.getByRole('group', { name: 'Filter', hidden: true });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(toggle).toHaveAttribute('aria-controls', panel.id);
    await user.click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(panel).toHaveAttribute('data-open');
  });
});

describe('FacetSummary', () => {
  it('removes a chip and moves the focus to the next one, then resets all', async () => {
    const user = userEvent.setup();
    render(
      <Page
        initial={[
          { ...quality, selected: ['hd', 'sd'] },
          { ...group, selected: ['g3'] },
        ]}
      />,
    );
    const chips = screen.getByRole('group', { name: 'Aktive Filter' });
    expect(within(chips).getAllByRole('button')).toHaveLength(4);
    await user.click(within(chips).getByRole('button', { name: 'Qualität: HD entfernen' }));
    expect(within(chips).queryByRole('button', { name: 'Qualität: HD entfernen' })).toBeNull();
    expect(within(chips).getByRole('button', { name: 'Qualität: SD entfernen' })).toHaveFocus();
    expect(facetButton(/^Qualität/)).toHaveTextContent('SD');

    await user.click(screen.getByRole('button', { name: 'Alle Filter zurücksetzen' }));
    expect(screen.queryByRole('group', { name: 'Aktive Filter' })).toBeNull();
    expect(screen.getByText('42 Sender').closest('p')).toHaveFocus();
  });

  it('shows extra chips first', async () => {
    const user = userEvent.setup();
    const onRemove = vi.fn();
    render(
      <FacetSummary
        hitCount="3 Sender"
        facets={[quality]}
        onChange={() => undefined}
        extraChips={[
          { key: 'q', label: 'Suche: «sport»', removeLabel: 'Suche: «sport» entfernen', onRemove },
        ]}
        onReset={() => undefined}
        labels={summaryLabels}
      />,
    );
    await user.click(screen.getByRole('button', { name: 'Suche: «sport» entfernen' }));
    expect(onRemove).toHaveBeenCalledOnce();
  });
});
