import { draftsOfTargets, writeOfTargets, type NetTargetDraft } from './netTargets';
import type { UploadedFile } from './sourceDraft';
import type { LiveEpgSource, LiveEpgSourceKind, LiveEpgSourceWrite } from './types';

/** The kinds of an EPG source in the order of the form (09 2.1): address, file, Xtream. */
export const EPG_SOURCE_KINDS = [
  'url',
  'file',
  'xtream',
] as const satisfies readonly LiveEpgSourceKind[];

/** The default interval of an address and of Xtream: every 24 hours (09 2.5). */
export const EPG_DEFAULT_EVERY = 1440;

/** Times without an offset count as UTC unless the source says otherwise (09 2.4, XMLTV DTD). */
export const EPG_DEFAULT_ZONE = 'UTC';

/** What the form of an EPG source holds before «Speichern»; the address is only ever typed. */
export interface EpgDraft {
  kind: LiveEpgSourceKind;
  name: string;
  /** A new XMLTV address; empty keeps the stored one. */
  url: string;
  /** The stored address is being replaced («Neue Adresse eingeben»). */
  replaceUrl: boolean;
  /** The address the list of this channel source names (`url-tvg`, Z-6), instead of a typed one. */
  offerSourceId?: number;
  /** An uploaded XMLTV file (kind `file`); a new one replaces the stored file. */
  upload?: UploadedFile;
  /** The Xtream source whose `xmltv.php` is read (kind `xtream`), as the select holds it. */
  inputSourceId: string;
  /** «Zeiten ohne Angabe gelten als»: `UTC` or an IANA zone. */
  naiveTimeZone: string;
  /** «Verschiebung», −720 to +720 minutes. */
  shiftMinutes: number;
  /** The interval in minutes, 0 = only by hand; not for a file. */
  everyMinutes: number;
  /** The fixed targets in the home network of the source (kind `url`, only `tcp`). */
  targets: NetTargetDraft[];
  /** V-3 is ticked for the new targets. */
  targetsConfirmed: boolean;
}

export const emptyEpgDraft = (offerSourceId?: number): EpgDraft => ({
  kind: 'url',
  name: '',
  url: '',
  replaceUrl: false,
  ...(offerSourceId !== undefined ? { offerSourceId } : {}),
  inputSourceId: '',
  naiveTimeZone: EPG_DEFAULT_ZONE,
  shiftMinutes: 0,
  everyMinutes: EPG_DEFAULT_EVERY,
  targets: [],
  targetsConfirmed: false,
});

export const draftOfEpgSource = (source: LiveEpgSource): EpgDraft => ({
  kind: source.kind,
  name: source.name,
  url: '',
  replaceUrl: false,
  inputSourceId: source.inputSourceId === undefined ? '' : String(source.inputSourceId),
  naiveTimeZone: source.naiveTimeZone,
  shiftMinutes: source.shiftMinutes,
  everyMinutes: source.everyMinutes ?? EPG_DEFAULT_EVERY,
  targets: draftsOfTargets(source.localTargets),
  targetsConfirmed: false,
});

/** A file has no interval: only a new upload changes it (09 2.1). */
export const hasInterval = (kind: LiveEpgSourceKind) => kind !== 'file';

/** Only an address of its own may reach fixed targets; Xtream uses those of its source (09 2.1). */
export const hasOwnTargets = (kind: LiveEpgSourceKind) => kind === 'url';

/**
 * The body of «Speichern»: everything for a new source, only what differs for a stored one
 * (absent fields stay unchanged). The address is sent only when typed, never read back (T-28).
 */
export function writeOfEpg(draft: EpgDraft, stored?: LiveEpgSource): LiveEpgSourceWrite {
  const body: LiveEpgSourceWrite = {};
  const name = draft.name.trim();
  if (!stored) {
    body.kind = draft.kind;
    body.name = name;
  } else if (name !== '' && name !== stored.name) body.name = name;
  const url = draft.url.trim();
  if (draft.kind === 'url') {
    if (!stored && draft.offerSourceId !== undefined && url === '')
      body.offerSourceId = draft.offerSourceId;
    else if (url !== '' && (!stored || draft.replaceUrl)) body.url = url;
  }
  if (draft.kind === 'file' && draft.upload) body.uploadId = draft.upload.id;
  if (draft.kind === 'xtream' && draft.inputSourceId !== '') {
    const input = Number(draft.inputSourceId);
    if (!stored || input !== stored.inputSourceId) body.inputSourceId = input;
  }
  if (!stored || draft.naiveTimeZone !== stored.naiveTimeZone)
    body.naiveTimeZone = draft.naiveTimeZone;
  if (!stored || draft.shiftMinutes !== stored.shiftMinutes) body.shiftMinutes = draft.shiftMinutes;
  if (
    hasInterval(draft.kind) &&
    (!stored || draft.everyMinutes !== (stored.everyMinutes ?? EPG_DEFAULT_EVERY))
  )
    body.everyMinutes = draft.everyMinutes;
  if (hasOwnTargets(draft.kind)) {
    const targets = writeOfTargets(
      draft.targets,
      stored?.localTargets ?? (stored ? [] : undefined),
    );
    if (targets) body.localTargets = targets;
  }
  return body;
}

/** What is missing before «Speichern» of a new source, said at its field. */
export type EpgDraftProblem = 'name' | 'url' | 'file' | 'xtream';

export function epgDraftProblem(draft: EpgDraft, stored?: LiveEpgSource): EpgDraftProblem | null {
  if (draft.name.trim() === '') return 'name';
  if (draft.kind === 'url') {
    const typed = draft.url.trim() !== '';
    if (!stored && !typed && draft.offerSourceId === undefined) return 'url';
    if (stored && draft.replaceUrl && !typed) return 'url';
  }
  if (draft.kind === 'file' && !stored && !draft.upload) return 'file';
  if (draft.kind === 'xtream' && draft.inputSourceId === '') return 'xtream';
  return null;
}
