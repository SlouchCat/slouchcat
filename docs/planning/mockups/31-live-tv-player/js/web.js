/* The browser: film player (web/src/ui/PlayerChrome.tsx), live player today
   (web/src/features/livetv/LiveTvChannelPage.tsx), variant A and variant B. `phone`: the layout of
   usePlayerLayout below 768 px. */

/* A button of web/src/ui/Button.tsx: variant, size, iconOnly, overlay. */
function wb(o) {
  const cls = ['w-btn', o.v || 'ghost', o.size || '', o.iconOnly ? 'iconOnly' : '', o.overlay ? 'overlay' : '', o.cls || ''].join(' ');
  const label = o.label ? `aria-label="${esc(o.label)}" title="${esc(o.label)}"` : '';
  const text = o.text ? `<span class="${o.textCls || ''}">${esc(o.text)}</span>` : '';
  return `<button type="button" class="${cls}" ${act(o.act || 'none')} ${label}>${o.icon ? icon(o.icon) : ''}${text}</button>`;
}

const wVideo = (file) => `<div class="w-video">${pic(file, 'w-img')}</div>`;

/* The seek bar of the film (SeekBar.module.css): track, buffered, played, chapter marks. */
function wSeek() {
  const marks = FILM.chapters.map((x) => `<i class="w-mark" style="left:${x * 100}%"></i>`).join('');
  return `<div class="w-seek"><div class="w-track"><span class="w-buf" style="width:${FILM.buffered * 100}%"></span><span class="w-played" style="width:${FILM.played * 100}%"></span>${marks}</div></div>`;
}

/* Variant A: the same bar, not draggable. Accent up to the picture shown; behind live, the stretch
   from there to the live edge in the colour of «buffered» and a mark at the live edge. */
function wLiveBar(c) {
  const p = progress(c);
  const ahead = S.behind ? `<span class="w-buf" style="left:${p.at * 100}%;width:${(p.live - p.at) * 100}%"></span><i class="w-edge" style="left:${p.live * 100}%"></i>` : '';
  return `<div class="w-seek is-static" role="progressbar" aria-label="Verlauf von ${esc(nowTitle(c))}"><div class="w-track">${ahead}<span class="w-played" style="width:${p.at * 100}%"></span></div></div>`;
}

const liveChip = () => '<span class="w-live">LIVE</span>';
const lagChip = () => `<span class="w-lag" aria-label="${LAG} hinter Live">−${LAG}</span>`;
function chip() {
  if (S.behind) return lagChip();
  return S.paused ? '' : liveChip();
}

/* ---------- film ---------- */

function wFilm(phone) {
  const playIcon = S.paused ? 'play' : 'pause';
  const mute = wb({ icon: 'volume', iconOnly: true, label: 'Ton aus' });
  const subs = wb({ icon: 'subtitles', iconOnly: phone, text: phone ? '' : 'Aus', textCls: 'pc-panelText', label: 'Untertitel: Aus' });
  const audio = wb({ icon: 'audioTrack', iconOnly: phone, text: phone ? '' : 'Deutsch', textCls: 'pc-panelText', label: 'Ton: Deutsch' });
  const gear = wb({ icon: 'settings', iconOnly: true, label: 'Einstellungen' });
  const size = phone ? 'lg' : '';
  const transport = [
    wb({ icon: 'replay', iconOnly: true, size, label: '10 Sekunden zurück' }),
    wb({ icon: playIcon, iconOnly: true, size, label: S.paused ? 'Abspielen' : 'Pause', act: 'pause' }),
    wb({ icon: 'forward', iconOnly: true, size, label: phone ? '10 Sekunden vor' : '30 Sekunden vor' }),
  ].join('');
  const time = `<button type="button" class="w-btn ghost" ${act('none')}><span class="pc-time">${FILM.pos} / ${FILM.dur}</span></button>`;
  const pip = wb({ icon: 'pictureInPicture', iconOnly: true, label: 'Bild-in-Bild' });
  const fs = wb({ icon: 'fullscreen', iconOnly: true, label: 'Vollbild' });
  return `${wVideo(FILM.img)}
  <div class="pc ${shownNow() ? '' : 'is-hidden'}" data-ov="is-hidden" data-layout="${phone ? 'phone' : 'desktop'}">
    <div class="pc-top">
      ${wb({ icon: 'back', iconOnly: true, label: 'Zurück' })}
      ${phone ? `<div class="pc-options pc-group">${mute}${subs}${audio}${gear}</div>` : ''}
      <div class="pc-heading"><h1 class="pc-title">${pic(FILM.logo, 'pc-logo', FILM.title)}</h1><p class="pc-detail">${FILM.year}${SEP}${FILM.genres}</p></div>
      ${phone ? '' : pip + fs}
    </div>
    ${phone ? `<div class="pc-center"><div class="pc-group">${transport}</div></div>` : ''}
    <div class="pc-bottom">
      <div class="pc-line"><span class="pc-lineLabel">${FILM.title}${SEP}${FILM.chapter}</span>${phone ? `<div class="pc-view pc-group">${time}${pip}${fs}</div>` : time}</div>
      ${wSeek()}
      ${phone ? '' : `<div class="pc-bar"><div class="pc-group">${transport}${mute}</div><div class="pc-group">${subs}${audio}${gear}${wb({ icon: 'help', iconOnly: true, label: 'Tastenkürzel' })}</div></div>
      <div class="pc-tabs">${wb({ text: 'Kapitel' })}${wb({ text: 'Besetzung' })}${wb({ text: 'Info' })}</div>`}
    </div>
  </div>`;
}

