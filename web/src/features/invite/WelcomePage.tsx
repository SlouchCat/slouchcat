import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { isHandheld } from '@/lib/handheld';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { ButtonLink, Logo, Page, Panel, Stack, Text } from '@/ui';
import { isIos } from '../offline/support';
import { ServerShareCode } from '../shared/ServerShareCode';
import styles from './WelcomePage.module.css';

function Steps({ scan }: { scan: boolean }) {
  const { t } = useTranslation();
  return (
    <ol className={styles.steps}>
      <li>{t('invite.welcome.stepOpen')}</li>
      <li>{scan ? t('invite.welcome.stepScan') : t('invite.welcome.stepType')}</li>
      <li>{t('invite.welcome.stepSignIn')}</li>
    </ol>
  );
}

/**
 * «Zugang erstellt» (concept 35, 5.1): after an accepted invitation, the way into the phone app and
 * the way on to Slouchcat. A computer shows the server code to scan; a phone, which cannot scan its
 * own screen, the address to type, and the way on comes first there.
 */
export function WelcomePage() {
  const { t } = useTranslation();
  useDocumentTitle(t('invite.welcome.title'));
  // Asked once: the page does not swap its order under someone's fingers.
  const [handheld] = useState(isHandheld);
  const [ios] = useState(() => isIos());
  const heading = useRef<HTMLHeadingElement>(null);
  // The form of the invitation is gone: keyboard and screen reader land on the news.
  useEffect(() => {
    heading.current?.focus();
  }, []);

  const goOn = (
    <ButtonLink href={paths.home} variant="primary" size="lg" block={handheld}>
      {t('invite.welcome.continue')}
    </ButtonLink>
  );
  return (
    <Page layout="formWide">
      <Stack gap={8}>
        <Logo name={t('app.name')} />
        <Stack gap={2}>
          <h1 ref={heading} tabIndex={-1} className={styles.title}>
            {t('invite.welcome.title')}
          </h1>
          <Text tone="secondary">{t('invite.welcome.intro')}</Text>
        </Stack>
        {handheld && goOn}
        <Panel as="section" aria-labelledby="welcome-app">
          <h2 id="welcome-app" className={styles.sectionTitle}>
            {t('invite.welcome.appTitle')}
          </h2>
          {/* Said before the steps, which lead nowhere on this device. */}
          {ios && <p className={styles.note}>{t('invite.welcome.iphone')}</p>}
          <ServerShareCode variant={handheld ? 'address' : 'code'}>
            {(hasCode) => <Steps scan={hasCode && !handheld} />}
          </ServerShareCode>
          {/* At a computer the phone to set up may be an iPhone; another phone needs no word of it. */}
          {!handheld && !ios && (
            <Text tone="secondary" variant="caption">
              {t('invite.welcome.iphone')}
            </Text>
          )}
        </Panel>
        {!handheld && <div>{goOn}</div>}
      </Stack>
    </Page>
  );
}
