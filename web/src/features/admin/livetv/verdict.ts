import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import type { LiveProbe, LiveSyncResult } from './queries';

// The one sentence under the address (concept 31, 9.1 step 4, K31-F-01): what the input is, or
// the class of why it cannot become a source, never a text of the other side. The same sentences
// answer a refused «Hinzufügen» and a failed «Aktualisieren».

/** A sentence and how it reads: recognised, a failure, or something to wait for. */
export interface Verdict {
  text: string;
  tone: 'info' | 'warning' | 'danger';
}

/**
 * The problem codes of a probe that name a class (`LiveProbeFailed`, 409 and 429 of
 * `probeLiveSource`); each has its own sentence.
 */
const FAILURES = [
  'unreachable',
  'timeout',
  'not_tv_data',
  'html_page',
  'rtsp_not_supported',
  'encrypted_hls',
  'separate_audio',
  'local_not_allowed',
  'login_failed',
  'account_expired',
] as const;

/** Codes that are no failure of the address: a busy login, sandbox mode, too many checks. */
const WAITS = ['live_slots_busy', 'sandbox', 'live_too_many_requests'] as const;

const isOneOf = <T extends string>(list: readonly T[], code: string): code is T =>
  (list as readonly string[]).includes(code);

/** The sentence of a probe that recognised the input. */
export function probeVerdict(t: TFunction, probe: LiveProbe): Verdict {
  if (probe.kind === 'list') {
    const groups = probe.groups?.length ?? 0;
    const count = probe.channels ?? 0;
    return {
      tone: 'info',
      text:
        groups > 0
          ? t('admin.tv.verdict.listWithGroups', {
              count,
              groups: t('admin.tv.verdict.groups', { count: groups }),
            })
          : t('admin.tv.verdict.list', { count }),
    };
  }
  if (probe.kind === 'xtream') {
    return {
      tone: 'info',
      text: t('admin.tv.verdict.xtream', { username: probe.xtream?.username ?? '' }),
    };
  }
  return { tone: 'info', text: t(`admin.tv.verdict.${probe.kind}`) };
}

/**
 * The sentence of an error that names a class, or null for any other error (a form or a page
 * shows those as it always does).
 */
export function errorVerdict(t: TFunction, error: unknown): Verdict | null {
  if (!isApiError(error)) return null;
  const code = error.code;
  if (isOneOf(FAILURES, code)) return { tone: 'danger', text: t(`admin.tv.verdict.${code}`) };
  if (isOneOf(WAITS, code)) return { tone: 'warning', text: t(`admin.tv.verdict.${code}`) };
  return null;
}

/** The one sentence of a sync that went through. */
export const syncMessage = (t: TFunction, name: string, result: LiveSyncResult) =>
  t('admin.tv.sync.done', {
    name,
    added: result.added,
    changed: result.changed,
    missing: result.missing,
  });
