import { useId } from 'react';
import styles from './BarChart.module.css';

export interface BarDatum {
  key: string;
  /** Row header of the table ("19.10.2026"). */
  label: string;
  /** Short label under the bar; shown for the first, the middle and the last bar only. */
  tick: string;
  value: number;
  /** The value in words for the table ("42 min"). */
  valueText: string;
  /** Tooltip of the bar ("19.10.2026: 42 min"). */
  tooltip: string;
}

interface BarChartProps {
  /** Caption of the chart and of its table. */
  title: string;
  bars: readonly BarDatum[];
  /** Column headers of the table ("Tag", "Minuten"). */
  columns: [label: string, value: string];
  /** A line across the chart (a daily limit); bars above it use the warning colour. */
  threshold?: { value: number; label: string };
  /**
   * `horizontal`: one row per bar with its `tick` before it and its `valueText` after it (the
   * days of the week, concept 12); the threshold line is drawn by vertical charts only.
   */
  orientation?: 'vertical' | 'horizontal';
  /**
   * Vertical charts label every so many bars (3: the hours 0, 3, 6 …); without it the first,
   * the middle and the last bar.
   */
  tickEvery?: number;
}

/**
 * Bars per category (days of a report, days of the week) with an optional threshold line. The
 * bars are decoration: the same numbers stand in a table for screen readers, so the chart needs
 * no focus stops of its own. Vertical by default; `horizontal` lists the bars as rows.
 */
