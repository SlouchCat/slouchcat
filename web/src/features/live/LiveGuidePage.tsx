import { useQuery } from '@tanstack/react-query';
import { getRouteApi, useNavigate } from '@tanstack/react-router';
import type { TFunction } from 'i18next';
import { useMemo, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useWideScreen } from '@/lib/useWideScreen';
import {
  ChannelStatus,
  cellAt,
  ChoiceChips,
  GuideGrid,
  Notice,
  ProgrammeRow,
  SelectField,
  setSpatialFocus,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  StationLogo,
  type GuideCell,
  type GuideCommand,
  type GuideFocus,
  type GuideRow,
} from '@/ui';
import { AriaButton, ContextMenu, FormDialog, type ActionMenuItem } from '@/ui/aria';
import { GuidePreview } from './GuidePreview';
import { groupParams, groupValue, withGroup, type LiveGuideSearch } from './guideSearch';
import {
  channelLogo,
  channelProgress,
  channelStatus,
  channelTitle,
  isBlocked,
  noProgrammeText,
  programmeStatus,
} from './labels';
import { LiveNotFound } from './LiveNotFound';
import { LiveTabs } from './LiveTabs';
import {
  guideQuery,
  programmeQuery,
  remindersQuery,
  type LiveGuideRow,
  type LiveReminder,
} from './programmes';
import { liveFacetsQuery } from './queries';
import { useRecordEntries, useRecordRight, type RecordProgramme } from './recordActions';
import { groupList } from './search';
import {
  addDays,
  atTime,
  clockOf,
  dayLabel,
  dayStart,
  HOUR,
  isRunning,
  localDay,
  MINUTE,
  rangeOf,
  timeOfDay,
} from './time';
import { leadLabel, useReminderDialog, type ReminderTarget } from './useReminderDialog';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/live/guide');

/** Channels per page of the guide (contract: at most 100). */
const PAGE = 50;
/** The window of one request: the contract's longest, 6 hours. */
const WINDOW = 6 * HOUR;
/** Days of the day bar: today and the next six (the preview's default, 09 2). */
const DAYS = 7;
/** The jumps of «Uhrzeit» (14 section 4.1). */
const JUMPS = [
  { time: '06:00', key: 'morning' },
  { time: '12:00', key: 'noon' },
  { time: '18:00', key: 'evening' },
  { time: '20:15', key: 'primeTime' },
  { time: '22:00', key: 'late' },
  { time: '00:00', key: 'night' },
] as const;
const NOW_KEY = 'live-guide-now';
const TIME_KEY = 'live-guide-time';
const OTHER = 'other';

/** The start of a window: half hours, so the axis starts on a label. */
const halfHour = (ms: number) => Math.floor(ms / (30 * MINUTE)) * 30 * MINUTE;

/** Gaps of less than this are no «Keine Programmdaten» (rounding of the data). */
const MIN_GAP = MINUTE;

/**
 * The cells of a channel in the window: its programmes and the stretches without data between
 * them («Keine Programmdaten»); a channel without any data is one stretch that says it plays all
 * the same (14 section 4.1). Nothing is filled in (09 4): a programme without an end runs to the
 * next start or the window's end and says «Ende unbekannt».
 */
