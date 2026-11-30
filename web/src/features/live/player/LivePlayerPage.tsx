import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import {
  useCallback,
  useEffect,
  useEffectEvent,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type KeyboardEvent as ReactKeyboardEvent,
} from 'react';
import { useTranslation } from 'react-i18next';
import { api, apiUrl, request } from '@/api/client';
import { paths } from '@/app/paths';
import { useRadio } from '@/app/radio/useRadio';
import { useActiveSession } from '@/app/session';
import { useControlsVisibility } from '@/features/player/useControlsVisibility';
import { useFullscreen } from '@/features/player/useFullscreen';
import { useVolume } from '@/features/player/useVolume';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  Button,
  ButtonLink,
  ChannelNumberEntry,
  ChannelZapList,
  Chip,
  Icon,
  LiveIndicator,
  NowNextBanner,
  SelectField,
  type ZapChannel,
} from '@/ui';
import { MenuButton, VolumeControl } from '@/ui/aria';
import {
  channelCaption,
  channelStatus,
  channelLogo,
  channelTitle,
  channelWatchAction,
} from '../labels';
import { LiveNotFound } from '../LiveNotFound';
import {
  liveChannelListQuery,
  liveChannelQuery,
  liveFacetsQuery,
  liveKeys,
  type LiveChannel,
} from '../queries';
import { groupList, groupOfList, liveQueryParams, searchOfList } from '../search';
import { clockOf, rangeOf } from '../time';
import { liveApi } from './api';
import { liveCapabilities } from './capabilities';
import {
  LiveController,
  shownChannel,
  type LiveSnapshot,
  type LiveStartingReason,
} from './controller';
import { createLiveEngine } from './engine';
import { liveKeyAction, LIVE_KEY_HELP } from './keymap';
import { ProgrammeOverlay } from './ProgrammeOverlay';
import type { LiveTuneDirection } from './measure';
import { byNumber, entryComplete, neighbour, serverZapList } from './zapping';
import styles from './LivePlayer.module.css';

const route = getRouteApi('/_authed/_active/live/watch/$channelId');

/** The info banner stays this long after a switch and the key I (14 section 4.10). */
const BANNER_MS = 5_000;
/** Without a further digit the entry tunes after this long (14 section 4.8). */
const NUMBER_MS = 2_000;
/** «Kein Sender mit Nummer …» and «Wieder am Anfang» stay this long. */
const NOTE_MS = 2_000;
/** The toast «Auf eine Ersatzquelle umgeschaltet.» stays as long as the banner it comes with. */
const FALLBACK_NOTE_MS = BANNER_MS;
/** From here a start shows the loading picture, from `SLOW_MS` «Dauert länger» (4.11). */
const LOADING_MS = 500;
const SLOW_MS = 3_000;
/** The zapping list holds at most this many channels (ten pages of the contract's 200). */
const ZAP_PAGE = 200;
const ZAP_MAX = 2_000;

type Overlay = 'none' | 'list' | 'help' | 'guide';

/** The phase as the picture shows it, with the times of 14 section 4.11. */
function shownPhase(snapshot: LiveSnapshot, now: number) {
  if (snapshot.phase !== 'switching' && snapshot.phase !== 'starting') return snapshot.phase;
  const elapsed = now - snapshot.since;
  if (elapsed >= SLOW_MS) return 'slow';
  if (elapsed >= LOADING_MS) return 'loading';
  return 'switching';
}

/**
 * LS-07, the live player (concept 28, 14 sections 4.5 to 4.12) in stage 1a: watch, zap (buttons,
 * N/P and Page↑/Page↓, the channel list on C, digits; since stage 1b through a group as well),
 * the info banner, sound, quality and full screen; the subtitles button says why it is off in the
 * browser (stage E). Pause, seeking and recording need the stages 4 and 5. One session, one hls.js
 * instance and one video element over every switch. Opening it ends the radio and an audiobook
 * (E-28-65 (a)); leaving it ends the session and leaves no mini player.
 */
