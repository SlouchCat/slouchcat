/* The Android phone app: film player (app-mobile …/player/PlayerScreen.kt, landscape only), live
   player today (app-mobile …/livetv/LiveTvScreen.kt, LiveTvListScreen.kt), variant A and B.
   `land`: landscape (full screen); portrait: picture on top, channel list below. */

/* SlouchcatIconButton: 48 dp, icon 24, no ground. RoundButton (live today): the same on a round scrim. */
const pIcon = (name, label, a = 'none', cls = '') => `<button type="button" class="p-ib ${cls}" ${act(a)} aria-label="${esc(label)}" title="${esc(label)}">${icon(name)}</button>`;
const pRound = (name, label, a = 'none', cls = '') => pIcon(name, label, a, `round ${cls}`);

/* Badge (core/design Surfaces.kt): frame, 12 sp, an icon of 14 dp. */
function pBadge(text, tone = 'neutral', ic = '') {
  return `<span class="p-badge" data-tone="${tone}">${ic ? icon(ic) : ''}${esc(text)}</span>`;
}
function pChip() {
  if (S.behind) return pBadge(`${LAG} hinter Live`);
  return S.paused ? '' : pBadge('LIVE', 'accent');
}

/* The film's centre: JumpButton 64 dp (icon 34 with the number), PlayPause 84 dp on a dark circle. */
const pJump = (back) => `<button type="button" class="p-jump" ${act('none')} aria-label="${back ? '10 Sekunden zurück' : '10 Sekunden vor'}">${icon(back ? 'replay' : 'forward')}<span>10</span></button>`;
const pPlay = (a = 'pause') => `<button type="button" class="p-play" ${act(a)} aria-label="${S.paused ? 'Abspielen' : 'Pause'}">${icon(S.paused ? 'play' : 'pause')}</button>`;
/* Variants: previous and next channel in the place and the size of the jumps. */
const pStep = (dir) => `<button type="button" class="p-jump p-step" ${act(dir)} aria-label="${dir === 'prev' ? 'Vorheriger Sender' : 'Nächster Sender'}">${icon(dir === 'prev' ? 'previous' : 'next')}</button>`;

/* Tool (`.vp-tool`): icon 22 and word 14 sp in a pill of 48 dp; the accent when on. */
const pTool = (ic, text, on = false, a = 'none') => `<button type="button" class="p-tool ${on ? 'on' : ''}" ${act(a)}>${icon(ic)}<span>${esc(text)}</span></button>`;

/* SlouchcatButton secondary small; the film's SkipButton has the icon after the word. */
const pToLive = (trailing) => `<button type="button" class="p-btn" ${act('toLive')}>${trailing ? '' : icon('next')}<span>Zu Live</span>${trailing ? icon('next') : ''}</button>`;

function pSeek(film, c) {
  if (film) {
    const marks = FILM.chapters.map((x) => `<i class="p-mark" style="left:${x * 100}%"></i>`).join('');
    return `<div class="p-seek"><span class="p-rail"></span><span class="p-rail buf" style="width:${FILM.buffered * 100}%"></span><span class="p-rail played" style="width:${FILM.played * 100}%"></span>${marks}<i class="p-knob" style="left:${FILM.played * 100}%"></i></div>`;
  }
  const p = progress(c);
  const ahead = S.behind ? `<span class="p-rail buf" style="left:${p.at * 100}%;width:${(p.live - p.at) * 100}%"></span><i class="p-edge" style="left:${p.live * 100}%"></i>` : '';
  return `<div class="p-seek is-static" role="progressbar" aria-label="Verlauf von ${esc(nowTitle(c))}"><span class="p-rail"></span>${ahead}<span class="p-rail played" style="width:${p.at * 100}%"></span></div>`;
}

