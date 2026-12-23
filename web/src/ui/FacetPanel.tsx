import { useId, useRef, useState, type ReactNode } from 'react';
import { Checkbox, CheckboxGroup } from 'react-aria-components';
import styles from './FacetPanel.module.css';
import { Icon } from './Icon';

// The filter column of the big lists (concept 31, 20.3.8: «Alle Kanäle» and a source's list; the
// mockup's js/filters.js). Each facet folds away and starts folded, its summary in the head (the
// owner's rule, concept 24 P-3); its values carry the hit counts the server delivers. «oder»
// inside a facet, «und» between facets: the server applies that, this column only shows and
// changes the choice. A facet with many values shows its top values and a search. Narrow (or
// beside a list pane) the facets open behind one button «Filter · n aktiv».
//
// FacetSummary goes above the list: the hit count, the chips of the active filters (each removes
// itself) and «Alle Filter zurücksetzen».

export interface FacetValue {
  value: string;
  label: string;
  /** Hits this value would give under the other facets' choice. */
  count: number;
}

export interface Facet {
  key: string;
  title: string;
  /**
   * The values in the server's order (most hits first, or a fixed order). Chosen values belong in
   * the list even with 0 hits, so they keep their label.
   */
  values: readonly FacetValue[];
  /** The chosen values (controlled). */
  selected: readonly string[];
  /** A short line at the top of the open facet. */
  hint?: string;
}

export interface FacetPanelLabels {
  /** Spoken name of the column («Filter»). */
  panel: string;
  /** The narrow button: «Filter» without, «Filter · 2 aktiv» with active facets. */
  toggle: (activeFacets: number) => string;
  /** The summary of a facet without a choice («alle»). */
  none: string;
  /** The summary of a facet with a choice, from the chosen labels («Sport, Kino +3»). */
  summary: (labels: readonly string[]) => string;
  /** Label and placeholder of a facet's search («Gruppe der Quelle durchsuchen»). */
  searchIn: (facetTitle: string) => string;
  /** «Alle 471 zeigen». */
  showAll: (count: number) => string;
  /** «Weniger zeigen». */
  showLess: string;
  /** The facet's search matches no value («Kein Wert passt.»). */
  noMatch: string;
}

interface FacetPanelProps {
  facets: readonly Facet[];
  onChange: (key: string, selected: string[]) => void;
  labels: FacetPanelLabels;
  /** Formats a hit count (intlLocale; `Intl.NumberFormat`). */
  formatCount: (count: number) => string;
  /** The page's own search field, above the facets and always visible. */
  search?: ReactNode;
  /**
   * `auto`: a column beside the list from 1100 px, below that the button. `compact`: always the
   * button (a list pane with a column of its own beside it).
   */
  layout?: 'auto' | 'compact';
  /** Values shown before «Alle n zeigen» and before a facet gets its search (default 8). */
  topCount?: number;
}

interface FacetBlockProps {
  facet: Facet;
  onChange: (key: string, selected: string[]) => void;
  labels: FacetPanelLabels;
  formatCount: (count: number) => string;
  topCount: number;
}

function FacetBlock({ facet, onChange, labels, formatCount, topCount }: FacetBlockProps) {
  const bodyId = useId();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [all, setAll] = useState(false);

  const chosen = new Set(facet.selected);
  const needle = query.trim().toLocaleLowerCase();
  const matching = needle
    ? facet.values.filter((v) => v.label.toLocaleLowerCase().includes(needle))
    : facet.values;
  const rest = matching.filter((v) => !chosen.has(v.value));
  const top = all || needle ? rest : rest.slice(0, topCount);
  const shown = [...matching.filter((v) => chosen.has(v.value)), ...top];
  const hidden = rest.length - top.length;
  const searchable = facet.values.length > topCount;

  const chosenLabels = facet.values.filter((v) => chosen.has(v.value)).map((v) => v.label);
  const summary = chosenLabels.length > 0 ? labels.summary(chosenLabels) : labels.none;

  return (
    <section className={styles.facet} data-chosen={chosen.size > 0 ? '' : undefined}>
      <h3 className={styles.facetHead}>
        <button
          type="button"
          className={styles.facetToggle}
          aria-expanded={open}
          aria-controls={bodyId}
          onClick={() => setOpen(!open)}
        >
          <span className={`${styles.chevron} ${open ? styles.open : ''}`} aria-hidden="true">
            <Icon name="chevronRight" size="sm" />
          </span>
          <span className={styles.facetTitle}>{facet.title}</span>
          <span className={styles.summary}>{summary}</span>
        </button>
      </h3>
      <div id={bodyId} className={styles.facetBody} hidden={!open}>
        {facet.hint && <p className={styles.hint}>{facet.hint}</p>}
        {searchable && (
          <input
            type="search"
            className={styles.facetSearch}
            aria-label={labels.searchIn(facet.title)}
            placeholder={labels.searchIn(facet.title)}
            autoComplete="off"
            spellCheck={false}
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
        )}
        {shown.length > 0 ? (
          <CheckboxGroup
            aria-label={facet.title}
            className={styles.values}
            value={[...facet.selected]}
            onChange={(next) => onChange(facet.key, next)}
          >
            {shown.map((v) => (
              <Checkbox key={v.value} value={v.value} className={styles.value}>
                <span className={styles.box} aria-hidden="true">
                  <Icon name="check" size="sm" />
                </span>
                <span className={styles.valueLabel}>{v.label}</span>
                <span className={styles.count}>{formatCount(v.count)}</span>
              </Checkbox>
            ))}
          </CheckboxGroup>
        ) : (
          <p className={styles.hint}>{labels.noMatch}</p>
        )}
        {hidden > 0 && (
          <button type="button" className={styles.link} onClick={() => setAll(true)}>
            {labels.showAll(matching.length)}
          </button>
        )}
        {all && !needle && rest.length > topCount && (
          <button type="button" className={styles.link} onClick={() => setAll(false)}>
            {labels.showLess}
          </button>
        )}
      </div>
    </section>
  );
}

