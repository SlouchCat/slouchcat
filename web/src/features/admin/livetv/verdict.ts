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

/** Codes that are no failure of the address: a busy login, too many checks. */
const WAITS = ['live_slots_busy', 'live_too_many_requests'] as const;

const isOneOf = <T extends string>(list: readonly T[], code: string): code is T =>
  (list as readonly string[]).includes(code);

/**
 * The sentence of a probe that recognised the input; an input that needs network grants (8.4)
 * says how many and that «Hinzufügen» asks for them.
 */
export function probeVerdict(t: TFunction, probe: LiveProbe): Verdict {
  const verdict = recognised(t, probe);
  const needs = grantsSentence(t, probe);
  return needs ? { ...verdict, text: `${verdict.text} ${needs}` } : verdict;
}

/** The second sentence of a probe whose targets need a grant, or null. */
function grantsSentence(t: TFunction, probe: LiveProbe): string | null {
  const multicast = probe.grantsNeeded?.multicast ?? 0;
  const local = probe.grantsNeeded?.local ?? 0;
  const groups = t('admin.tv.grants.groupCount', { count: multicast });
  const addresses = t('admin.tv.grants.addressCount', { count: local });
  if (multicast > 0 && local > 0) return t('admin.tv.verdict.needsBoth', { groups, addresses });
  if (multicast > 0) return t('admin.tv.verdict.needs', { what: groups });
  if (local > 0) return t('admin.tv.verdict.needs', { what: addresses });
  return null;
}

function recognised(t: TFunction, probe: LiveProbe): Verdict {
  // An address in the home network is not fetched before its grant (K31-S-02): it becomes a
  // single address, and a list there goes up as a file.
  if (probe.kind === 'stream' && (probe.grantsNeeded?.local ?? 0) > 0) {
    return { tone: 'info', text: t('admin.tv.verdict.localStream') };
  }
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

/**
 * The faults of 8.4 and 8.5: a grant or the multicast groups (K31-F-33). What to do about
 * `companion_missing` depends on the companion (companion.ts), so it has no fixed sentence.
 */
const NETWORK_PROBLEMS = [
  'grant_missing',
  'address_changed',
  'no_multicast_data',
  'multicast_stopped',
  'some_groups_silent',
] as const;

/**
 * The one sentence of a network fault of a source, with what to do (8.5); null for another
 * problem, which its label in the row says. Slouchcat changes nothing at the router itself.
 */
export function networkProblem(t: TFunction, problem: string | undefined): string | null {
  return problem && isOneOf(NETWORK_PROBLEMS, problem)
    ? t(`admin.tv.networkProblems.${problem}`)
    : null;
}