export function BarChart({
  title,
  bars,
  columns,
  threshold,
  orientation = 'vertical',
  tickEvery,
}: BarChartProps) {
  const id = useId();
  const horizontal = orientation === 'horizontal';
  const max = Math.max(
    1,
    horizontal ? 0 : (threshold?.value ?? 0),
    ...bars.map((bar) => bar.value),
  );
  const percent = (value: number) => `${Math.min(100, (value / max) * 100)}%`;
  const ticks = new Set(
    tickEvery
      ? bars.flatMap((_bar, index) => (index % tickEvery === 0 ? [index] : []))
      : [0, Math.floor((bars.length - 1) / 2), bars.length - 1],
  );
  const table = (
    <div className={styles.table}>
      <table>
        <caption>{title}</caption>
        <thead>
          <tr>
            <th scope="col">{columns[0]}</th>
            <th scope="col">{columns[1]}</th>
          </tr>
        </thead>
        <tbody>
          {bars.map((bar) => (
            <tr key={bar.key}>
              <th scope="row">{bar.label}</th>
              <td>{bar.valueText}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
  if (horizontal) {
    return (
      <figure className={styles.chart} aria-labelledby={id}>
        <figcaption id={id} className={styles.title}>
          {title}
        </figcaption>
        <div className={styles.rows} aria-hidden="true">
          {bars.map((bar) => (
            <div key={bar.key} className={styles.barRow} title={bar.tooltip}>
              <span className={styles.rowLabel}>{bar.tick}</span>
              <span className={styles.track}>
                <span className={styles.hbar} style={{ width: percent(bar.value) }} />
              </span>
              <span className={styles.rowValue}>{bar.valueText}</span>
            </div>
          ))}
        </div>
        {table}
      </figure>
    );
  }
  return (
    <figure className={styles.chart} aria-labelledby={id}>
      <figcaption id={id} className={styles.title}>
        {title}
      </figcaption>
      <div className={styles.plot} aria-hidden="true">
        {threshold && (
          <div className={styles.threshold} style={{ bottom: percent(threshold.value) }}>
            <span className={styles.thresholdLabel}>{threshold.label}</span>
          </div>
        )}
        {bars.map((bar) => (
          <div key={bar.key} className={styles.column} title={bar.tooltip}>
            <div
              className={styles.bar}
              data-over={threshold !== undefined && bar.value > threshold.value ? '' : undefined}
              style={{ height: percent(bar.value) }}
            />
          </div>
        ))}
      </div>
      <div className={styles.ticks} aria-hidden="true">
        {bars.map((bar, index) => (
          <span key={bar.key} className={styles.tick}>
            {ticks.has(index) ? bar.tick : ''}
          </span>
        ))}
      </div>
      {table}
    </figure>
  );
}

/** One part of every bar of a StackedBarChart, in the order of the stack from the bottom. */
export interface StackSeries {
  key: string;
  /** Legend text and column header of the table ("Abgeschlossen"). */
  label: string;
  /** The colour of the part: the state colours, `neutral` for what is neither. */
  tone: 'success' | 'warning' | 'danger' | 'neutral';
}

export interface StackedBarDatum {
  key: string;
  /** Row header of the table ("19.10.2026"). */
  label: string;
  /** Short label under the bar; shown for the first, the middle and the last bar only. */
  tick: string;
  /** One value per series, in the order of `series`. */
  values: readonly number[];
  /** Tooltip of the bar ("19.10.2026: 3 abgeschlossen, 1 fehlgeschlagen"). */
  tooltip: string;
}

interface StackedBarChartProps {
  /** Caption of the chart and of its table. */
  title: string;
  series: readonly StackSeries[];
  bars: readonly StackedBarDatum[];
  /** Header of the table's first column ("Tag"). */
  label: string;
  /** A value in words for the table (a count by default). */
  formatValue?: (value: number) => string;
  /**
   * `false`: no table of its own, where the page shows the same numbers in a table of its own
   * (screen readers would read them twice). Default `true`.
   */
  table?: boolean;
}

/** The mark of a series in a legend outside the chart, with the same colour and stripes. */
export function ChartSwatch({ tone }: { tone: StackSeries['tone'] }) {
  return <span className={styles.swatch} data-tone={tone} aria-hidden="true" />;
}

/**
 * Bars whose parts add up (concept 32, 16, N-14: the outcomes of the recordings per day): every
 * bar is the sum of its parts, stacked from the bottom in the order of `series`, with a legend
 * below the bars. As in BarChart the bars are decoration: a table with a column per series holds
 * the same numbers for screen readers (or the page's own table, `table={false}`), so the chart
 * has no focus stops of its own.
 */
export function StackedBarChart({
  title,
  series,
  bars,
  label,
  formatValue = String,
  table = true,
}: StackedBarChartProps) {
  const id = useId();
  const total = (bar: StackedBarDatum) => bar.values.reduce((sum, value) => sum + value, 0);
  const max = Math.max(1, ...bars.map(total));
  const percent = (value: number) => `${Math.min(100, (value / max) * 100)}%`;
  const ticks = new Set([0, Math.floor((bars.length - 1) / 2), bars.length - 1]);
  return (
    <figure className={styles.chart} aria-labelledby={id}>
      <figcaption id={id} className={styles.title}>
        {title}
      </figcaption>
      <div className={styles.plot} aria-hidden="true">
        {bars.map((bar) => (
          <div key={bar.key} className={styles.column} title={bar.tooltip}>
            <div className={styles.stack} style={{ height: percent(total(bar)) }}>
              {series.map((part, index) => {
                const value = bar.values[index] ?? 0;
                return value > 0 ? (
                  <span
                    key={part.key}
                    className={styles.segment}
                    data-tone={part.tone}
                    style={{ flexGrow: value }}
                  />
                ) : null;
              })}
            </div>
          </div>
        ))}
      </div>
      <div className={styles.ticks} aria-hidden="true">
        {bars.map((bar, index) => (
          <span key={bar.key} className={styles.tick}>
            {ticks.has(index) ? bar.tick : ''}
          </span>
        ))}
      </div>
      <ul className={styles.legend} aria-hidden="true">
        {series.map((part) => (
          <li key={part.key} className={styles.legendEntry}>
            <span className={styles.swatch} data-tone={part.tone} />
            {part.label}
          </li>
        ))}
      </ul>
      {table && (
        <div className={styles.table}>
          <table>
            <caption>{title}</caption>
            <thead>
              <tr>
                <th scope="col">{label}</th>
                {series.map((part) => (
                  <th key={part.key} scope="col">
                    {part.label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {bars.map((bar) => (
                <tr key={bar.key}>
                  <th scope="row">{bar.label}</th>
                  {series.map((part, index) => (
                    <td key={part.key}>{formatValue(bar.values[index] ?? 0)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </figure>
  );
}
