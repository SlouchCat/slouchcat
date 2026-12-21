import type { BrowseRoot, DirectoryEntry, DirectoryListing } from '@slouchcat/api-client';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice, Skeleton, Text } from '@/ui';
import { AriaButton, FormDialog, PathList, TextField, type PathItem } from '@/ui/aria';
import { browseRootsQuery, directoryQuery } from './pathBrowser';
import styles from './PathBrowserDialog.module.css';

interface PathBrowserDialogProps {
  isOpen: boolean;
  onOpenChange: (isOpen: boolean) => void;
  /** The folder field's value; a path below a root opens the dialog in that folder. */
  currentPath: string;
  /**
   * "Apply": the chosen absolute path goes into the folder field. With `source` it comes with the
   * root and the path below it (`place`), the form a request of a folder below a root takes.
   */
  onApply: (path: string, place?: PathPlace) => void;
  /**
   * Only the roots of this source (N-13): `configured` lists only the roots of
   * `SLOUCHCAT_BROWSE_ROOTS`, for a folder the server takes only below one of them (the recording
   * folder). "OK" then hands on only a path below such a root; another says so at the field.
   */
  source?: BrowseRoot['source'];
  /** Focused after "Apply" instead of the button that opened the dialog (the folder field). */
  returnFocus?: RefObject<HTMLElement | null>;
}

/** Where the dialog stands: no root chosen yet, or a directory below one. */
interface Position {
  rootId: string;
  rel: string;
}

/** A chosen folder as a root and the path below it, with its absolute path. */
export interface PathPlace extends Position {
  path: string;
}

const NO_ROOT: Position = { rootId: '', rel: '' };

/**
 * The folder picker of the library form (idea 02, E18): a path field on top, the list below it,
 * "OK" at the bottom -- the shape Marco picked after comparing the plan with Emby. Typing and
 * clicking lead to the same place: marking a row writes its path into the field, "Gehe zu" takes
 * the list to what was typed, and "OK" hands the field's value on.
 *
 * It starts on the browsable roots -- or in the folder the field already names -- goes one level
 * down per Enter and back up with Backspace. The Backspace and left-arrow grip sits on the list
 * (PathList.onKeyDown), not on the dialog, so the path field keeps both keys for editing.
 *
 * Everything it shows comes from the server: which roots exist, what lies below them, which
 * folder belongs to a library already. The client decides no path (plan 2.1, principle 1): a
 * typed path that lies below no root is handed on and the server answers it when the form is
 * submitted. With `source` "OK" hands on a root and the path below it, so a path below none of
 * the offered roots stays in the field and says so (N-13); the server still decides the folder.
 */
