import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { BarChart, StackedBarChart } from './BarChart';

const bars = [
  { key: 'mon', label: 'Montag', tick: 'Mo', value: 30, valueText: '30 min', tooltip: 'Mo' },
  { key: 'tue', label: 'Dienstag', tick: 'Di', value: 90, valueText: '90 min', tooltip: 'Di' },
];

describe('BarChart', () => {
  it.each(['vertical', 'horizontal'] as const)(
    'keeps the numbers in a table for screen readers (%s)',
    (orientation) => {
      render(
        <BarChart
          title="Nach Wochentag"
          bars={bars}
          columns={['Wochentag', 'Minuten']}
          orientation={orientation}
        />,
      );
      const figure = screen.getByRole('figure', { name: 'Nach Wochentag' });
      const table = within(figure).getByRole('table', { name: 'Nach Wochentag' });
      expect(
        within(table)
          .getAllByRole('rowheader')
          .map((cell) => cell.textContent),
      ).toEqual(['Montag', 'Dienstag']);
      expect(
        within(table)
          .getAllByRole('cell')
          .map((cell) => cell.textContent),
      ).toEqual(['30 min', '90 min']);
    },
  );
});

describe('StackedBarChart', () => {
  const series = [
    { key: 'completed', label: 'Abgeschlossen', tone: 'success' },
    { key: 'failed', label: 'Fehlgeschlagen', tone: 'danger' },
  ] as const;
  const days = [
    { key: 'd1', label: '01.12.2026', tick: '01.', values: [3, 1], tooltip: '01.12.' },
    { key: 'd2', label: '02.12.2026', tick: '02.', values: [0, 0], tooltip: '02.12.' },
    { key: 'd3', label: '03.12.2026', tick: '03.', values: [2, 0], tooltip: '03.12.' },
  ];

  it('keeps every part in a table column for screen readers', () => {
    render(
      <StackedBarChart
        title="Aufnahmen pro Tag"
        label="Tag"
        series={series}
        bars={days}
        formatValue={(value) => `${value}×`}
      />,
    );
    const figure = screen.getByRole('figure', { name: 'Aufnahmen pro Tag' });
    const table = within(figure).getByRole('table', { name: 'Aufnahmen pro Tag' });
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((cell) => cell.textContent),
    ).toEqual(['Tag', 'Abgeschlossen', 'Fehlgeschlagen']);
    expect(
      within(table)
        .getAllByRole('row')
        .slice(1)
        .map((row) => row.textContent),
    ).toEqual(['01.12.20263×1×', '02.12.20260×0×', '03.12.20262×0×']);
  });

  it('stacks the parts of a bar by their share of the tallest bar, empty parts left out', () => {
    const { container } = render(
      <StackedBarChart title="Aufnahmen pro Tag" label="Tag" series={series} bars={days} />,
    );
    const stacks = [...container.querySelectorAll<HTMLElement>('[class*="stack"]')];
    expect(stacks.map((stack) => stack.style.height)).toEqual(['100%', '0%', '50%']);
    expect(stacks.map((stack) => stack.children.length)).toEqual([2, 0, 1]);
    // The legend names the series for the eye; the table speaks for screen readers.
    expect(screen.getByText('Abgeschlossen', { selector: 'li' })).toBeInTheDocument();
  });
});
