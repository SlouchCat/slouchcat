import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { FactList, Notice } from '@/ui';
import { audioText, codeText, kbpsText, videoText } from './format';
import { BlockedNotice } from './ImportView';
import type { LiveSourceTest, LiveStreamTest } from './types';

/**
 * The result of «Testen» of a source (LA-02, LA-03 step 3): what was recognised with its numbers,
 * or the error in plain words, without a password and without a path (15 section 3.3). Providers'
 * numbers of connections or expiry are never shown (LTV-017).
 */
export function SourceTestResult({
  result,
  title,
  actions,
  freeTargets,
}: {
  result: LiveSourceTest;
  /** «Test ‹Kabelanbieter Schweiz›» on the sources page; the step names it in the form. */
  title?: string;
  /** «Als Einzelstrom anlegen» for an HLS manifest entered as a list. */
  actions?: ReactNode;
  /**
   * «Testen» of an existing source: «Diese Ziele freigeben». With it, the networks and ports of
   * the list outside the targets follow the result as in the preview of a new source (15 3.4).
   */
  freeTargets?: ReactNode;
}) {
  const rows = result.localNotAllowed ?? [];
  if (freeTargets === undefined || rows.length === 0)
    return <TestNotice result={result} title={title} actions={actions} />;
  return (
    <>
      <TestNotice result={result} title={title} actions={actions} />
      <BlockedNotice
        count={rows.reduce((sum, row) => sum + row.entries, 0)}
        rows={rows}
        state="preview"
        action={freeTargets}
      />
    </>
  );
}

function TestNotice({
  result,
  title,
  actions,
}: {
  result: LiveSourceTest;
  title: string | undefined;
  actions: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const count = (value: number | undefined) => (value === undefined ? '–' : number.format(value));
  if (result.result === 'error' && result.localHint) {
    // Only an address the reader typed himself is named (O-10); nothing connected to it.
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
    const code = result.error;
    return (
      <Notice tone="danger" title={title ?? t('admin.live.test.failed')} actions={actions}>
        {[
          codeText(t, code),
          result.errorLine !== undefined
            ? t('admin.live.test.line', { line: number.format(result.errorLine) })
            : undefined,
          code === 'drm' ? t('admin.live.responsibility.v5') : undefined,
          code === 'hls_manifest_not_list' ? t('admin.live.test.manifest') : undefined,
          code === 'local_not_allowed' ? t('admin.live.test.notConnected') : undefined,
        ]
          .filter(Boolean)
          .join(' ')}
      </Notice>
    );
  }
  if (result.result === 'playlist') {
    return (
      <Notice tone="info" title={title ?? t('admin.live.test.playlist')} actions={actions}>
        <FactList
          facts={[
            [t('admin.live.test.entries'), count(result.playlist?.entries)],
            [t('admin.live.test.groups'), count(result.playlist?.groups)],
            [t('admin.live.test.withLogo'), count(result.playlist?.withLogo)],
          ]}
        />
      </Notice>
    );
  }
  if (result.result === 'xtream_ok') {
    return (
      <Notice tone="info" title={title ?? t('admin.live.test.xtream')} actions={actions}>
        <FactList
          facts={[
            [t('admin.live.test.liveChannels'), count(result.xtream?.liveChannels)],
            [t('admin.live.test.categories'), count(result.xtream?.categories)],
          ]}
        />
      </Notice>
    );
  }
  return (
    <Notice tone="info" title={title ?? t('admin.live.test.stream')} actions={actions}>
      {result.stream ? <StreamFacts test={result.stream} /> : null}
    </Notice>
  );
}

/** What one check of a stream found (LA-06 «Testen», LA-13 «Prüfen»). */
export function StreamFacts({ test }: { test: LiveStreamTest }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const ms = (value: number | undefined) =>
    value === undefined
      ? '–'
      : t('admin.live.test.seconds', {
          value: new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(value / 1000),
        });
  return (
    <FactList
      facts={[
        [
          t('admin.live.test.reachable'),
          test.reachable ? t('admin.live.test.yes') : codeText(t, test.code),
        ],
        [t('admin.live.test.response'), ms(test.responseMs)],
        [t('admin.live.test.firstFrame'), ms(test.firstFrameMs)],
        [t('admin.live.tech.video'), videoText(t, test.params, locale) ?? '–'],
        [t('admin.live.tech.audio'), audioText(t, test.params) ?? '–'],
        [
          t('admin.live.tech.subtitles'),
          test.params?.subtitles?.length
            ? test.params.subtitles.join(t('format.listSeparator'))
            : '–',
        ],
        [t('admin.live.tech.bitrate'), kbpsText(test.params?.bitrateKbps, locale) ?? '–'],
        ...(test.noAudio
          ? ([[t('admin.live.test.noAudio'), t('admin.live.test.yes')]] as const)
          : []),
      ]}
    />
  );
}