export function PathBrowserDialog({
  isOpen,
  onOpenChange,
  currentPath,
  onApply,
  returnFocus,
  source,
}: PathBrowserDialogProps) {
  const { t } = useTranslation();
  // null: the user has not navigated yet, so the dialog stands where the field points -- or on
  // the roots when the field is empty or names something below none of them. Derived, not an
  // effect: the start follows the roots as soon as they arrive, without a second render pass.
  const [position, setPosition] = useState<Position | null>(null);
  // What was typed by hand, or null while nothing was. close() sets it back to null, which is
  // the reset -- derived, not an effect, so no render shows a path from the last time the dialog
  // was open.
  const [draft, setDraft] = useState<string | null>(null);
  const [goToMissed, setGoToMissed] = useState(false);

  const roots = useQuery({ ...browseRootsQuery, enabled: isOpen });
  // With `source` the other roots are not offered at all (N-13). Only the data is derived: the
  // query result itself stays as it is, so its tracked properties keep working (hint 3).
  const rootList = source ? roots.data?.filter((root) => root.source === source) : roots.data;
  // Where the dialog stands before anything was clicked: the folder the field names, or the one
  // configured root when there is only one. Emby opens in a folder, not on a list of mount
  // points, and with a single root that list holds exactly one row to click through.
  const here =
    position ?? startPosition(rootList, currentPath) ?? soleRoot(rootList) ?? NO_ROOT;
  const atRoots = here.rootId === '';
  const dir = useInfiniteQuery(directoryQuery(here.rootId, here.rel, isOpen && !atRoots));
  const listing = lastPage(dir.data?.pages);
  // `keepPreviousData` holds the rows of the directory we came from on screen while the next one
  // loads, so the list keeps the focus. Everything but those rows -- the path, the warnings, the
  // way up and what "Apply" writes -- waits for the answer, or it would describe the wrong folder.
  const shown = listing?.rootId === here.rootId && listing.rel === here.rel ? listing : undefined;
  // What "OK" hands on: what was typed, else the folder the dialog stands in, else the value of
  // the field outside. Standing somewhere and offering something else would be a trap -- in Emby
  // the field and the list always say the same thing.
  const field = draft ?? shown?.path ?? currentPath;

  const close = () => {
    setPosition(null);
    setDraft(null);
    setGoToMissed(false);
    onOpenChange(false);
  };
  const goTo = (next: Position, path?: string) => {
    setPosition(next);
    setGoToMissed(false);
    if (path !== undefined) setDraft(path);
  };
  // "Gehe to": the list follows what was typed, when the server's root list knows a root it lies
  // below. It does not: the field keeps the text and says so, because this dialog decides no
  // path -- the server does, when the form is submitted.
  const goToTyped = () => {
    // Before the roots have arrived nothing can be matched against them, and saying "below no
    // browsable folder" then would be a verdict about a list the dialog has not seen yet.
    if (roots.isPending) return;
    const target = startPosition(rootList, field.trim());
    if (!target) {
      setGoToMissed(true);
      return;
    }
    goTo(target);
  };
  const enter = (id: string) => {
    if (atRoots) {
      const root = rootList?.find((r) => r.id === id);
      if (root?.browsable) goTo({ rootId: root.id, rel: '' }, root.path);
      return;
    }
    const entry = shown?.entries.find((e) => e.rel === id);
    if (entry && !entry.symlink) goTo({ rootId: here.rootId, rel: entry.rel }, entry.path);
  };
  // Back to the roots whenever the current directory is unknown -- still loading, or the server
  // refused it. Going nowhere would strand the keyboard in a folder it cannot leave.
  const up = () => {
    if (atRoots) return;
    if (!shown || shown.atRoot) {
      goTo(NO_ROOT);
      return;
    }
    goTo({ rootId: here.rootId, rel: shown.parentRel ?? '' });
  };
  // Backspace and Left go up, Right goes down: the two keys a file dialog is expected to answer
  // to. The ListBox brings the rest (arrows, Home, End, Enter). The grip sits on the list, not
  // on the dialog, so Backspace in the path field above still edits the text (E18).
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === 'Backspace' || event.key === 'ArrowLeft') {
      event.preventDefault();
      up();
      return;
    }
    if (event.key === 'ArrowRight') {
      // The rows carry no selection any more, so the row under the focus is read from the DOM:
      // react-aria writes its key there.
      const key = (event.target as HTMLElement | null)
        ?.closest('[role="option"]')
        ?.getAttribute('data-key');
      if (key) {
        event.preventDefault();
        enter(key);
      }
    }
  };

  const items = atRoots ? rootItems(t, rootList) : entryItems(t, listing?.entries);
  const pending = atRoots ? roots.isPending : dir.isPending;
  // A later page that failed keeps the rows read so far; its own notice offers to read it again.
  const error = atRoots ? roots.error : dir.isFetchNextPageError ? null : dir.error;

  return (
    <FormDialog
      isOpen={isOpen}
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={t('library.browse.title')}
      initialFocus='[role="option"]'
      returnFocus={returnFocus}
      size="wide"
    >
      <div className={styles.body}>
        <div className={styles.field}>
          <TextField
            label={t('library.browse.folder')}
            value={field}
            onChange={(value) => {
              setDraft(value);
              setGoToMissed(false);
            }}
            mono
            autoComplete="off"
            spellCheck="false"
          />
          <AriaButton icon="refresh" onPress={goToTyped}>
            {t('library.browse.goTo')}
          </AriaButton>
        </div>
        {goToMissed && (
          <Notice tone="warning" live={false}>
            {t(source ? 'library.browse.notUnderSource' : 'library.browse.notUnderRoot', {
              name: 'SLOUCHCAT_BROWSE_ROOTS',
            })}
          </Notice>
        )}
        <div className={styles.head}>
          <p className={styles.path}>{atRoots ? t('library.browse.roots') : (shown?.path ?? '')}</p>
          {shown && (
            <Text tone="secondary" variant="caption">
              {[
                shown.fsType && t('admin.libraries.fsType', { type: shown.fsType }),
                shown.watch && t(`admin.libraries.watch.${shown.watch}`),
              ]
                .filter(Boolean)
                .join(t('format.separator'))}
            </Text>
          )}
        </div>
        {shown?.warning && (
          <Notice
            tone="warning"
            live={false}
            title={t(`setup.library.warning.${shown.warning}.title`)}
          >
            {t(`setup.library.warning.${shown.warning}.body`)}
          </Notice>
        )}
        {shown?.problem && (
          <Notice tone="warning" live={false}>
            {t(
              `library.browse.${shown.problem === 'not_readable' ? 'notReadable' : 'notDirectory'}`,
            )}
          </Notice>
        )}
        {shown?.truncated && (
          <Notice tone="warning" live={false}>
            {t('library.browse.truncated')}
          </Notice>
        )}
        {error && <Notice tone="danger">{problemMessage(t, error)}</Notice>}
        {pending && <Skeleton shape="block" />}
        {!pending && !error && (
          <PathList
            // A fresh list per directory the server answered with, so the focus moves to the
            // first row of that directory. Keyed on the position instead, it would remount while
            // the previous rows are still on screen and focus one of those (PathList.autoFocus).
            key={atRoots ? 'roots' : `${listing?.rootId ?? ''}:${listing?.rel ?? ''}`}
            autoFocus
            label={t('library.browse.list')}
            items={items}
            onAction={enter}
            onKeyDown={onKeyDown}
            // The next page of a long folder as the list nears its end (concept 18 C-3).
            onLoadMore={
              !atRoots && dir.hasNextPage && !dir.isFetchingNextPage && !dir.isError
                ? () => void dir.fetchNextPage()
                : undefined
            }
            emptyText={
              atRoots
                ? t('library.browse.emptyRoots', { name: 'SLOUCHCAT_BROWSE_ROOTS' })
                : t('library.browse.empty')
            }
          />
        )}
        {!atRoots && dir.isFetchNextPageError && (
          <Notice
            tone="danger"
            live={false}
            actions={
              <AriaButton icon="refresh" onPress={() => void dir.fetchNextPage()}>
                {t('common.retry')}
              </AriaButton>
            }
          >
            {problemMessage(t, dir.error)}
          </Notice>
        )}
        <div className={styles.actions}>
          <AriaButton icon="back" isDisabled={atRoots} onPress={up}>
            {t('library.browse.upOneLevel')}
          </AriaButton>
          <div className={styles.spacer} />
          <AriaButton variant="ghost" onPress={close}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            variant="primary"
            isDisabled={field.trim() === ''}
            onPress={() => {
              const path = field.trim();
              if (source) {
                // Only a path below one of the offered roots, as the root and the path below it
                // (without a slash at its end). Before the roots have arrived nothing can be
                // matched, as for "Gehe zu" (hint 1).
                if (roots.isPending) return;
                const place = startPosition(rootList, path);
                if (!place) {
                  setGoToMissed(true);
                  return;
                }
                onApply(path, { ...place, rel: place.rel.replace(/\/+$/, ''), path });
              } else onApply(path);
              close();
            }}
          >
            {t('library.browse.apply')}
          </AriaButton>
        </div>
      </div>
    </FormDialog>
  );
}

