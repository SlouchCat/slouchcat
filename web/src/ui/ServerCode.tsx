import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { encode } from 'uqr';
import { serverCodeOf, shareAddresses } from '@/lib/serverCode';
import { CopyField } from './CopyField';
import { DisclosureGroup } from './DisclosureGroup';
import { Notice } from './Notice';
import { RadioGroup } from './RadioGroup';
import styles from './ServerCode.module.css';
import { Text } from './Text';
import { TextLink } from './TextLink';

/** Light modules around the code, as the standard asks. */
const QUIET_ZONE = 4;

/** The dark modules of a matrix as one path: a bar per run of dark modules in a row. */
function modulePath(rows: readonly (readonly boolean[])[]): string {
  let path = '';
  rows.forEach((row, y) => {
    for (let x = 0; x < row.length; x += 1) {
      if (!row[x]) continue;
      const start = x;
      while (row[x + 1]) x += 1;
      path += `M${start} ${y}h${x + 1 - start}v1H${start}z`;
    }
  });
  return path;
}

function QrCode({ code, label }: { code: string; label: string }) {
  const { size, path } = useMemo(() => {
    const matrix = encode(code, { ecc: 'M', border: QUIET_ZONE });
    return { size: matrix.size, path: modulePath(matrix.data) };
  }, [code]);
  return (
    <svg
      role="img"
      aria-label={label}
      className={styles.qr}
      viewBox={`0 0 ${size} ${size}`}
      shapeRendering="crispEdges"
    >
      <rect className={styles.ground} width={size} height={size} />
      <path className={styles.modules} d={path} />
    </svg>
  );
}

interface ServerCodeProps {
  /** The server's public address; without one the code takes `ownAddress`. */
  publicUrl?: string;
  /** The address this browser is connected through (`window.location.origin`). */
  ownAddress: string;
  /** The server's public key (`getServerShare.serverKey`). */
  serverKey: string;
  /**
   * The sentence or the steps with the code. A function hears whether there is a code to scan or
   * only an address to type. Left out where there is no address either (loopback).
   */
  children?: ReactNode | ((hasCode: boolean) => ReactNode);
  /**
   * `code` (the default): the code beside its text. `address`: the text, the address and which
   * one it is, only the code folded away below them; for a phone, which cannot scan its own screen.
   */
  variant?: 'code' | 'address';
  /** False where the page has just said that this is only the own address. */
  ownHint?: boolean;
  /** Where the public address is entered; only for a reader who may do that. */
  settingsHref?: string;
  /** Opens that page in a new tab, where leaving this one would lose something. */
  settingsNewTab?: boolean;
}

/**
 * The server code (concept 35, 3.2 and section 5): a QR code with the server's address and key for
 * the phone app, the address to copy and what to know about it. Where the public address differs
 * from the own one, the reader picks which of the two goes in.
 */
export function ServerCode({
  publicUrl,
  ownAddress,
  serverKey,
  children,
  variant = 'code',
  ownHint = true,
  settingsHref,
  settingsNewTab,
}: ServerCodeProps) {
  const { t } = useTranslation();
  const [localOnly, setLocalOnly] = useState(false);
  const { everywhere, local } = shareAddresses(publicUrl, ownAddress);
  const hasChoice = everywhere !== null && local !== null && everywhere !== local;
  const isLocal = hasChoice && localOnly;
  const address = isLocal ? local : (everywhere ?? local);

  const settingsLink = settingsHref && (
    <TextLink href={settingsHref} external={settingsNewTab}>
      {t('ui.serverCode.setPublicUrl')}
    </TextLink>
  );
  if (address === null) {
    return (
      <Notice tone="warning" live={false} actions={settingsLink}>
        {t('ui.serverCode.loopback')}
      </Notice>
    );
  }

  const result = serverCodeOf(address, serverKey);
  const hasCode = 'code' in result;
  const forTyping = variant === 'address';
  const text = typeof children === 'function' ? children(hasCode) : children;
  const qr = hasCode && (
    <QrCode code={result.code} label={t('ui.serverCode.codeLabel', { address })} />
  );
  const choice = hasChoice && (
    <RadioGroup
      label={forTyping ? t('ui.serverCode.addressChoice') : t('ui.serverCode.choice')}
      hideLabel={!forTyping}
      value={isLocal ? 'local' : 'everywhere'}
      onChange={(value) => setLocalOnly(value === 'local')}
      options={[
        { value: 'everywhere', label: t('ui.serverCode.everywhere') },
        { value: 'local', label: t('ui.serverCode.localOnly') },
      ]}
    />
  );
  const localHint = isLocal && (
    <Notice tone="warning">
      {forTyping ? t('ui.serverCode.addressLocalHint') : t('ui.serverCode.localHint')}
    </Notice>
  );
  const addressField = (
    <CopyField
      label={t('ui.serverCode.address')}
      value={address}
      copyLabel={t('ui.serverCode.copy')}
      copiedMessage={t('ui.serverCode.copied')}
      copyFailedMessage={t('ui.serverCode.copyFailed')}
    />
  );
  const own = ownHint && everywhere === null && (
    <Notice tone="warning" live={false} actions={settingsLink}>
      {t('ui.serverCode.ownHint')}
    </Notice>
  );

  if (forTyping) {
    return (
      <div className={styles.text}>
        {text}
        {choice}
        {addressField}
        {localHint}
        {own}
        {/* Too long for a code says nothing to someone who types the address anyway. */}
        {!hasCode && result.problem === 'noKey' && (
          <Notice tone="danger">{t('ui.serverCode.noKey')}</Notice>
        )}
        {qr && <DisclosureGroup title={t('ui.serverCode.showAnyway')}>{qr}</DisclosureGroup>}
      </div>
    );
  }
  return (
    <div className={styles.root}>
      <div className={hasCode ? styles.layout : undefined}>
        {qr}
        <div className={styles.text}>
          {text}
          {choice}
          {localHint}
          {!hasCode && (
            <Notice tone={result.problem === 'noKey' ? 'danger' : 'warning'}>
              {t(`ui.serverCode.${result.problem}`)}
            </Notice>
          )}
          {addressField}
          {own}
          {hasCode && (
            <Text tone="secondary" variant="caption">
              {t('ui.serverCode.noPassword')}
            </Text>
          )}
        </div>
      </div>
    </div>
  );
}
