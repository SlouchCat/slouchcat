import { useQuery } from '@tanstack/react-query';
import type { ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice, Skeleton } from '@/ui';
import { AriaButton, ServerCode } from '@/ui/aria';
import { serverShareQuery } from './serverShare';

type ServerShareCodeProps = Omit<
  ComponentProps<typeof ServerCode>,
  'publicUrl' | 'ownAddress' | 'serverKey'
>;

/** The server code with this server's data: loading, the error with its retry, or the code. */
export function ServerShareCode(props: ServerShareCodeProps) {
  const { t } = useTranslation();
  const share = useQuery(serverShareQuery);
  if (share.data) {
    return (
      <ServerCode
        {...props}
        publicUrl={share.data.publicUrl}
        ownAddress={window.location.origin}
        serverKey={share.data.serverKey}
      />
    );
  }
  if (share.isError) {
    return (
      <Notice
        tone="danger"
        title={problemMessage(t, share.error)}
        actions={
          <AriaButton icon="refresh" onPress={() => void share.refetch()}>
            {t('common.retry')}
          </AriaButton>
        }
      />
    );
  }
  return (
    <div aria-busy="true">
      <Skeleton shape="block" />
    </div>
  );
}
