import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import type { LiveRemovalFacts } from './queries';
import styles from './RemovalFacts.module.css';

// What the confirmation says before channels leave television («Aus dem Fernsehen nehmen …» of
// «Alle Kanäle», concept 31 package 14, 20.3.5). Who is watching, what is lost (numbers, places in
// channel lists, keeping warm, favourites), what stays stored, and what of each source stays in
// television. Every number is the server's (`LiveRemovalFacts`);
// the browser only puts them into the mockup's sentences.

/** The sentences of «Geht verloren». */
export function losses(t: TFunction, facts: LiveRemovalFacts): string[] {
  const out: string[] = [];
  const sep = t('admin.tv.removal.listSeparator');
  if (facts.numbers === 1 && facts.numberLow !== undefined) {
    out.push(t('admin.tv.removal.numberFree', { number: facts.numberLow }));
  } else if (facts.numbers > 1) {
    out.push(
      t('admin.tv.removal.numbersFree', {
        count: facts.numbers,
        from: facts.numberLow,
        to: facts.numberHigh,
      }),
    );
  }
  if (facts.ownGroups.length > 0) {
    const list = facts.ownGroups
      .map((group) => t('admin.tv.removal.ownGroup', { count: group.channels, name: group.name }))
      .join(sep);
    const more = facts.ownGroupsCount - facts.ownGroups.length;
    out.push(
      t('admin.tv.removal.ownGroups', {
        list: more > 0 ? t('admin.tv.removal.staysMore', { list, count: more }) : list,
      }),
    );
  }
  if (facts.keepWarm > 0) out.push(t('admin.tv.removal.keepWarm', { count: facts.keepWarm }));
  if (facts.favorites > 0) {
    const channels = t('admin.tv.sources.channels', { count: facts.favorites });
    out.push(
      facts.favoriteProfiles > 0
        ? t('admin.tv.removal.favoritesOf', {
            channels,
            profiles: t('admin.tv.removal.favoriteProfiles', { count: facts.favoriteProfiles }),
          })
        : t('admin.tv.removal.favorites', { channels }),
    );
  }
  out.push(t('admin.tv.removal.noFetch'));
  return out;
}

/** The sentence of «Bleibt gespeichert». */
export function kept(t: TFunction, facts: LiveRemovalFacts): string {
  const items = [
    facts.keptNames > 0 ? t('admin.tv.removal.keptNames', { count: facts.keptNames }) : null,
    facts.keptMappings > 0
      ? t('admin.tv.removal.keptMappings', { count: facts.keptMappings })
      : null,
  ].filter((item): item is string => item !== null);
  if (items.length === 0) return t('admin.tv.removal.keptGeneric');
  const joined =
    items.length === 2
      ? t('admin.tv.removal.keptAnd', { first: items[0], second: items[1] })
      : items[0]!;
  return t('admin.tv.removal.kept', { items: joined });
}

/** What stays in the offer, per source: the title of its box and its first groups. */
export function remaining(
  t: TFunction,
  facts: LiveRemovalFacts,
): { sourceId: number; title: string; groups?: string }[] {
  // Channels of several sources (a selection of «Alle Kanäle»): each box names its source.
  const named = facts.remaining.length > 1;
  return facts.remaining.map((rest) => {
    const stays =
      rest.channels === 0
        ? t('admin.tv.removal.staysNone')
        : t('admin.tv.removal.stays', { count: rest.channels });
    const groups =
      rest.channels > 0 && rest.groups.length > 0
        ? rest.groups
            .map((group) =>
              t('admin.tv.removal.staysGroup', { name: group.name, count: group.channels }),
            )
            .join(t('admin.tv.removal.listSeparator'))
        : undefined;
    return {
      sourceId: rest.sourceId,
      title: named ? [stays, rest.sourceName].join(t('format.separator')) : stays,
      ...(groups ? { groups } : {}),
    };
  });
}

interface RemovalFactsProps {
  facts: LiveRemovalFacts;
  /** The level of the boxes' headings below the dialog's own (h2) or a part's heading (h3). */
  headingLevel?: 3 | 4;
}

/**
 * The facts of channels that leave the offer, in the mockup's boxes: «Gerade geschaut» (danger),
 * «Geht verloren», «Bleibt gespeichert», and per source what stays in the offer (success).
 */
export function RemovalFacts({ facts, headingLevel = 3 }: RemovalFactsProps) {
  const { t } = useTranslation();
  const Heading = headingLevel === 4 ? 'h4' : 'h3';
  const moreWatching = facts.watchingCount - facts.watching.length;
  return (
    <div className={styles.facts}>
      {facts.watchingCount > 0 && (
        <section className={styles.fact} data-tone="danger">
          <Heading className={styles.title}>{t('admin.tv.removal.watchingTitle')}</Heading>
          <ul className={styles.list}>
            {facts.watching.map((viewer) => (
              <li key={`${viewer.profileName}-${viewer.channelName}-${viewer.since}`}>
                {/* The facts name a watched channel only by its name (LiveRemovalViewer), and
                    sources repeat names: no number, rather than a wrong one. */}
                {t('admin.tv.removal.watchingNoNumber', {
                  who: viewer.profileName,
                  channel: viewer.channelName,
                })}
              </li>
            ))}
            {moreWatching > 0 && (
              <li>{t('admin.tv.removal.watchingMore', { count: moreWatching })}</li>
            )}
          </ul>
        </section>
      )}
      <section className={styles.fact}>
        <Heading className={styles.title}>{t('admin.tv.removal.losesTitle')}</Heading>
        <ul className={styles.list}>
          {losses(t, facts).map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
      </section>
      <section className={styles.fact}>
        <Heading className={styles.title}>{t('admin.tv.removal.keptTitle')}</Heading>
        <ul className={styles.list}>
          <li>{kept(t, facts)}</li>
          <li>{t('admin.tv.removal.stillInList')}</li>
        </ul>
      </section>
      {remaining(t, facts).map((rest) => (
        <section key={rest.sourceId} className={styles.fact} data-tone="ok">
          <Heading className={styles.title}>{rest.title}</Heading>
          {rest.groups && <p className={styles.text}>{rest.groups}</p>}
        </section>
      ))}
    </div>
  );
}