function cellsOf(
  t: TFunction,
  row: LiveGuideRow,
  from: number,
  to: number,
  now: number,
  language: string,
  reminders: ReadonlyMap<string, LiveReminder>,
): GuideCell[] {
  const blocked = isBlocked(row.channel);
  // The spoken name of a cell says what its channel's column shows.
  const channelOf = (running: boolean) =>
    [channelTitle(row.channel), programmeStatus(t, row.channel, running)?.label]
      .filter(Boolean)
      .join(t('format.listSeparator'));
  const gap = (start: number, stop: number, text: string): GuideCell => ({
    key: `gap-${start}`,
    start,
    stop,
    title: text,
    label: t('live.guide.cell', {
      channel: channelOf(false),
      title: text,
      time: rangeOf(t, start, stop, language),
    }),
    state: 'gap',
  });
  const programmes = [...row.programmes].sort((a, b) => a.start - b.start);
  if (programmes.length === 0) {
    return [gap(from, to, noProgrammeText(t, row.channel))];
  }
  const cells: GuideCell[] = [];
  let edge = from;
  programmes.forEach((programme, index) => {
    const stop = programme.stop ?? programmes[index + 1]?.start ?? to;
    if (programme.start - edge >= MIN_GAP)
      cells.push(gap(edge, programme.start, t('live.epg.none')));
    const state = stop <= now ? 'past' : programme.start <= now ? 'live' : 'upcoming';
    const values = {
      channel: channelOf(state === 'live'),
      title: programme.title,
      time: rangeOf(t, programme.start, programme.stop, language),
    };
    const reminder = reminders.get(programme.ref);
    const label = t(
      state === 'live' && !blocked ? 'live.guide.cellNow' : 'live.guide.cell',
      values,
    );
    cells.push({
      key: programme.ref,
      start: programme.start,
      stop,
      title: programme.title,
      time: clockOf(programme.start, language),
      label: reminder
        ? t('live.guide.withReminder', {
            cell: label,
            reminder: leadLabel(t, reminder.leadMinutes),
          })
        : label,
      state,
      blocked,
      progress:
        state === 'live' && !blocked && programme.stop !== undefined
          ? ((now - programme.start) / (programme.stop - programme.start)) * 100
          : undefined,
      reminder: reminder !== undefined,
    });
    edge = Math.max(edge, stop);
  });
  if (to - edge >= MIN_GAP) cells.push(gap(edge, to, t('live.epg.none')));
  return cells;
}

/**
 * LS-04, the programme guide (concept 28, 14 sections 4.1, 4.2, 4.4; stage 2): a day bar, «Jetzt»,
 * the jumps of «Uhrzeit», the group, the link to the search; the grid of channels and time with
 * the line of the current time, page by page (50 channels, 6 hours per request). A phone shows a
 * list per channel instead: what runs at the chosen time and after it. Day, time and group live in
 * the URL. No age filter and no age ratings (LTV-015, E-28-28 (A)); no pictures in the grid.
 */
