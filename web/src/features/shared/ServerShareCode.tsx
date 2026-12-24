import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState, type ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice, Skeleton } from '@/ui';
import { AriaButton, focusLost, ServerCode } from '@/ui/aria';
import { serverShareQuery } from './serverShare';

type ServerShareCodeProps = Omit<
  ComponentProps<typeof ServerCode>,
  'publicUrl' | 'ownAddress' | 'serverKey'
>;

/**
 * The server code with this server's data: loading, the error with its retry, or the code. Only an
 * answer that came since it opened is shown, never one from before that may have been changed.
 */
export function ServerShareCode(props: ServerShareCodeProps) {
  const { t } = useTranslation();
  const share = useQuery(serverShareQuery);
  const region = useRef<HTMLDivElement>(null);
  // The error stays while «Erneut versuchen» runs, so its button keeps the focus.
  const [retried, setRetried] = useState<Error | null>(null);
  const error = share.isFetching ? retried : share.error;
  const answer = share.isFetchedAfterMount && !share.isFetching && !error ? share.data : undefined;

  const focusAnswer = useRef(false);
  const retry = async () => {
    focusAnswer.current = true;
    setRetried(share.error);
    await share.refetch();
    setRetried(null);
  };
  // With the answer the button is gone: the focus goes to what came instead, the address if there
  // is one.
  const isAnswered = answer !== undefined;
  useEffect(() => {
    if (!isAnswered || !focusAnswer.current) return;
    focusAnswer.current = false;
    if (!focusLost()) return;
    const address = region.current?.querySelector<HTMLInputElement>('input[readonly]');
    (address ?? region.current)?.focus();
  }, [isAnswered]);

  const content = () => {
    if (error) {
      return (
        <Notice
          tone="danger"
          title={problemMessage(t, error)}
          actions={
            <AriaButton icon="refresh" isPending={share.isFetching} onPress={() => void retry()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      );
    }
    if (answer) {
      return (
        <ServerCode
          {...props}
          publicUrl={answer.publicUrl}
          ownAddress={window.location.origin}
          serverKey={answer.serverKey}
        />
      );
    }
    return (
      <div aria-busy="true">
        <Skeleton shape="block" />
      </div>
    );
  };
  return (
    <div ref={region} tabIndex={-1}>
      {content()}
    </div>
  );
}
