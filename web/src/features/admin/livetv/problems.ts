import type { i18n as I18n, TFunction } from 'i18next';
import type { LiveStatusProblem } from './queries';
import { networkProblem } from './verdict';

// The problems of the overview (concept 31, 11.6): a label and what to do per kind. The kinds are
// a string in the contract (the source problems, `unsteady`, `untrusted_proxy`, `guide_failed`,
// `proxy_names_no_device`, and whatever the server adds later): a text is looked up by the kind,
// and a kind without one gets a neutral label instead of nothing.

/** The class of a failed programme load (`detail` of `guide_failed`), or null when unknown. */
function guideClass(t: TFunction, i18n: I18n, problem: LiveStatusProblem): string | null {
  const key = `admin.tv.guide.problems.${problem.detail ?? ''}`;
  return problem.detail && i18n.exists(key) ? t(key as never) : null;
}

/** What went wrong, one line: the kind's label, for `guide_failed` with its class. */
export function problemLabel(t: TFunction, i18n: I18n, problem: LiveStatusProblem): string {
  const key = `admin.tv.problems.${problem.kind}`;
  const label = i18n.exists(key) ? t(key as never) : t('admin.tv.problems.other');
  const cause = problem.kind === 'guide_failed' ? guideClass(t, i18n, problem) : null;
  return cause ? t('admin.tv.overview.withClass', { label, cause }) : label;
}

/** What to do about it, or null when the page has no sentence for the kind. */
export function problemHint(t: TFunction, i18n: I18n, problem: LiveStatusProblem): string | null {
  const network = networkProblem(t, problem.kind);
  if (network) return network;
  const key = `admin.tv.hints.${problem.kind}`;
  return i18n.exists(key) ? t(key as never) : null;
}
