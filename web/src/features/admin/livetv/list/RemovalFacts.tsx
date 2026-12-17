import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import type { LiveRemovalFacts } from '../queries';
import styles from './SourceList.module.css';

// What the removal part of «Übernehmen» says before channels leave the offer (concept 31 package 14,
// 20.3.5; the owner's decision): who is watching, what is lost, what stays stored, where they
// become exceptions, and what of the source stays in the offer. Every number is the server's
// (`LiveRemovalFacts`); the browser only puts them into the mockup's sentences.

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
    out.push(
      t('admin.tv.filter.chips.value', {
        facet: t('liveTv.favorites'),
        value: t('admin.tv.sources.channels', { count: facts.favorites }),
      }),
    );
  }
  if (facts.droppedGroupsCount > 0) {
    out.push(
      facts.droppedGroups.length > 0
        ? t('admin.tv.removal.emptyGroupsNamed', {
            count: facts.droppedGroupsCount,
            names: facts.droppedGroups.map((name) => `«${name}»`).join(sep),
          })
        : t('admin.tv.removal.emptyGroups', { count: facts.droppedGroupsCount }),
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

/** Where the channels become exceptions of a chosen group, which keeps following. */
export function exceptions(t: TFunction, facts: LiveRemovalFacts): string | null {
  if (facts.exceptionsCount === 0) return null;
  const names = facts.exceptions.map((group) => `«${group.title}»`);
  const more = facts.exceptionsCount - names.length;
  if (more > 0) {
    return t('admin.tv.removal.exceptionsMore', {
      names: names.join(t('admin.tv.removal.listSeparator')),
      count: more,
    });
  }
  if (names.length === 1) {
    return t('admin.tv.removal.exceptionsOne', { name: facts.exceptions[0]!.title });
  }
  return t('admin.tv.removal.exceptionsMany', {
    names: names.join(t('admin.tv.removal.listSeparator')),
  });
}

/** What stays in the offer, per source with its first groups. */
export function remaining(t: TFunction, facts: LiveRemovalFacts): string[] {
  const sep = t('admin.tv.removal.listSeparator');
  return facts.remaining.map((rest) => {
    if (rest.channels === 0) return t('admin.tv.removal.staysNone');
    const stays = t('admin.tv.removal.stays', { count: rest.channels });
    if (rest.groups.length === 0) return stays;
    const list = rest.groups
      .map((group) => t('admin.tv.removal.staysGroup', { name: group.name, count: group.channels }))
      .join(sep);
    return t('admin.tv.filter.chips.value', { facet: stays, value: list });
  });
}

interface RemovalFactsProps {
  facts: LiveRemovalFacts;
}

export function RemovalFacts({ facts }: RemovalFactsProps) {
  const { t } = useTranslation();
  const more = facts.watchingCount - facts.watching.length;
  const exception = exceptions(t, facts);
  return (
    <div className={styles.facts}>
      {facts.watching.length > 0 && (
        <div className={styles.factBlock}>
          <h4 className={styles.factTitle}>{t('admin.tv.removal.watchingTitle')}</h4>
          <ul className={styles.factList}>
            {facts.watching.map((viewer) => (
              <li key={`${viewer.profileName}-${viewer.channelName}-${viewer.since}`}>
                {t('admin.tv.removal.watching', {
                  who: viewer.profileName,
                  channel: viewer.channelName,
                  // The contract names no number of the watched channel (LiveRemovalViewer).
                  number: '–',
                })}
              </li>
            ))}
            {more > 0 && <li>{t('admin.tv.removal.watchingMore', { count: more })}</li>}
          </ul>
        </div>
      )}
      <div className={styles.factBlock}>
        <h4 className={styles.factTitle}>{t('admin.tv.removal.losesTitle')}</h4>
        <ul className={styles.factList}>
          {losses(t, facts).map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
      </div>
      <div className={styles.factBlock}>
        <h4 className={styles.factTitle}>{t('admin.tv.removal.keptTitle')}</h4>
        <ul className={styles.factList}>
          <li>{kept(t, facts)}</li>
          <li>{t('admin.tv.removal.stillInList')}</li>
          {exception && <li>{exception}</li>}
          {remaining(t, facts).map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
      </div>
    </div>
  );
}
