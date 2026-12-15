/* The Android TV app on a 960 x 540 dp screen: film player (app-tv …/player/PlayerScreen.kt),
   live player today (app-tv …/livetv/LiveTvScreen.kt), variant A and B. Variants change the look
   only: no focusable buttons in the live overlay, the keys stay as they are. */

/* TvBadge: 22 dp, frame 1, radius 5, padding 8; the accent tone has a dot of 5 dp. */
function tBadge(text, tone = 'plain') {
  return `<span class="t-badge" data-tone="${tone}">${tone === 'accent' ? '<i></i>' : ''}${esc(text)}</span>`;
}
function tChip() {
  if (S.behind) return tBadge(`${LAG} hinter Live`);
  return S.paused ? '' : tBadge('LIVE', 'accent');
}

/* NowAndNext (LiveTvProgramme.kt, TV): «Jetzt · Titel» with its times, the bar (520 dp), «Danach · 21:45 · Titel». */
function tNowNext(c) {
  if (!c.now) return '';
  const p = progress(c);
  return `<div class="t-nn"><div class="t-nowrow"><b>Jetzt${SEP}${esc(c.now[2])}</b><small>${nowTimes(c)}</small></div><span class="t-prog"><span style="width:${p.live * 100}%"></span></span><small class="t-next">Danach${SEP}${c.next[0]}${SEP}${esc(c.next[2])}</small></div>`;
}

const tPill = (ic, text) => `<span class="t-pill">${icon(ic)}${esc(text)}</span>`;

/* ---------- film ---------- */

function tFilm() {
  const marks = FILM.chapters.map((x) => `<i class="t-mark" style="left:${x * 100}%"></i>`).join('');
  return `<div class="t-video">${pic(FILM.img, 't-img')}</div>
  <div class="tf ${shownNow() ? '' : 'is-off'}" data-ov="is-off">
    <div class="tf-shade"></div>
    <div class="tf-top"><div class="tf-titles"><small>${FILM.year}${SEP}Film${SEP}${FILM.runtime}</small><h1>${FILM.title}</h1></div><div class="tf-clock"><b>${CLOCK}</b><small>Endet um ${FILM.ends}</small></div></div>
    <div class="tf-bot">
      <div class="tf-state">${S.paused ? `${icon('pause')}<span>Pausiert</span>` : ''}</div>
      <div class="tf-seek is-focus"><span class="tf-track"></span><span class="tf-track fill" style="width:${FILM.played * 100}%"></span>${marks}<i class="tf-knob" style="left:${FILM.played * 100}%"></i></div>
      <div class="tf-times"><b>${FILM.pos}</b><b class="tx2">${FILM.rem}</b></div>
      <div class="tf-btns">${tPill('audioTrack', 'Ton')}${tPill('subtitles', 'Untertitel')}${tPill('hd', 'Qualität')}${tPill('info', 'Info')}</div>
    </div>
  </div>`;
}

/* ---------- live today, and variant B ---------- */

function tLiveBlock(b) {
  const c = ch();
  const shown = shownNow();
  const badges = `${S.paused ? tBadge('Pausiert') : ''}${tChip()}`;
  const block = `<div class="tl-col">
      <div class="tl-row"><span class="tl-num">${c.n}</span>${logo(c, 'tl-logo')}<span class="tl-name">${esc(c.name)}</span>${badges}</div>
      ${tNowNext(c)}
    </div>`;
  if (!b) return `<div class="t-video">${pic(c.img, 't-img')}</div><div class="tl ${shown ? '' : 'is-off'}" data-ov="is-off">${block}</div>`;
  return `<div class="t-video">${pic(c.img, 't-img')}</div><div class="tl b ${shown ? '' : 'is-off'}" data-ov="is-off"><div class="tb-shade"></div>${block}</div>`;
}

/* ---------- variant A ---------- */

function tLiveA() {
  const c = ch();
  const p = progress(c);
  const ahead = S.behind ? `<span class="tf-track ahead" style="left:${p.at * 100}%;width:${(p.live - p.at) * 100}%"></span><i class="ta-edge" style="left:${p.live * 100}%"></i>` : '';
  const bar = c.now
    ? `<div class="tf-seek"><span class="tf-track"></span>${ahead}<span class="tf-track fill" style="width:${p.at * 100}%"></span></div>
       <div class="tf-times"><b>${c.now[0]}</b><b class="tx2">${c.now[1]}</b></div>
       <p class="ta-next">Danach${SEP}${c.next[0]}${SEP}${esc(c.next[2])}</p>`
    : '<p class="ta-next">Keine Programmdaten</p>';
  return `<div class="t-video">${pic(c.img, 't-img')}</div>
  <div class="tf a ${shownNow() ? '' : 'is-off'}" data-ov="is-off">
    <div class="tf-shade"></div>
    <div class="tf-top"><div class="tf-titles"><h1 class="ta-chan"><span class="tl-num">${c.n}</span>${logo(c, 'ta-logo')}<span class="ta-name">${esc(c.name)}</span>${tChip()}</h1><small class="ta-now">${c.now ? `Jetzt${SEP}${esc(c.now[2])}` : ''}</small></div>
      <div class="tf-clock"><b>${CLOCK}</b>${c.now ? `<small>Endet um ${c.now[1]}</small>` : ''}</div></div>
    <div class="tf-bot">
      <div class="tf-state">${S.paused ? `${icon('pause')}<span>Pausiert</span>` : ''}</div>
      ${bar}
    </div>
  </div>`;
}

function tvScreen(variant) {
  if (variant === 'film') return tFilm();
  if (variant === 'today') return tLiveBlock(false);
  if (variant === 'b') return tLiveBlock(true);
  return tLiveA();
}