/** The newest page carries the state of the directory; the entries of all pages are shown. */
function lastPage(pages: DirectoryListing[] | undefined): DirectoryListing | undefined {
  const last = pages?.at(-1);
  if (!last) return undefined;
  return { ...last, entries: (pages ?? []).flatMap((page) => page.entries) };
}

/**
 * The root and the path below it that `path` names, or undefined when it lies below none of the
 * browsable roots. The longest matching root wins, so a library root below a configured one
 * opens as itself.
 */
function startPosition(roots: BrowseRoot[] | undefined, path: string): Position | undefined {
  if (path === '' || !roots) return undefined;
  let best: Position | undefined;
  let bestLength = -1;
  for (const root of roots) {
    if (root.browsable === false || root.path.length <= bestLength) continue;
    if (path === root.path) {
      best = { rootId: root.id, rel: '' };
      bestLength = root.path.length;
    } else if (path.startsWith(`${root.path.replace(/\/$/, '')}/`)) {
      best = { rootId: root.id, rel: path.slice(root.path.replace(/\/$/, '').length + 1) };
      bestLength = root.path.length;
    }
  }
  return best;
}

function rootItems(t: TFunction, roots: BrowseRoot[] | undefined): PathItem[] {
  return (roots ?? []).map((root) => ({
    id: root.id,
    name: root.path,
    // A root that cannot be entered says so first: it is almost always a library root too, and
    // "belongs to library X" alone would leave Enter looking broken.
    note:
      root.browsable === false
        ? t('library.browse.closedRoot')
        : root.libraryName
          ? t('library.browse.inLibrary', { name: root.libraryName })
          : undefined,
    closed: root.browsable === false,
  }));
}

function entryItems(t: TFunction, entries: DirectoryEntry[] | undefined): PathItem[] {
  return (entries ?? []).map((entry) => ({
    id: entry.rel,
    name: entry.name,
    note: entry.symlink
      ? t('library.browse.symlink')
      : entry.libraryName
        ? t('library.browse.inLibrary', { name: entry.libraryName })
        : undefined,
    closed: entry.symlink === true,
  }));
}

/**
 * The one configured root to open in, or undefined when there are several (then the list of roots
 * is a real choice and the dialog shows it). Library roots do not count: they are listed so a
 * folder can carry its library's name, and one of them is no place to start.
 */
function soleRoot(roots: BrowseRoot[] | undefined): Position | undefined {
  const configured = (roots ?? []).filter(
    (root) => root.source === 'configured' && root.browsable !== false,
  );
  const [only] = configured;
  return configured.length === 1 && only ? { rootId: only.id, rel: '' } : undefined;
}