/* NowAndNext (LiveTvProgramme.kt): «Jetzt · Titel · 20:15 – 21:45», progress, «Danach · 21:45 · Titel». */
function pNowNext(c, cls = '') {
  if (!c.now) return '';
  const p = progress(c);
  return `<div class="p-nn ${cls}"><span class="p-now">Jetzt${SEP}${esc(c.now[2])}${SEP}${nowTimes(c)}</span><span class="p-prog"><span style="width:${p.live * 100}%"></span></span><span class="p-next">Danach${SEP}${c.next[0]}${SEP}${esc(c.next[2])}</span></div>`;
}

const pStatus = () => `<div class="p-status" aria-hidden="true"><span>${CLOCK}</span><span class="p-sico"><i></i><i></i><b></b></span></div>`;

/* ---------- film ---------- */

function pFilm(land) {
  if (!land) {
    return `${pStatus()}<div class="p-note"><p>Der Film-Player dreht das Handy ins Querformat (PlayerFeature.kt: <code>SENSOR_LANDSCAPE</code>). Hochkant gibt es ihn nicht.</p><button type="button" class="p-btn" data-tool-device="phonel">Querformat zeigen</button></div>`;
  }
  return `<div class="p-video">${pic(FILM.img, 'p-img')}</div>
  <div class="pf ${shownNow() ? '' : 'is-off'}" data-ov="is-off">
    <div class="pf-col pf-shade">
      <div class="pf-top">${pIcon('back', 'Player schliessen')}<div class="pf-titles"><b>${FILM.title}</b><small>${FILM.year}${SEP}Film${SEP}${FILM.runtime}</small></div>${pIcon('info', 'Wiedergabe-Info')}</div>
      <div class="pf-fill"></div>
      <div class="pf-bottom">
        <div class="pf-seekrow"><span class="pf-tc">${FILM.pos}</span>${pSeek(true)}<span class="pf-tc end">${FILM.rem}</span></div>
        <div class="pf-tools">${pTool('audioTrack', 'Ton')}${pTool('subtitles', 'Untertitel', true)}${pTool('hd', 'Qualität')}${pTool('speed', 'Geschwindigkeit')}</div>
      </div>
    </div>
    <div class="pf-center">${pJump(true)}${pPlay()}${pJump(false)}</div>
  </div>`;
}

/* ---------- the channel list below the picture (portrait) ---------- */

function pList() {
  const chips = GROUPS.map((g) => `<button type="button" class="p-chip" ${act('none')} aria-pressed="${g === 'Alle'}">${g}</button>`).join('');
  const rows = CHANNELS.map((c, i) => `<div class="p-row ${i === S.ch ? 'is-current' : ''}" ${act('watch', `data-i="${i}" role="button"`)}>
      <span class="p-rnum">${c.n}</span>${logo(c, 'p-rlogo')}
      <span class="p-rmain"><b>${esc(c.name)}</b>${c.now ? pNowNext(c, 'in-list') : ''}</span>
      ${pIcon('star', c.fav ? 'Aus den Favoriten entfernen' : 'Zu den Favoriten', 'none', c.fav ? 'is-fav' : 'is-dim')}
    </div>`).join('');
  return `<div class="p-list"><div class="p-chips">${chips}</div><div class="p-rows">${rows}</div></div>`;
}

/* ---------- live today, and variant B ---------- */