/* ---------- live: now and next, channel list (NowNext.tsx, ChannelList.tsx) ---------- */

function wNowNext(c, cls) {
  if (!c.now) return `<p class="lt-noGuide">Keine Programmdaten</p>`;
  const p = progress(c);
  return `<span class="${cls}">
    <span class="lt-nowLine"><span class="lt-plabel">Jetzt</span><span class="lt-ptime">${nowTimes(c)}</span><span class="lt-ptitle">${esc(c.now[2])}</span></span>
    <span class="lt-pprog"><span class="w-progress"><span style="width:${p.live * 100}%"></span></span></span>
    <span class="lt-nextLine"><span class="lt-plabel">Danach</span><span class="lt-ptime">${c.next[0]} – ${c.next[1]}</span><span class="lt-ptitle">${esc(c.next[2])}</span></span>
  </span>`;
}

function wListRow(c, i) {
  const p = progress(c);
  const nn = c.now
    ? `<span class="lt-nnList"><span class="lt-nowLine"><span class="lt-plabel">Jetzt</span><span class="lt-ptitle">${esc(c.now[2])}</span></span><span class="lt-pprog"><span class="w-progress"><span style="width:${p.live * 100}%"></span></span></span><span class="lt-nextLine"><span class="lt-plabel">Danach</span><span class="lt-ptitle">${esc(c.next[2])}</span></span></span>`
    : '';
  return `<li class="lt-rowItem"><a class="lt-row" ${act('watch', `data-i="${i}"`)} ${i === S.ch ? 'aria-current="true"' : ''}><span class="lt-number">${c.n}</span>${logo(c, 'lt-logo')}<span class="lt-rowMain"><span class="lt-rowName">${esc(c.name)}</span>${nn}</span></a>
    <span class="lt-star">${wb({ size: 'sm', iconOnly: true, icon: 'star', cls: c.fav ? 'is-fav' : '', label: `${c.name}: Favorit` })}</span></li>`;
}

function wListLayer() {
  const chips = GROUPS.map((g) => `<button type="button" class="w-chip" ${act('none')} aria-pressed="${g === 'Alle'}">${g}</button>`).join('');
  return `<section class="lt-layer" aria-label="Senderliste">
    <div class="lt-layerHead"><h2 class="lt-layerTitle">Senderliste</h2>${wb({ icon: 'close', text: 'Schliessen', act: 'closeList' })}</div>
    <div class="lt-list"><div class="w-chips">${chips}</div><ul class="lt-rows">${CHANNELS.map(wListRow).join('')}</ul></div>
  </section>`;
}

/* ---------- live today, and variant B (the same layout, the film's look) ---------- */

function wLiveBlock(phone, b) {
  const c = ch();
  const pauseLabel = S.paused ? 'Fortsetzen' : 'Pause';
  const back = b ? wb({ icon: 'back', iconOnly: true, label: 'Zurück', act: 'none' }) : wb({ icon: 'back', text: 'Zurück' });
  const toLive = S.behind ? wb({ v: 'secondary', icon: b ? '' : 'forward', overlay: !b, text: 'Zu Live', act: 'toLive' }) : '';
  // B: the film's panel buttons, words beside the icon; at phone width icons only, as the film's options.
  const list = b
    ? wb({ icon: 'list', iconOnly: phone, text: phone ? '' : 'Senderliste', label: 'Senderliste', act: 'openList' })
    : wb({ v: 'secondary', icon: 'list', overlay: true, text: 'Senderliste', act: 'openList' });
  const guide = b
    ? wb({ icon: 'grid', iconOnly: phone, text: phone ? '' : 'Programmführer', label: 'Programmführer' })
    : wb({ v: 'secondary', icon: 'grid', overlay: true, text: 'Programmführer' });
  const pauseState = S.paused ? (b ? `${icon('pause', 'b-pauseIcon')}Pausiert` : 'Pausiert') : '';
  return `${wVideo(c.img)}
  <div class="lt ${b ? 'b' : ''} ${shownNow() ? '' : 'is-hidden'}" data-ov="is-hidden" data-layout="${phone ? 'phone' : 'desktop'}">
    <div class="lt-overlay">
      <div class="lt-bar">
        ${back}
        <p class="lt-channel"><span class="lt-num">${c.n}</span>${logo(c, 'lt-logo')}<span class="lt-name">${esc(c.name)}</span>${chip()}</p>
        ${wNowNext(c, 'lt-nnOverlay')}
      </div>
      <p class="lt-pause">${pauseState}</p>
      <div class="lt-controls">
        ${wb({ icon: S.paused ? 'play' : 'pause', iconOnly: true, label: pauseLabel, act: 'pause' })}
        ${toLive}
        ${wb({ icon: 'previous', iconOnly: true, label: 'Vorheriger Sender', act: 'prev' })}
        ${wb({ icon: 'next', iconOnly: true, label: 'Nächster Sender', act: 'next' })}
        ${wb({ icon: 'volume', iconOnly: true, label: 'Ton aus' })}
        ${b ? '<span class="b-gap"></span>' : ''}
        ${list}${guide}
      </div>
    </div>
  </div>
  ${S.list ? wListLayer() : ''}`;
}