export function FacetPanel({
  facets,
  onChange,
  labels,
  formatCount,
  search,
  layout = 'auto',
  topCount = 8,
}: FacetPanelProps) {
  const facetsId = useId();
  const [open, setOpen] = useState(false);
  const active = facets.filter((f) => f.selected.length > 0).length;
  return (
    <div className={styles.panel} data-layout={layout}>
      <div className={styles.bar}>
        {search && <div className={styles.search}>{search}</div>}
        <button
          type="button"
          className={styles.toggle}
          aria-expanded={open}
          aria-controls={facetsId}
          data-active={active > 0 ? '' : undefined}
          onClick={() => setOpen(!open)}
        >
          <Icon name="sliders" size="sm" />
          {labels.toggle(active)}
        </button>
      </div>
      <div
        id={facetsId}
        role="group"
        aria-label={labels.panel}
        className={styles.facets}
        data-open={open ? '' : undefined}
      >
        {facets.map((facet) => (
          <FacetBlock
            key={facet.key}
            facet={facet}
            onChange={onChange}
            labels={labels}
            formatCount={formatCount}
            topCount={topCount}
          />
        ))}
      </div>
    </div>
  );
}

/** A chip besides the facets' own: the search text, «Diese Kanäle zeigen». */
export interface SummaryChip {
  key: string;
  label: string;
  /** Spoken name of the chip's button («Suche «sport» entfernen»). */
  removeLabel: string;
  onRemove: () => void;
}

export interface FacetSummaryLabels {
  /** Spoken name of the chips' group («Aktive Filter»). */
  group: string;
  /** Text of a facet's chip («Qualität: HD»). */
  chip: (facetTitle: string, valueLabel: string) => string;
  /** Spoken name of its button («Filter Qualität: HD entfernen»). */
  remove: (facetTitle: string, valueLabel: string) => string;
  /** «Alle Filter zurücksetzen». */
  reset: string;
  /** Shown without any filter («Kein Filter aktiv.»); nothing when left out. */
  noFilter?: string;
}

interface FacetSummaryProps {
  /** The hit count in words, set in bold («1'969 Sender»); announced politely. */
  hitCount: string;
  /** Muted words after it («in der Senderliste»). */
  hitContext?: string;
  facets: readonly Facet[];
  onChange: (key: string, selected: string[]) => void;
  /** Chips before the facets' chips. */
  extraChips?: readonly SummaryChip[];
  onReset: () => void;
  labels: FacetSummaryLabels;
}

export function FacetSummary({
  hitCount,
  hitContext,
  facets,
  onChange,
  extraChips = [],
  onReset,
  labels,
}: FacetSummaryProps) {
  const countRef = useRef<HTMLParagraphElement>(null);
  const chipsRef = useRef<HTMLDivElement>(null);
  const chips: SummaryChip[] = [
    ...extraChips,
    ...facets.flatMap((facet) =>
      facet.values
        .filter((v) => facet.selected.includes(v.value))
        .map((v) => ({
          key: `${facet.key}:${v.value}`,
          label: labels.chip(facet.title, v.label),
          removeLabel: labels.remove(facet.title, v.label),
          onRemove: () =>
            onChange(
              facet.key,
              facet.selected.filter((s) => s !== v.value),
            ),
        })),
    ),
  ];

  // A removed chip takes its button along: the focus goes to the next chip, else the one before,
  // else to the hit count (never to the page's start).
  const removeAt = (index: number, chip: SummaryChip) => {
    const buttons = [...(chipsRef.current?.querySelectorAll<HTMLElement>('[data-chip]') ?? [])];
    const next = buttons[index + 1] ?? buttons[index - 1];
    chip.onRemove();
    queueMicrotask(() => {
      if (next?.isConnected) next.focus();
      else countRef.current?.focus();
    });
  };

  return (
    <div className={styles.summaryRow}>
      <p ref={countRef} className={styles.hits} tabIndex={-1} aria-live="polite">
        <strong>{hitCount}</strong>
        {hitContext && <span className={styles.hitContext}> {hitContext}</span>}
      </p>
      {chips.length > 0 ? (
        <div ref={chipsRef} className={styles.chips} role="group" aria-label={labels.group}>
          {chips.map((chip, index) => (
            <button
              key={chip.key}
              type="button"
              className={styles.chip}
              aria-label={chip.removeLabel}
              data-chip=""
              onClick={() => removeAt(index, chip)}
            >
              <span className={styles.chipLabel}>{chip.label}</span>
              <Icon name="close" size="sm" />
            </button>
          ))}
          <button
            type="button"
            className={styles.link}
            onClick={() => {
              onReset();
              queueMicrotask(() => countRef.current?.focus());
            }}
          >
            {labels.reset}
          </button>
        </div>
      ) : (
        labels.noFilter && <p className={styles.hint}>{labels.noFilter}</p>
      )}
    </div>
  );
}