function pLiveBlock(land, b) {
  const c = ch();
  const side = b ? pIcon : pRound;
  const top = `<div class="pl-top">${side('back', 'Zurück')}
      <div class="pl-chan"><span class="pl-num">${c.n}</span>${logo(c, 'pl-logo')}<span class="pl-name">${esc(c.name)}</span>${pChip()}</div>
      ${side('audioTrack', 'Tonspur')}${side('grid', 'Programmführer')}${land ? side('list', 'Senderliste', 'openList') : ''}</div>`;
  const mid = b
    ? `<div class="pl-mid">${pStep('prev')}${pPlay()}${pStep('next')}</div>`
    : `<div class="pl-mid">${pRound('previous', 'Vorheriger Sender', 'prev')}${pRound(S.paused ? 'play' : 'pause', S.paused ? 'Fortsetzen' : 'Pause', 'pause')}${pRound('next', 'Nächster Sender', 'next')}</div>`;
  const pauseRow = S.paused || S.behind
    ? `<div class="pl-pause"><div class="pl-badges">${S.paused ? pBadge('Pausiert', 'neutral', 'pause') : ''}</div>${S.behind ? pToLive(b) : ''}</div>`
    : '';
  const overlay = `<div class="pl ${b ? 'b' : ''} ${shownNow() ? '' : 'is-off'}" data-ov="is-off">
      <div class="pl-col ${b ? 'pf-shade' : 'pl-shade'}"><div>${top}${pNowNext(c, 'in-overlay')}</div>${mid}${pauseRow}</div>
    </div>`;
  if (land) return `<div class="p-video">${pic(c.img, 'p-img')}</div>${overlay}${S.list ? pPanel() : ''}`;
  return `${pStatus()}<div class="p-port"><div class="p-pic"><div class="p-video">${pic(c.img, 'p-img')}</div>${overlay}</div>${pList()}</div>`;
}

/* The channel list quer: a panel over the picture (ListPanel, 380 dp, elevated). */
function pPanel() {
  return `<div class="p-panel"><div class="p-bar"><b>Senderliste</b>${pIcon('grid', 'Programmführer')}${pIcon('close', 'Schliessen', 'closeList')}</div>${pList()}</div>`;
}

/* ---------- variant A ---------- */

function pLiveA(land) {
  const c = ch();
  const titles = `<div class="pf-titles"><b class="a-prow"><span class="pl-num">${c.n}</span>${logo(c, 'pl-logo')}<span class="pl-name">${esc(c.name)}</span>${pChip()}</b><small>${c.now ? `Jetzt${SEP}${esc(c.now[2])}` : 'Keine Programmdaten'}</small></div>`;
  const right = land ? '' : `${pIcon('audioTrack', 'Tonspur')}${pIcon('grid', 'Programmführer')}`;
  const state = S.paused ? `<div class="pa-state">${pBadge('Pausiert', 'neutral', 'pause')}</div>` : '';
  const seekrow = c.now
    ? `<div class="pf-seekrow"><span class="pf-tc">${c.now[0]}</span>${pSeek(false, c)}<span class="pf-tc end">${c.now[1]}</span></div>`
    : '';
  const tools = land ? `<div class="pf-tools">${pTool('audioTrack', 'Tonspur', false)}${pTool('list', 'Senderliste', false, 'openList')}${pTool('grid', 'Programmführer')}</div>` : '';
  const next = c.now ? `<p class="pa-next">Danach${SEP}${c.next[0]}${SEP}${esc(c.next[2])}</p>` : '';
  const overlay = `<div class="pf a ${shownNow() && !(land && S.list) ? '' : 'is-off'}" data-ov="is-off"${land ? ' data-list="hide"' : ''}>
      <div class="pf-col pf-shade">
        <div class="pf-top">${pIcon('back', 'Zurück')}${titles}${right}</div>
        <div class="pf-fill"></div>
        <div class="pf-bottom">${state}${seekrow}${next}${tools}</div>
      </div>
      <div class="pf-center">${pStep('prev')}${pPlay()}${pStep('next')}</div>
      ${S.behind ? `<div class="pa-skip">${pToLive(true)}</div>` : ''}
    </div>`;
  if (land) return `<div class="p-video">${pic(c.img, 'p-img')}</div>${overlay}${S.list ? pPanel() : ''}`;
  return `${pStatus()}<div class="p-port"><div class="p-pic is-a ${S.paused || S.behind ? 'is-tall' : ''}"><div class="p-video">${pic(c.img, 'p-img')}</div>${overlay}</div>${pList()}</div>`;
}

function phoneScreen(variant, land) {
  if (variant === 'film') return pFilm(land);
  if (variant === 'today') return pLiveBlock(land, false);
  if (variant === 'b') return pLiveBlock(land, true);
  return pLiveA(land);
}