/* ---------- variant A: the film's frame ---------- */

function wLiveA(phone) {
  const c = ch();
  const size = phone ? 'lg' : '';
  const pause = wb({ icon: S.paused ? 'play' : 'pause', iconOnly: true, size, label: S.paused ? 'Fortsetzen' : 'Pause', act: 'pause' });
  const prev = wb({ icon: 'previous', iconOnly: true, size, label: 'Vorheriger Sender', act: 'prev' });
  const next = wb({ icon: 'next', iconOnly: true, size, label: 'Nächster Sender', act: 'next' });
  const mute = wb({ icon: 'volume', iconOnly: true, label: 'Ton aus' });
  const list = wb({ icon: 'list', iconOnly: phone, text: phone ? '' : 'Senderliste', label: 'Senderliste', act: 'openList' });
  const guide = wb({ icon: 'grid', iconOnly: phone, text: phone ? '' : 'Programmführer', label: 'Programmführer' });
  const fs = S.fullscreen ? `<span class="a-new">${wb({ icon: 'fullscreen', iconOnly: true, label: 'Vollbild' })}${mockvar('neu, braucht Marcos Entscheid')}</span>` : '';
  const toLive = S.behind ? wb({ v: 'secondary', text: 'Zu Live', act: 'toLive' }) : '';
  const state = S.paused || S.behind
    ? `<div class="a-state"><span class="a-stateText">${S.paused ? `${icon('pause')}Pausiert` : ''}</span>${toLive}</div>`
    : '';
  const line = c.now
    ? `<div class="pc-line"><span class="pc-lineLabel a-next"><span class="a-nextLabel">Danach</span> ${c.next[0]}${SEP}${esc(c.next[2])}</span><span class="pc-time a-times">${nowTimes(c)}</span></div>${wLiveBar(c)}`
    : '<div class="pc-line"><span class="pc-lineLabel a-next">Keine Programmdaten</span></div>';
  return `${wVideo(c.img)}
  <div class="pc live ${shownNow() && !S.list ? '' : 'is-hidden'}" data-ov="is-hidden" data-list="hide" data-layout="${phone ? 'phone' : 'desktop'}">
    <div class="pc-top">
      ${wb({ icon: 'back', iconOnly: true, label: 'Zurück' })}
      ${phone ? `<div class="pc-options pc-group">${mute}${list}${guide}${S.fullscreen ? fs : ''}</div>` : ''}
      <div class="pc-heading">
        <h1 class="pc-title a-chan"><span class="a-num">${c.n}</span>${logo(c, 'lt-logo')}<span class="a-name">${esc(c.name)}</span>${chip()}</h1>
        <p class="pc-detail">${c.now ? `Jetzt${SEP}${esc(c.now[2])}` : ''}</p>
      </div>
      ${phone ? '' : fs}
    </div>
    ${phone ? `<div class="pc-center"><div class="pc-group">${prev}${pause}${next}</div></div>` : ''}
    <div class="pc-bottom">
      ${state}
      ${line}
      ${phone ? '' : `<div class="pc-bar"><div class="pc-group">${prev}${pause}${next}${mute}</div><div class="pc-group">${list}${guide}</div></div>`}
    </div>
  </div>
  ${S.list ? wListLayer() : ''}`;
}

function webScreen(variant, phone) {
  if (variant === 'film') return wFilm(phone);
  if (variant === 'today') return wLiveBlock(phone, false);
  if (variant === 'b') return wLiveBlock(phone, true);
  return wLiveA(phone);
}
