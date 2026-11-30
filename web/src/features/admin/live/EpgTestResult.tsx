import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { FactList, Notice, Text } from '@/ui';
import { clockText, codeText } from './format';
import type { LiveEpgSourceTest } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/**
 * The result of «Quelle testen» of an EPG source (LA-10, 09 2.4): format, compression, channels,
 * time span and offsets of the first 5 MiB, and «Laut dieser Quelle läuft jetzt …» with the time
 * zone and the shift of the form, so a wrong offset shows before anything is stored. An error in
 * plain words with its byte position; an address in the home network without a target says that
 * nothing connected.
 */
export function EpgTestResult({
  result,
  title,
  zone,
  actions,
}: {
  result: LiveEpgSourceTest;
  /** «Test ‹XMLTV Beispiel›» on the page; the form names no source. */
  title?: string;
  /** The zone the times without an offset were read in (the form's choice). */
  zone: string;
  /** «Ziel bestätigen» for an address in the home network. */
  actions?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = new Intl.NumberFormat(locale);
  if (result.result === 'error' && result.localHint) {
    const hint = result.localHint;
    return (
      <Notice
        tone="warning"
        title={t('admin.live.test.localHint', {
          address: [hint.hostname, hint.address].filter(Boolean).join(t('format.listSeparator')),
        })}
        actions={actions}
      >
        {t('admin.live.test.notConnected')}
      </Notice>
    );
  }
  if (result.result === 'error') {
    return (
      <Notice tone="danger" title={title ?? t('admin.live.epg.test.failed')} actions={actions}>
        {[
          codeText(t, result.error, 'epg'),
          result.errorOffset !== undefined
            ? t('admin.live.epg.test.offset', { offset: number.format(result.errorOffset) })
            : undefined,
          result.error === 'local_not_allowed' ? t('admin.live.test.notConnected') : undefined,
        ]
          .filter(Boolean)
          .join(' ')}
      </Notice>
    );
  }
  const count = (value: number | undefined) => (value === undefined ? '–' : number.format(value));
  const span =
    result.from !== undefined && result.to !== undefined
      ? t('admin.live.epg.test.spanValue', {
          from: clockText(result.from, now, locale),
          to: clockText(result.to, now, locale),
        })
      : '–';
  const offsets = result.offsets ?? [];
  const samples = result.nowSamples ?? [];
  return (
    <Notice tone="info" title={title ?? t('admin.live.epg.test.ok')} actions={actions}>
      <div className={styles.stack}>
        <FactList
          facts={[
            [
              t('admin.live.epg.test.compression'),
              t(`admin.live.epg.test.packed.${result.compression ?? 'none'}`),
            ],
            [
              t('admin.live.epg.test.read'),
              [
                result.bytesRead === undefined ? '–' : formatBytes(result.bytesRead, locale),
                result.truncated ? t('admin.live.epg.test.truncated') : undefined,
              ]
                .filter(Boolean)
                .join(t('format.separator')),
            ],
            [t('admin.live.epg.test.channels'), count(result.channels)],
            [t('admin.live.epg.test.programmes'), count(result.programmes)],
            [t('admin.live.epg.test.span'), span],
            [
              t('admin.live.epg.test.offsets'),
              offsets.length > 0
                ? offsets.join(t('format.listSeparator'))
                : t('admin.live.epg.test.noOffsets', { zone }),
            ],
          ]}
        />
        <h4 className={styles.sectionTitle}>{t('admin.live.epg.test.nowTitle')}</h4>
        {samples.length === 0 ? (
          <Text tone="secondary">{t('admin.live.epg.test.nowNone')}</Text>
        ) : (
          <ul className={styles.rows} aria-label={t('admin.live.epg.test.nowTitle')}>
            {samples.map((sample) => (
              <li key={sample.xmltvId} className={styles.row}>
                <span className={styles.rowHead}>
                  <span className={styles.rowTitle}>{sample.displayName}</span>
                </span>
                <span className={styles.detail}>
                  {sample.now
                    ? t('admin.live.epg.test.nowValue', {
                        time: clockText(sample.now.start, now, locale),
                        title: sample.now.title,
                      })
                    : t('admin.live.epg.test.nowNothing')}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Notice>
  );
}