export function LiveGuidePage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  useDocumentTitle(t('live.tabs.guide'));
  const search = route.useSearch();
  const navigate = route.useNavigate();
  const go = useNavigate();
  const wide = useWideScreen();
  const now = useNow();
  const today = localDay(now);
  const lastDay = addDays(today, DAYS - 1);
  const day = search.day && search.day >= today && search.day <= lastDay ? search.day : today;

  // The window: from now half an hour back (the line at about a quarter, 14 section 4.1), from a
  // chosen time, never before today 00:00 (no archive).
  const start = search.time
    ? atTime(day, search.time)
    : day === today
      ? now - 30 * MINUTE
      : atTime(day, '18:00');
  const from = Math.max(halfHour(start), dayStart(today));
  const to = from + WINDOW;
  const end = dayStart(addDays(lastDay, 1));

  const [offset, setOffset] = useState(0);
  const [focus, setFocus] = useState<GuideFocus | null>(null);
  const [note, setNote] = useState<string | null>(null);
  const [otherOpen, setOtherOpen] = useState(false);
  const [otherTime, setOtherTime] = useState(timeOfDay(from));

  const group = groupParams(search);
  const params = { from, to, ...group, offset, limit: PAGE };
  const guide = useQuery(guideQuery(params));
  const reminderList = useQuery(remindersQuery);
  const reminders = useMemo(
    () =>
      new Map(
        (reminderList.data?.items ?? []).map((reminder) => [reminder.programme.ref, reminder]),
      ),
    [reminderList.data],
  );
  const facets = useQuery(liveFacetsQuery({}));
  const reminder = useReminderDialog();
  // «Aufnehmen» (stage 5): R, the context menu and the preview, only with the right «Aufnahmen».
  const recordRight = useRecordRight();
  const record = useRecordEntries();
  // The context menu of a cell (right click, Shift+F10, the Menu key; 14 section 4.1).
  const menuAnchor = useRef<HTMLElement | null>(null);
  const [menu, setMenu] = useState<{ row: string; cell: GuideCell } | null>(null);
  // The cell of the last menu: the action comes after the menu closed.
  const menuFor = useRef<{ row: string; cell: GuideCell } | null>(null);

  const update = (next: LiveGuideSearch, replace = false) => {
    setNote(null);
    void navigate({ search: next, replace });
  };
  /** Moves the window to begin at `ms` (day and time in the URL). */
  const moveTo = (ms: number) => {
    const clamped = Math.min(Math.max(ms, dayStart(today)), end - WINDOW);
    update({ ...search, day: localDay(clamped), time: timeOfDay(clamped) }, true);
  };

  // The details of the cell of an open context menu (stage 6: «Serie aufnehmen», below).
  const menuDetails = useQuery({
    ...programmeQuery(menu?.cell.key ?? ''),
    enabled:
      recordRight &&
      menu !== null &&
      (menu.cell.state === 'live' || menu.cell.state === 'upcoming'),
  });

  if (isApiError(guide.error, 404)) return <LiveNotFound />;

  const total = guide.data?.total ?? 0;
  const rows = guide.data?.rows ?? [];
  // The zapping list of the player: the group the guide shows (14 section 4.8).
  const list = search.group !== undefined ? groupList(search.group) : search.fav ? 'fav' : 'all';
  const gridRows: GuideRow[] = rows.map((row) => ({
    key: String(row.channel.id),
    number: row.channel.number,
    name: row.channel.name,
    logoUrl: channelLogo(row.channel),
    status: channelStatus(t, row.channel),
    watchHref: paths.liveWatch(row.channel.id, list),
    watchLabel: t('live.channels.menu.watch'),
    cells: cellsOf(
      t,
      row,
      guide.data?.from ?? from,
      guide.data?.to ?? to,
      now,
      language,
      reminders,
    ),
  }));
  const rowFocus =
    focus?.row === '@first'
      ? { ...focus, row: gridRows[0]?.key ?? '' }
      : focus?.row === '@last'
        ? { ...focus, row: gridRows[gridRows.length - 1]?.key ?? '' }
        : focus;

  const targetOf = (row: LiveGuideRow, cell: GuideCell): ReminderTarget | undefined => {
    const programme = row.programmes.find((entry) => entry.ref === cell.key);
    if (!programme) return undefined;
    const set = reminders.get(programme.ref);
    return {
      ref: programme.ref,
      title: programme.title,
      when: `${dayLabel(t, localDay(programme.start), today, language)}, ${clockOf(programme.start, language)}`,
      channel: row.channel.name,
      reminder: set && { id: set.id, leadMinutes: set.leadMinutes },
    };
  };
  const rowOf = (key: string) => rows.find((row) => String(row.channel.id) === key);
  /** A programme that has not ended on a channel with programme data, for LD-01. */
  const recordOf = (
    row: LiveGuideRow | undefined,
    cell: GuideCell,
  ): RecordProgramme | undefined => {
    if (!recordRight || !row || row.channel.hasEpg === false) return undefined;
    if (cell.state !== 'live' && cell.state !== 'upcoming') return undefined;
    const programme = row.programmes.find((entry) => entry.ref === cell.key);
    return (
      programme && {
        ref: programme.ref,
        title: programme.title,
        subtitle: programme.subtitle,
        start: programme.start,
        stop: programme.stop,
        channelName: row.channel.name,
      }
    );
  };

  const onCommand = (command: GuideCommand) => {
    switch (command.kind) {
      case 'now':
        setFocus({ row: '@first', at: now });
        update({ ...search, day: undefined, time: undefined }, true);
        break;
      case 'shift':
        if (command.hours < 0 && from <= dayStart(today)) setNote(t('live.guide.noEarlier'));
        else if (command.hours > 0 && to >= end) setNote(t('live.guide.noLater'));
        else {
          if (focus) setFocus({ ...focus, at: focus.at + command.hours * HOUR });
          moveTo(from + command.hours * HOUR);
        }
        break;
      case 'day': {
        const next = addDays(day, command.step);
        if (next < today) setNote(t('live.guide.noEarlier'));
        else if (next > lastDay) setNote(t('live.guide.noLater'));
        else {
          if (focus) setFocus({ ...focus, at: focus.at + command.step * 24 * HOUR });
          update({ ...search, day: next, time: timeOfDay(from) }, true);
        }
        break;
      }
      case 'edge':
        if (command.side === 'before' && from <= dayStart(today))
          setNote(t('live.guide.noEarlier'));
        else if (command.side === 'after' && to >= end) setNote(t('live.guide.noLater'));
        else {
          setFocus({ row: command.row, at: command.at });
          moveTo(from + (command.side === 'before' ? -2 : 2) * HOUR);
        }
        break;
      case 'page': {
        const next = offset + command.step * PAGE;
        if (next < 0 || next >= total) return;
        setFocus({ row: command.step > 0 ? '@first' : '@last', at: command.at });
        setOffset(next);
        break;
      }
      case 'remind': {
        const row = rowOf(command.row);
        const target = row && targetOf(row, command.cell);
        if (target) reminder.toggle(target);
        break;
      }
      case 'record': {
        const target = recordOf(rowOf(command.row), command.cell);
        if (target) void record.record(target);
        break;
      }
      case 'menu':
        menuAnchor.current = command.element;
        menuFor.current = { row: command.row, cell: command.cell };
        setMenu(menuFor.current);
        break;
      case 'escape':
        setSpatialFocus(NOW_KEY);
        break;
    }
  };

  const open = (row: GuideRow, cell: GuideCell) => {
    if (cell.state === 'gap') {
      void go({ href: paths.liveChannelProgramme(Number(row.key), localDay(cell.start)) });
    } else void go({ href: paths.liveProgramme(cell.key) });
  };
  const watch = (row: GuideRow) => void go({ href: paths.liveWatch(Number(row.key), list) });
  const whenOf = (start: number) =>
    `${dayLabel(t, localDay(start), today, language)}, ${clockOf(start, language)}`;

  // «Serie aufnehmen» of the context menu only where the server offers it (stage 6,
  // `actions.recordSeries`, AK-L-192, read with the details while the menu is open).
  const menuRecord = menu ? recordOf(rowOf(menu.row), menu.cell) : undefined;
  const menuSeries =
    menuRecord !== undefined &&
    menuDetails.data?.ref === menuRecord.ref &&
    menuDetails.data.mine?.ruleId === undefined &&
    menuDetails.data.actions.recordSeries === true;

  // The actions of the cell of the context menu, as the phone's sheet has them (14 section 4.2).
  const menuItems: ActionMenuItem[] = [];
  if (menu) {
    const { cell } = menu;
    if (cell.start <= now && now < cell.stop) {
      menuItems.push({ id: 'watch', label: t('live.reminder.switchOn'), icon: 'play' });
    }
    if (cell.state !== 'gap') {
      menuItems.push({ id: 'details', label: t('live.programme.open'), icon: 'info' });
    }
    if (recordOf(rowOf(menu.row), cell)) {
      menuItems.push({ id: 'record', label: t('live.rec.record'), icon: 'record' });
    }
    if (menuSeries) {
      menuItems.push({ id: 'series', label: t('live.rec.series'), icon: 'recordSeries' });
    }
    if (cell.state === 'upcoming' && rowOf(menu.row)?.channel.hasEpg !== false) {
      menuItems.push({
        id: 'remind',
        label: reminders.has(cell.key) ? t('live.reminder.remove') : t('live.reminder.set'),
        icon: 'reminder',
      });
    }
    menuItems.push({ id: 'channel', label: t('live.programme.channelProgramme'), icon: 'list' });
  }
  const onMenu = (id: string) => {
    const picked = menuFor.current;
    const pickedRow = picked && gridRows.find((row) => row.key === picked.row);
    if (!picked || !pickedRow) return;
    const { cell } = picked;
    if (id === 'watch') watch(pickedRow);
    else if (id === 'details') open(pickedRow, cell);
    else if (id === 'channel') {
      void go({ href: paths.liveChannelProgramme(Number(pickedRow.key), localDay(cell.start)) });
    } else if (id === 'record') {
      const target = recordOf(rowOf(picked.row), cell);
      if (target) void record.record(target);
    } else if (id === 'series') {
      const target = recordOf(rowOf(picked.row), cell);
      if (target) record.series(target);
    } else if (id === 'remind') {
      const row = rowOf(picked.row);
      const target = row && targetOf(row, cell);
      if (target) reminder.toggle(target);
    }
  };

  // What the preview shows: the cell the focus stands on, else the grid's Tab stop.
  const previewGridRow =
    gridRows.find((row) => row.key === rowFocus?.row) ?? gridRows.find((row) => row.cells?.length);
  const previewCell = previewGridRow?.cells?.length
    ? cellAt(previewGridRow.cells, rowFocus?.row === previewGridRow.key ? rowFocus.at : now)
    : undefined;
  const previewRow = previewGridRow && rowOf(previewGridRow.key);

  const days = Array.from({ length: DAYS }, (_, index) => addDays(today, index));
  const timeValue = search.time ?? '';
  // On a computer «Jetzt» is a button beside the choice, which holds only fixed times (4.1); on a
  // phone the choice starts with «Jetzt» (4.2).
  const timeOptions = [
    wide
      ? { value: '', label: t('live.guide.chooseTime'), disabled: true }
      : { value: '', label: t('live.guide.jumpNow') },
    ...JUMPS.map((jump) => ({
      value: jump.time,
      label: `${t(`live.guide.${jump.key}`)} ${jump.time}`,
    })),
    ...(timeValue && !JUMPS.some((jump) => jump.time === timeValue)
      ? [{ value: timeValue, label: timeValue }]
      : []),
    { value: OTHER, label: t('live.guide.otherTime') },
  ];
  const groups = (facets.data?.group ?? []).filter((entry) => entry.count > 0);
  const groupOptions = [
    { value: 'all', label: t('live.channels.allChannels') },
    { value: 'fav', label: t('live.channels.myChannels') },
    ...groups.map((entry) => ({ value: String(entry.id), label: entry.name })),
    ...(search.group !== undefined && !groups.some((entry) => entry.id === search.group)
      ? [{ value: String(search.group), label: t('live.channels.group') }]
      : []),
  ];
  const stale = rows.find((row) => row.epgStale && row.epgAsOf !== undefined);
  const rebuilding = isApiError(guide.error, 503);
  const refused = isApiError(guide.error, 422);
  const pageText =
    total > PAGE
      ? t('live.guide.page', {
          from: offset + 1,
          to: Math.min(offset + PAGE, total),
          count: total,
        })
      : undefined;

  const pager = pageText && (
    <SpatialGroup className={styles.pager} ordered>
      <SpatialButton
        variant="ghost"
        size="sm"
        icon="chevronLeft"
        isDisabled={offset === 0}
        onPress={() => setOffset(Math.max(0, offset - PAGE))}
      >
        {t('live.guide.previousPage')}
      </SpatialButton>
      <span className={styles.pageText} role="status">
        {pageText}
      </span>
      <SpatialButton
        variant="ghost"
        size="sm"
        isDisabled={offset + PAGE >= total}
        onPress={() => setOffset(offset + PAGE)}
      >
        {t('live.guide.nextPage')}
      </SpatialButton>
    </SpatialGroup>
  );

  const onOther = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!/^\d{2}:\d{2}$/.test(otherTime)) return;
    setOtherOpen(false);
    update({ ...search, day, time: otherTime });
  };

  return (
    <SpatialPage defaultFocusKey={wide ? NOW_KEY : TIME_KEY}>
      <main className={styles.page} aria-busy={guide.isPending || undefined}>
        <div className={styles.head}>
          <LiveTabs current="guide" />
          <div className={styles.titleLine}>
            <h1 className={styles.title}>{t('live.tabs.guide')}</h1>
            {guide.isSuccess && (
              <span className={styles.count}>{t('live.channels.count', { count: total })}</span>
            )}
          </div>
          <p className={styles.dayLine}>
            {new Intl.DateTimeFormat(language, {
              weekday: 'long',
              day: 'numeric',
              month: 'long',
            }).format(from)}
          </p>
        </div>

        <section className={styles.toolbar} aria-label={t('live.guide.tools')}>
          <div className={styles.dayBar}>
            <ChoiceChips
              label={t('live.guide.day')}
              focusKey="live-guide-day"
              value={day}
              onChange={(next) =>
                update({
                  ...search,
                  day: next === today ? undefined : next,
                  time: next === today && !search.time ? undefined : timeOfDay(from),
                })
              }
              options={days.map((entry) => ({
                value: entry,
                label: dayLabel(t, entry, today, language),
              }))}
            />
          </div>
          <SpatialGroup className={styles.tools} ordered>
            {wide && (
              <SpatialButton
                focusKey={NOW_KEY}
                variant="secondary"
                icon="clock"
                onPress={() => onCommand({ kind: 'now' })}
              >
                {t('live.guide.jumpNow')}
              </SpatialButton>
            )}
            <SelectField<string>
              label={t('live.guide.time')}
              value={timeValue}
              options={timeOptions}
              focusKey={TIME_KEY}
              onChange={(value) => {
                if (value === OTHER) {
                  setOtherTime(timeOfDay(from));
                  setOtherOpen(true);
                } else update({ ...search, day: search.day, time: value || undefined });
              }}
            />
            <SelectField<string>
              label={t('live.channels.group')}
              value={groupValue(search)}
              options={groupOptions}
              focusKey="live-guide-group"
              onChange={(value) => {
                setOffset(0);
                update(withGroup(search, value));
              }}
            />
            <SpatialButtonLink
              variant="ghost"
              icon="search"
              href={paths.liveGuideSearch(groupParamsOf(search))}
            >
              {t('live.guide.searchProgram')}
            </SpatialButtonLink>
          </SpatialGroup>
        </section>
        {reminder.status}
        {note && <Notice title={note} />}
        {stale?.epgAsOf !== undefined && (
          <Notice title={t('live.epg.stale', { date: dateTime(stale.epgAsOf, language) })} />
        )}
        {rebuilding && <Notice title={t('live.epg.rebuilding')} />}
        {refused && <Notice title={t('live.guide.noLater')} />}
        {guide.isError && !rebuilding && !refused && (
          <Notice
            tone="danger"
            title={problemMessage(t, guide.error)}
            actions={
              <SpatialGroup>
                <SpatialButton
                  variant="secondary"
                  icon="refresh"
                  onPress={() => void guide.refetch()}
                >
                  {t('live.errors.retry')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}

        {guide.isPending && <Skeleton shape="block" />}
        {guide.isSuccess && total === 0 && (
          <Notice title={t('live.guide.noChannels.title')}>
            {t('live.guide.noChannels.body')}
          </Notice>
        )}

        {rows.length > 0 &&
          (wide ? (
            <>
              <GuidePreview
                row={previewRow}
                cell={previewCell}
                now={now}
                language={language}
                list={list}
                reminder={previewCell ? reminders.get(previewCell.key) : undefined}
                onRemind={reminder.edit}
                onRecord={
                  recordRight
                    ? {
                        record: (programme) => void record.record(programme),
                        change: (id) => void record.change(id),
                        series: record.series,
                        changeSeries: (id) => void record.changeSeries(id),
                      }
                    : undefined
                }
                whenOf={whenOf}
              />
              <GuideGrid
                label={t('live.tabs.guide')}
                channelsLabel={t('live.channels.title')}
                rows={gridRows}
                from={guide.data?.from ?? from}
                to={guide.data?.to ?? to}
                now={now}
                nowLabel={clockOf(now, language)}
                formatTime={(ms) => clockOf(ms, language)}
                focus={rowFocus}
                onFocusChange={setFocus}
                onOpen={open}
                onWatch={watch}
                onCommand={onCommand}
                busy={guide.isPlaceholderData || guide.isFetching}
              />
              <p className={styles.hint}>
                {t(recordRight ? 'live.guide.keysRecord' : 'live.guide.keys')}
              </p>
              <ContextMenu
                anchor={menuAnchor}
                isOpen={menu !== null}
                onOpenChange={(isOpen) => {
                  if (!isOpen) setMenu(null);
                }}
                label={t('live.guide.actions', { title: menu?.cell.title ?? '' })}
                items={menuItems}
                onAction={onMenu}
              />
            </>
          ) : (
            <PhoneGuide
              t={t}
              rows={rows}
              at={search.time || day !== today ? from : now}
              now={now}
              language={language}
              list={list}
              chosen={search.time !== undefined || day !== today}
            />
          ))}
        {pager}

        <FormDialog
          isOpen={otherOpen}
          onOpenChange={setOtherOpen}
          title={t('live.guide.otherTimeTitle')}
        >
          <form className={styles.form} onSubmit={onOther}>
            <label className={styles.timeField}>
              <span>{t('live.guide.time')}</span>
              <input
                type="time"
                step={900}
                value={otherTime}
                required
                onChange={(event) => setOtherTime(event.target.value)}
              />
            </label>
            <div className={styles.dialogActions}>
              <span className={styles.spacer} />
              <AriaButton variant="ghost" onPress={() => setOtherOpen(false)}>
                {t('common.cancel')}
              </AriaButton>
              <AriaButton type="submit" variant="primary">
                {t('live.guide.jump')}
              </AriaButton>
            </div>
          </form>
        </FormDialog>
        {reminder.dialog}
        {record.dialogs}
      </main>
    </SpatialPage>
  );
}

/** The group of the guide for its search's link. */
function groupParamsOf(search: LiveGuideSearch): Record<string, string> {
  if (search.group !== undefined) return { group: String(search.group) };
  return search.fav ? { fav: 'true' } : {};
}

/** «Sa., 28.11., 06:00». */
const dateTime = (ms: number, language: string) =>
  new Intl.DateTimeFormat(language, {
    weekday: 'short',
    day: 'numeric',
    month: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  }).format(ms);

/**
 * LS-04 on a phone (14 section 4.2): a list per channel, what runs at the time (now or the chosen
 * one) and what comes after it. The programme opens its details, the channel's name tunes it.
 */
function PhoneGuide({
  t,
  rows,
  at,
  now,
  language,
  list,
  chosen,
}: {
  t: TFunction;
  rows: readonly LiveGuideRow[];
  at: number;
  now: number;
  language: string;
  list: string;
  chosen: boolean;
}) {
  return (
    <section aria-labelledby="live-guide-list">
      <h2 id="live-guide-list" className={styles.sectionTitle}>
        {chosen ? t('live.guide.at', { time: clockOf(at, language) }) : t('live.guide.jumpNow')}
      </h2>
      <ul className={styles.phoneList}>
        {rows.map((row) => {
          const sorted = [...row.programmes].sort((a, b) => a.start - b.start);
          const index = sorted.findIndex((entry) => isRunning(entry.start, entry.stop, at));
          const current = index >= 0 ? sorted[index] : undefined;
          const after = sorted.find((entry) => entry.start > at);
          const playing =
            current !== undefined &&
            isRunning(current.start, current.stop, now) &&
            !isBlocked(row.channel);
          const status = channelStatus(t, row.channel);
          return (
            <li key={row.channel.id} className={styles.phoneRow}>
              <SpatialGroup>
                <SpatialButtonLink
                  variant="ghost"
                  href={paths.liveWatch(row.channel.id, list)}
                  aria-label={`${channelTitle(row.channel)} ${t('live.channels.menu.watch')}`}
                >
                  <span className={styles.phoneChannel}>
                    <StationLogo name={row.channel.name} src={channelLogo(row.channel)} size="sm" />
                    {channelTitle(row.channel)}
                  </span>
                </SpatialButtonLink>
              </SpatialGroup>
              {status && (
                <span className={styles.phoneStatus}>
                  <ChannelStatus status={status} />
                </span>
              )}
              {current ? (
                <ProgrammeRow
                  time={rangeOf(t, current.start, current.stop, language)}
                  title={current.title}
                  subtitle={current.subtitle}
                  state={playing ? 'live' : 'upcoming'}
                  progress={playing ? channelProgress(t, current, now) : undefined}
                  meta={
                    after
                      ? `${t('live.epg.next')} ${clockOf(after.start, language)} ${after.title}`
                      : undefined
                  }
                  href={paths.liveProgramme(current.ref)}
                />
              ) : (
                <ProgrammeRow
                  time=""
                  title={noProgrammeText(t, row.channel)}
                  meta={
                    after
                      ? `${t('live.epg.next')} ${clockOf(after.start, language)} ${after.title}`
                      : undefined
                  }
                />
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