export function LivePlayerPage() {
  const session = useActiveSession();
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const { channelId: param } = route.useParams();
  const { list } = route.useSearch();
  const navigate = route.useNavigate();
  const channelId = Number(param);
  const goBack = useGoBack(paths.live);
  const radio = useRadio();

  // The controller lives as long as the page; React's development double mount must not end
  // the session it is about to use, so the end waits one task.
  const [controller] = useState(
    () =>
      new LiveController(channelId, {
        api: liveApi,
        capabilities: () => liveCapabilities(),
        engine: createLiveEngine,
        url: apiUrl,
      }),
  );
  // The list the server preloads the neighbours in (contract 1.50.0), named with each tune. The
  // first session is created in the effect below this one, so it carries the list as well.
  useEffect(() => controller.setZapList(serverZapList(searchOfList(list))), [controller, list]);
  const pendingEnd = useRef<number | undefined>(undefined);
  const { stop: stopRadio } = radio;
  useEffect(() => {
    window.clearTimeout(pendingEnd.current);
    // Live TV is a third sound: it ends the radio before it tunes (E-28-65 (a), LS-25).
    stopRadio();
    controller.start();
    const onPageHide = (event: PageTransitionEvent) => {
      if (!event.persisted) controller.endSession();
    };
    window.addEventListener('pagehide', onPageHide);
    return () => {
      window.removeEventListener('pagehide', onPageHide);
      pendingEnd.current = window.setTimeout(() => controller.destroy(), 0);
    };
  }, [controller, stopRadio]);
  useEffect(() => {
    if (Number.isInteger(channelId) && channelId > 0) controller.watch(channelId);
  }, [controller, channelId]);
  const snapshot = useSyncExternalStore(controller.subscribe, controller.getSnapshot);

  const video = useRef<HTMLVideoElement>(null);
  const attach = useCallback(
    (element: HTMLVideoElement | null) => {
      video.current = element;
      controller.attach(element);
    },
    [controller],
  );
  const volume = useVolume(video);
  const { fullscreen, toggleFullscreen } = useFullscreen();
  const live = snapshot.phase === 'live';
  const { idle, wake, osd, showOsd } = useControlsVisibility(live);

  // The zapping list: the list the viewer came from, else every channel by number (4.8).
  const zapParams = useMemo(() => liveQueryParams(searchOfList(list)), [list]);
  const zap = useInfiniteQuery({
    queryKey: [...liveKeys.channels, 'zap', zapParams] as const,
    queryFn: ({ pageParam, signal }) =>
      request(
        api.GET('/live/channels', {
          params: { query: { ...zapParams, offset: pageParam, limit: ZAP_PAGE, now: true } },
          signal,
        }),
      ).then((page) => {
        controller.onRead(page.items);
        return page;
      }),
    initialPageParam: 0,
    getNextPageParam: (last) => {
      const next = last.offset + last.items.length;
      return last.items.length > 0 && next < Math.min(last.total, ZAP_MAX) ? next : undefined;
    },
  });
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = zap;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
  }, [fetchNextPage, hasNextPage, isFetchingNextPage]);
  const zapList = useMemo(() => zap.data?.pages.flatMap((page) => page.items) ?? [], [zap.data]);
  // The lists to choose (14 LS-07 «Alle · Meine Sender · Gruppe …»): the visible groups with a
  // channel; a server without groups (before contract 1.48.0) has none.
  const groupFacets = useQuery(liveFacetsQuery({}));
  const zapGroup = groupOfList(list);
  const listValue =
    list === 'fav' ? 'fav' : zapGroup !== undefined ? String(zapGroup) : list ? 'own' : 'all';
  const listOptions = useMemo(() => {
    const groups = (groupFacets.data?.group ?? []).filter((group) => group.count > 0);
    const options = [
      { value: 'all', label: t('live.channels.allChannels') },
      { value: 'fav', label: t('live.channels.myChannels') },
      ...groups.map((group) => ({ value: String(group.id), label: group.name })),
    ];
    // The group it came from stays, «Gruppe» while its name is unknown.
    if (zapGroup !== undefined && !groups.some((group) => group.id === zapGroup)) {
      options.push({ value: String(zapGroup), label: t('live.channels.group') });
    }
    // A filtered list says the entry of «Gruppe» it holds, as the apps do: «Meine Sender» or the
    // group (by its name, «Gruppe» while unknown); only without one «Gefilterte Liste».
    if (listValue === 'own') {
      const { fav, group } = searchOfList(list);
      const label = fav
        ? t('live.channels.myChannels')
        : group !== undefined
          ? (groupFacets.data?.group?.find((entry) => entry.id === group)?.name ??
            t('live.channels.group'))
          : t('live.player.listFiltered');
      options.push({ value: 'own', label });
    }
    return options;
  }, [groupFacets.data, list, listValue, t, zapGroup]);
  // Every channel for the number entry: the zapping list may be the favourites.
  const all = useQuery(liveChannelListQuery({}, ZAP_PAGE));
  const known = useMemo(() => {
    const byId = new Map<number, LiveChannel>();
    for (const channel of [...(all.data?.items ?? []), ...zapList]) byId.set(channel.id, channel);
    return byId;
  }, [all.data, zapList]);
  const fallback = useQuery({
    ...liveChannelQuery(snapshot.channelId),
    enabled: !known.has(snapshot.channelId),
  });
  const channel: LiveChannel | undefined =
    known.get(snapshot.channelId) ??
    (snapshot.session?.channel?.id === snapshot.channelId ? snapshot.session.channel : undefined) ??
    fallback.data;
  useDocumentTitle(channel ? channelTitle(channel) : t('live.player.label'));
  // What runs now and next on the tuned channel (stage 2, 14 section 4.10), read again every
  // minute: the zapping list's copy grows old while one watches.
  const onAir = useQuery({
    queryKey: [...liveKeys.channels, 'banner', snapshot.channelId] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/live/channels', {
          params: { query: { ids: [snapshot.channelId], now: true } },
          signal,
        }),
      ).then((page) => {
        controller.onRead(page.items);
        return page;
      }),
    refetchInterval: 60_000,
    staleTime: 30_000,
  });
  const airing = onAir.data?.items.find((entry) => entry.id === snapshot.channelId) ?? channel;

  // A clock: the times of 4.11 and the wall clock beside «LIVE».
  const [now, setNow] = useState(() => performance.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(performance.now()), 250);
    return () => window.clearInterval(timer);
  }, []);
  const phase = shownPhase(snapshot, now);

  // The banner after every switch and on I.
  const [banner, setBanner] = useState({ channel: snapshot.channelId, until: now + BANNER_MS });
  if (banner.channel !== snapshot.channelId) {
    setBanner({ channel: snapshot.channelId, until: now + BANNER_MS });
  }
  const showBanner = useCallback(
    () => setBanner((before) => ({ ...before, until: performance.now() + BANNER_MS })),
    [],
  );
  // The picture plays without its sound (the sound needs a transcode and containment is off): the
  // hint shows with the banner once it is known (a heartbeat may bring it after the switch).
  const omitted = snapshot.session?.decision.audioOmitted !== undefined;
  const [omittedFor, setOmittedFor] = useState<number | null>(null);
  if (omitted && omittedFor !== snapshot.channelId) {
    setOmittedFor(snapshot.channelId);
    setBanner({ channel: snapshot.channelId, until: now + BANNER_MS });
  }
  const bannerShown = now < banner.until || phase !== 'live';

  const [overlay, setOverlay] = useState<Overlay>('none');
  // While the channel list is open the server preloads again (contract 1.50.0 `zapUiOpen`).
  useEffect(() => controller.setZapUiOpen(overlay === 'list'), [controller, overlay]);
  const listButton = useRef<HTMLButtonElement>(null);
  const helpButton = useRef<HTMLButtonElement>(null);
  const guideButton = useRef<HTMLButtonElement>(null);
  const closeOverlay = () => {
    const from = overlay;
    setOverlay('none');
    requestAnimationFrame(() =>
      (from === 'help'
        ? helpButton.current
        : from === 'guide'
          ? guideButton.current
          : listButton.current
      )?.focus(),
    );
  };
  const [note, setNote] = useState<{ text: string; until: number } | null>(null);
  const say = useCallback(
    (text: string, ms = NOTE_MS) => setNote({ text, until: performance.now() + ms }),
    [],
  );
  // A fallback source (heartbeat notice `source_switched`, LS-07): the toast once per session,
  // with the banner and its sign «Ersatzquelle» (14 section 4.12).
  const [fallbackToasts, setFallbackToasts] = useState(snapshot.fallbackToasts);
  if (fallbackToasts !== snapshot.fallbackToasts) {
    setFallbackToasts(snapshot.fallbackToasts);
    setNote({ text: t('live.player.fallback'), until: now + FALLBACK_NOTE_MS });
    setBanner({ channel: snapshot.channelId, until: now + BANNER_MS });
  }

  const tune = useCallback(
    (id: number, direction: LiveTuneDirection = 'direct') => {
      // The command's time is the switch's t0 (05 section 8.5): the controller hears it now,
      // the address follows.
      controller.watch(id, direction);
      void navigate({
        params: { channelId: String(id) },
        search: list ? { list } : {},
        replace: true,
      });
    },
    [controller, list, navigate],
  );
  const zapStep = useCallback(
    (step: -1 | 1) => {
      const next = neighbour(zapList, snapshot.channelId, step);
      if (!next) return;
      if (next.wrapped) {
        say(t('live.player.wrapped', { channel: channelTitle(next.channel) }));
      }
      tune(next.channel.id, step > 0 ? 'next' : 'previous');
    },
    [say, snapshot.channelId, t, tune, zapList],
  );

  // The number entry (4.8): up to four digits, tuned after 2 s, at once when no longer number
  // starts with them, or with Enter.
  const [digits, setDigits] = useState('');
  const numberList = useMemo(() => [...known.values()], [known]);
  const commitNumber = useCallback(
    async (typed: string) => {
      setDigits('');
      if (!typed) return;
      let match = byNumber(numberList, typed);
      if (!match && (all.data?.total ?? 0) > numberList.length) {
        const page = await request(
          api.GET('/live/channels', { params: { query: { q: typed, limit: 20 } } }),
        ).catch(() => undefined);
        match = page ? byNumber(page.items, typed) : undefined;
      }
      if (match) tune(match.id);
      else say(t('live.player.noChannelNumber', { number: typed }));
    },
    [all.data, numberList, say, t, tune],
  );
  useEffect(() => {
    if (!digits) return;
    const timer = window.setTimeout(() => void commitNumber(digits), NUMBER_MS);
    return () => window.clearTimeout(timer);
  }, [commitNumber, digits]);
  const typeDigit = (digit: string) => {
    const typed = digits.length >= 4 ? digits : digits + digit;
    if (entryComplete(numberList, typed)) void commitNumber(typed);
    else setDigits(typed);
  };
  const numberPreview = digits ? byNumber(numberList, digits) : undefined;

  // Sound tracks, quality, subtitles: what the server reports for the session.
  const tracks = snapshot.session?.tracks;
  const decision = snapshot.session?.decision;
  const [audioOpen, setAudioOpen] = useState(false);
  const [qualityOpen, setQualityOpen] = useState(false);
  const [audioIndex, setAudioIndex] = useState(0);
  const [quality, setQuality] = useState<string>('auto');
  const qualityName = (value: string) => t(`live.player.qualityOption.${value}`, value);
  const audioName = (index: number) => {
    const track = tracks?.audio.find((entry) => entry.index === index);
    if (!track) return t('live.player.audioTrack', { number: index + 1 });
    if (track.label) return track.label;
    if (track.language) {
      try {
        return (
          new Intl.DisplayNames([language], { type: 'language' }).of(track.language) ??
          track.language
        );
      } catch {
        return track.language;
      }
    }
    return t('live.player.audioTrack', { number: index + 1 });
  };
  const subtitleHint = t('live.player.subtitlesBrowser');
  const startingText = (reason: LiveStartingReason): string => t(`live.player.starting.${reason}`);

  // Keys of the whole player (4.8); the channel list, menus and the number field keep their own.
  const onKeyDown = useEffectEvent((event: KeyboardEvent) => {
    if (event.defaultPrevented) return;
    const target = event.target as HTMLElement | null;
    if (
      target?.closest('input, select, textarea, [role="menu"], [role="dialog"], [role="listbox"]')
    ) {
      return;
    }
    const action = liveKeyAction(event);
    if (!action) return;
    wake();
    switch (action.kind) {
      case 'zap':
        zapStep(action.step);
        break;
      case 'digit':
        typeDigit(action.digit);
        break;
      case 'commit':
        if (!digits) return;
        void commitNumber(digits);
        break;
      case 'volume':
        showOsd(`${Math.round(volume.step(action.delta) * 100)} %`);
        break;
      case 'mute':
        volume.toggleMute();
        break;
      case 'channelList':
        setOverlay((open) => (open === 'list' ? 'none' : 'list'));
        break;
      case 'guide':
        if (overlay === 'guide') closeOverlay();
        else setOverlay('guide');
        break;
      case 'info':
        showBanner();
        break;
      case 'audio':
        if ((tracks?.audio.length ?? 0) > 1) setAudioOpen(true);
        break;
      case 'quality':
        if ((tracks?.qualities.length ?? 0) > 1) setQualityOpen(true);
        break;
      case 'subtitles':
        showOsd(subtitleHint);
        break;
      case 'fullscreen':
        toggleFullscreen();
        break;
      case 'help':
        setOverlay((open) => (open === 'help' ? 'none' : 'help'));
        break;
      case 'timeshift':
        // Pause and seeking need the right «Timeshift» (stage 4, 14 section 4.7).
        if (target?.closest('button, a')) return;
        showOsd(t('live.errors.noTimeshift'));
        break;
      case 'back':
        if (digits) setDigits('');
        else if (overlay !== 'none') closeOverlay();
        else goBack();
        break;
    }
    event.preventDefault();
  });
  useEffect(() => {
    const listener = (event: KeyboardEvent) => onKeyDown(event);
    window.addEventListener('keydown', listener);
    return () => window.removeEventListener('keydown', listener);
  }, []);

  if (snapshot.error?.kind === 'notFound') return <LiveNotFound />;

  const previous = neighbour(zapList, snapshot.channelId, -1)?.channel;
  const next = neighbour(zapList, snapshot.channelId, 1)?.channel;
  const name = channel?.name ?? '';
  const title = channel ? channelTitle(channel) : '';
  const clock = new Intl.DateTimeFormat(language, { hour: '2-digit', minute: '2-digit' }).format(
    new Date(),
  );
  // The chosen channel as the session knows it: the list may be older than it.
  const zapChannels: ZapChannel[] = zapList.map((entry) => ({
    id: entry.id,
    number: entry.number,
    name: entry.name,
    logoUrl: channelLogo(entry),
    caption: channelCaption(t, entry),
    status: channelStatus(t, shownChannel(snapshot, entry)),
    actionLabel: channelWatchAction(t),
  }));
  const notes = [
    ...(channel?.noAudio ? [t('live.player.noAudio')] : []),
    ...(omitted ? [t('live.player.audioOmitted')] : []),
    ...(decision?.cappedTo ? [t('live.player.qualityCapped', { quality: decision.cappedTo })] : []),
  ];
  // While the player tunes, the banner says what is known of the channel; as soon as the session
  // plays or reconnects, the player itself says how it is.
  const tuning = snapshot.phase === 'switching' || snapshot.phase === 'starting';
  const bannerStatus =
    tuning && airing ? channelStatus(t, shownChannel(snapshot, airing)) : undefined;
  // «Jetzt 20:10–22:00 Beispielshow», «Danach 22:00 Nachrichten»; without programme data the
  // channel plays all the same (14 section 4.10), unless nobody can watch it.
  const bannerLines =
    airing?.now || airing?.next
      ? [
          ...(airing.now
            ? [
                {
                  label: t('live.epg.now'),
                  text: `${rangeOf(t, airing.now.start, airing.now.stop, language)} ${airing.now.title}`,
                },
              ]
            : [{ label: t('live.epg.now'), text: t('live.epg.none') }]),
          ...(airing.next
            ? [
                {
                  label: t('live.epg.next'),
                  text: `${clockOf(airing.next.start, language)} ${airing.next.title}`,
                },
              ]
            : []),
        ]
      : [
          {
            text: t(
              bannerStatus?.kind === 'notPermitted' ? 'live.epg.none' : 'live.epg.noneButPlays',
            ),
          },
        ];
  const errorText = (() => {
    const error = snapshot.error;
    if (!error) return '';
    switch (error.kind) {
      case 'unreachable':
        return t('live.errors.unreachable', { channel: name });
      case 'watchLimit':
        return error.limit !== undefined
          ? t('player.watchLimit.body', { count: error.limit })
          : t('player.watchLimit.bodyUnknown');
      case 'streamLimit':
        return error.limit !== undefined
          ? t('player.streamLimit.body', { count: error.limit })
          : t('player.streamLimit.bodyUnknown');
      case 'unsupported':
        return t('live.errors.notPlayable');
      case 'notFound':
        return t('live.notFound.body');
      default:
        return t(`live.errors.${error.kind}`);
    }
  })();
  const errorKind = snapshot.error?.kind;
  const canAdminister = session.account.role === 'admin' && session.profile.isPrimary;
  const otherChannel =
    errorKind &&
    [
      'unreachable',
      'notPermitted',
      'sourceRefused',
      'gone',
      'transcodeOff',
      'notPlayable',
      'unsupported',
    ].includes(errorKind);
  const canRetry =
    errorKind && ['unreachable', 'sourceRefused', 'busy', 'failed'].includes(errorKind);

  const onToolbarKey = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    const buttons = [
      ...event.currentTarget.querySelectorAll<HTMLElement>('button:not([disabled])'),
    ];
    const at = buttons.indexOf(document.activeElement as HTMLElement);
    if (at < 0) return;
    event.preventDefault();
    event.stopPropagation();
    const to =
      event.key === 'ArrowRight' ? Math.min(buttons.length - 1, at + 1) : Math.max(0, at - 1);
    buttons[to]?.focus();
  };

  // The overlay shows the group of the zapping list; a filter of the channel list shows all.
  const guideGroup =
    zapGroup !== undefined ? { group: [zapGroup] } : list === 'fav' ? { favorites: true } : {};
  const controlsShown = !idle || overlay !== 'none' || phase !== 'live' || audioOpen || qualityOpen;

  return (
    // Any pointer input shows the controls, as in the video player; the keys do the same above.
    // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions, jsx-a11y/click-events-have-key-events
    <main
      className={styles.player}
      aria-label={t('live.player.label')}
      data-controls={controlsShown ? 'shown' : 'hidden'}
      data-overlay={overlay}
      data-phase={snapshot.phase}
      data-testid="live-player"
      onPointerMove={wake}
      onClick={wake}
    >
      {/* No subtitles in the browser until stage E (E-28-56 (a)); the button says so. */}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
      <video
        ref={attach}
        className={styles.video}
        data-hidden={live ? undefined : ''}
        playsInline
        autoPlay
        onPlaying={() => controller.onPlaying()}
        onPause={() => controller.onPause()}
        aria-label={t('live.player.label')}
      />

      <header
        className={styles.top}
        data-shown={controlsShown && overlay !== 'list' && overlay !== 'guide' ? '' : undefined}
      >
        <Button variant="ghost" icon="back" onPress={goBack}>
          {t('live.player.back')}
        </Button>
        <div className={styles.heading}>
          <h1 className={styles.title}>{title}</h1>
          {omitted && (
            <p className={styles.muted} data-testid="live-audio-omitted">
              {t('live.player.audioOmitted')}
            </p>
          )}
        </div>
      </header>

      {(phase === 'loading' || phase === 'slow' || phase === 'reconnecting') && (
        <div className={styles.center} role="status">
          <span className={styles.spinner} aria-hidden="true" />
          <p>
            {phase === 'reconnecting'
              ? t('live.player.reconnecting')
              : t('live.player.loading', { channel: name })}
          </p>
          {phase === 'slow' && <p className={styles.muted}>{t('live.player.slow')}</p>}
          {phase === 'slow' && snapshot.startingReason && (
            <p className={styles.muted}>{startingText(snapshot.startingReason)}</p>
          )}
          {phase === 'reconnecting' && snapshot.retryIn !== undefined && (
            <p className={styles.muted}>
              {t('live.player.retryIn', { seconds: snapshot.retryIn })}
            </p>
          )}
        </div>
      )}

      {phase === 'error' && (
        <div className={`${styles.center} ${styles.error}`} role="alert" data-testid="live-error">
          {channel && (
            <NowNextBanner
              number={channel.number}
              name={channel.name}
              logoUrl={channelLogo(channel, 'w256')}
              lines={[]}
            />
          )}
          <p>{errorText}</p>
          <div className={styles.actions}>
            {canRetry && (
              <Button variant="primary" icon="refresh" onPress={() => controller.retry()}>
                {t('live.errors.retry')}
              </Button>
            )}
            {otherChannel && (
              <Button
                variant={canRetry ? 'secondary' : 'primary'}
                icon="list"
                onPress={() => setOverlay('list')}
              >
                {t('live.errors.otherChannel')}
              </Button>
            )}
            {errorKind === 'notPermitted' && canAdminister && (
              // Who may open the administration gets the way there; the server decides (12).
              <ButtonLink href={paths.adminLiveSources} variant="secondary" icon="settings">
                {t('live.errors.manageSources')}
              </ButtonLink>
            )}
            {errorKind === 'rightRevoked' && (
              <Button variant="primary" onPress={() => void navigate({ to: '/' })}>
                {t('live.errors.toStart')}
              </Button>
            )}
            {(errorKind === 'watchLimit' || errorKind === 'streamLimit') && (
              <Button variant="primary" icon="back" onPress={goBack}>
                {t('live.errors.back')}
              </Button>
            )}
          </div>
        </div>
      )}

      {osd && (
        <div className={styles.osd} role="status">
          {osd}
        </div>
      )}
      {note && now < note.until && (
        <div className={styles.note} role="status">
          {note.text}
        </div>
      )}

      {digits && (
        <div className={styles.number}>
          <ChannelNumberEntry
            digits={digits}
            label={t('live.player.numberEntry')}
            preview={numberPreview ? channelTitle(numberPreview) : undefined}
          />
        </div>
      )}

      {overlay === 'list' && (
        <div className={styles.zap}>
          <ChannelZapList
            label={t('live.player.channelList')}
            title={t('live.player.channelList')}
            closeLabel={t('common.close')}
            listChoice={
              <SelectField<string>
                label={t('live.player.listChoice')}
                value={listValue}
                options={listOptions}
                onChange={(value) => {
                  if (value === 'own' || value === listValue) return;
                  const next =
                    value === 'fav'
                      ? 'fav'
                      : value === 'all'
                        ? undefined
                        : groupList(Number(value));
                  void navigate({
                    params: { channelId: String(snapshot.channelId) },
                    search: next ? { list: next } : {},
                    replace: true,
                  });
                }}
              />
            }
            channels={zapChannels}
            currentId={snapshot.channelId}
            // Beside an error nothing runs: the channel is only the chosen one (4.8).
            currentLabel={phase === 'error' ? undefined : t('live.player.current')}
            emptyText={t('live.player.listEmpty')}
            onChoose={(id) => {
              setOverlay('none');
              tune(id);
              requestAnimationFrame(() => listButton.current?.focus());
            }}
            onClose={closeOverlay}
          />
        </div>
      )}

      {overlay === 'help' && (
        <section className={styles.help} aria-label={t('live.player.keys.title')}>
          <h2 className={styles.helpTitle}>{t('live.player.keys.title')}</h2>
          <dl className={styles.keys}>
            {LIVE_KEY_HELP.map((row) => (
              <div key={row.text} className={styles.keyRow}>
                <dt>
                  {row.keys.map((key) => (
                    <kbd key={key}>{key}</kbd>
                  ))}
                </dt>
                <dd>{t(`live.player.keys.${row.text}`)}</dd>
              </div>
            ))}
          </dl>
          <p className={styles.muted}>{subtitleHint}</p>
        </section>
      )}

      {overlay === 'guide' && (
        <ProgrammeOverlay
          group={guideGroup}
          channelId={snapshot.channelId}
          shown={(entry) => shownChannel(snapshot, entry)}
          onRead={controller.onRead}
          onTune={(id) => {
            closeOverlay();
            tune(id);
          }}
          onClose={closeOverlay}
        />
      )}

      <div className={styles.bottom}>
        {bannerShown && channel && phase !== 'error' && overlay === 'none' && (
          <div className={styles.banner} data-testid="live-banner">
            <NowNextBanner
              number={channel.number}
              name={channel.name}
              logoUrl={channelLogo(channel, 'w256')}
              lines={bannerLines}
              status={bannerStatus}
              notes={notes}
              badges={
                snapshot.onFallback ? (
                  <Chip tone="info">{t('live.player.fallbackBadge')}</Chip>
                ) : undefined
              }
            />
          </div>
        )}
        <div className={styles.bar} data-shown={controlsShown ? '' : undefined}>
          <div
            className={styles.toolbar}
            role="toolbar"
            aria-label={t('live.player.toolbar')}
            onKeyDown={onToolbarKey}
          >
            <Button
              variant="ghost"
              icon="chevronLeft"
              aria-label={
                previous
                  ? t('live.player.previousChannelNamed', { channel: channelTitle(previous) })
                  : t('live.player.previousChannel')
              }
              title={previous ? channelTitle(previous) : undefined}
              isDisabled={zapList.length < 2}
              onPress={() => zapStep(-1)}
            >
              <span className={styles.wideLabel}>{t('live.player.channelButton')}</span>
            </Button>
            <Button
              variant="ghost"
              aria-label={
                next
                  ? t('live.player.nextChannelNamed', { channel: channelTitle(next) })
                  : t('live.player.nextChannel')
              }
              title={next ? channelTitle(next) : undefined}
              isDisabled={zapList.length < 2}
              onPress={() => zapStep(1)}
            >
              <span className={styles.wideLabel}>{t('live.player.channelButton')}</span>
              <Icon name="chevronRight" size="sm" />
            </Button>
            {/* Nothing is live beside an error or the lock of the channel it switches to. */}
            {phase !== 'error' && bannerStatus?.kind !== 'notPermitted' && (
              <>
                <span className={styles.separator} aria-hidden="true" />
                <LiveIndicator
                  text={t('live.player.live')}
                  label={t('live.player.liveLabel')}
                  time={clock}
                />
              </>
            )}
            <span className={styles.spacer} />
            <VolumeControl
              volume={volume.volume}
              muted={volume.muted}
              onVolumeChange={volume.setVolume}
              onToggleMute={volume.toggleMute}
            />
            <Button
              ref={listButton}
              variant="ghost"
              icon="list"
              iconOnly
              aria-label={t('live.player.channelList')}
              aria-expanded={overlay === 'list'}
              onPress={() => setOverlay((open) => (open === 'list' ? 'none' : 'list'))}
            />
            <Button
              ref={guideButton}
              variant="ghost"
              icon="grid"
              aria-expanded={overlay === 'guide'}
              onPress={() => (overlay === 'guide' ? closeOverlay() : setOverlay('guide'))}
            >
              <span className={styles.wideLabel}>{t('live.player.guide')}</span>
            </Button>
            {(tracks?.audio.length ?? 0) > 1 && (
              <MenuButton
                label={<span className={styles.wideLabel}>{audioName(audioIndex)}</span>}
                buttonLabel={t('live.player.audioButton', { track: audioName(audioIndex) })}
                icon="audioTrack"
                variant="ghost"
                options={(tracks?.audio ?? []).map((track) => ({
                  id: String(track.index),
                  label: audioName(track.index),
                }))}
                selectedKey={String(audioIndex)}
                isOpen={audioOpen}
                onOpenChange={setAudioOpen}
                onSelect={(id) => {
                  setAudioIndex(Number(id));
                  showOsd(t('live.player.switchingAudio'));
                  void controller.output({ audioTrack: Number(id) });
                }}
              />
            )}
            <button
              type="button"
              className={styles.disabledButton}
              aria-disabled="true"
              aria-label={t('live.player.subtitles')}
              aria-describedby="live-subtitles-hint"
              onClick={() => showOsd(subtitleHint)}
            >
              <Icon name="subtitles" />
              <span id="live-subtitles-hint" role="tooltip" className={styles.tooltip}>
                {subtitleHint}
              </span>
            </button>
            {(tracks?.qualities.length ?? 0) > 1 && (
              <MenuButton
                label={
                  <span className={styles.wideLabel}>
                    {decision && decision.path !== 'original'
                      ? t('live.player.qualityTranscoded', { quality: qualityName(quality) })
                      : qualityName(quality)}
                  </span>
                }
                buttonLabel={t('live.player.qualityButton', { quality: qualityName(quality) })}
                icon="settings"
                variant="ghost"
                options={(tracks?.qualities ?? []).map((value) => ({
                  id: value,
                  label: qualityName(value),
                }))}
                selectedKey={quality}
                isOpen={qualityOpen}
                onOpenChange={setQualityOpen}
                onSelect={(id) => {
                  setQuality(id);
                  const chosen = tracks?.qualities.find((value) => value === id);
                  if (chosen) void controller.output({ quality: chosen });
                }}
              />
            )}
            <Button
              ref={helpButton}
              variant="ghost"
              icon="help"
              iconOnly
              aria-label={t('live.player.help')}
              aria-expanded={overlay === 'help'}
              onPress={() => setOverlay((open) => (open === 'help' ? 'none' : 'help'))}
            />
            <Button
              variant="ghost"
              icon={fullscreen ? 'fullscreenExit' : 'fullscreen'}
              iconOnly
              aria-label={
                fullscreen ? t('live.player.exitFullscreen') : t('live.player.fullscreen')
              }
              onPress={toggleFullscreen}
            />
          </div>
        </div>
      </div>
    </main>
  );
}
