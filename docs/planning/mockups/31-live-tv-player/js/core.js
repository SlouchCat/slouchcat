/* Mockup Konzept 31: the live player compared with the film player. Shared data, state and
   helpers. No build, no library; every function is global. Pictures only through pic() from img/
   (scripts/design-media.sh link, never in git). */

const IMG = 'img/';

/* The film of the reference: a real title of the test library (data of mockup 27). */
const FILM = {
  title: 'Tenzing',
  year: 2026,
  genres: 'Drama, Historie',
  runtime: '2 Std. 6 Min.',
  pos: '0:47:12',
  dur: '2:06:00',
  rem: '−1:18:48',
  played: 0.3746,
  buffered: 0.43,
  chapter: 'Kapitel 4',
  chapters: [0.11, 0.22, 0.31, 0.47, 0.62, 0.78, 0.9],
  ends: '22:11',
  img: 'b-1.webp',
  logo: 'l-1.webp',
};

/* Invented channels; logos are drawn initials, no broadcaster artwork. «Talwerk 24» has no
   programme data. The picture of a channel is a neutral still of the picture set. */
const CHANNELS = [
  { n: 1, name: 'Seeland TV', ini: 'ST', tone: 'sky', img: 'b-3.webp', now: ['20:30', '21:15', 'Regionaljournal'], next: ['21:15', '21:30', 'Wetter'] },
  { n: 2, name: 'Nordwelle', ini: 'NW', tone: 'teal', img: 'b-3.webp', now: ['20:15', '22:00', 'Spielfilm: Die lange Reise'], next: ['22:00', '22:20', 'Spätnachrichten'] },
  { n: 3, name: 'Bergsicht', ini: 'BS', tone: 'violet', img: 'b-109.webp', now: ['20:15', '21:45', 'Leben im Schnee'], next: ['21:45', '22:15', 'Nachrichten am Abend'], fav: true },
  { n: 4, name: 'Kanal Kultur', ini: 'KK', tone: 'amber', img: 'b-3.webp', now: ['20:00', '22:00', 'Konzert im Park'], next: ['22:00', '22:30', 'Kulturplatz'] },
  { n: 5, name: 'Sport Zwei', ini: 'S2', tone: 'lime', img: 'b-109.webp', now: ['20:30', '22:30', 'Eishockey: Halbfinal'], next: ['22:30', '23:00', 'Sport am Abend'], fav: true },
  { n: 6, name: 'Rheinblick', ini: 'RB', tone: 'rose', img: 'b-3.webp', now: ['20:45', '21:30', 'Quiz der Woche'], next: ['21:30', '22:15', 'Reportage'] },
  { n: 7, name: 'Talwerk 24', ini: 'T24', tone: 'coral', img: 'b-109.webp', now: null, next: null },
];
const GROUPS = ['Favoriten', 'Alle', 'Regional', 'Doku', 'Sport'];
const CLOCK = '20:52';
const LAG = '4:12';

/* State shared by all four pictures of a comparison. */
const S = {
  device: 'web',
  view: 'grid',
  variant: 'a',
  ch: 2,
  overlay: true,
  paused: false,
  behind: false,
  list: false,
  fullscreen: false,
  instant: false,
};

const ch = () => CHANNELS[S.ch];
/* The overlay stays while paused (11.5, 12.2), on every device. */
const shownNow = () => S.overlay || S.paused;
const minutes = (t) => { const [h, m] = t.split(':').map(Number); return h * 60 + m; };
/* Share of the programme run at the clock (live edge) and at the picture shown (behind: 4:12 earlier). */
function progress(c) {
  if (!c.now) return { live: 0, at: 0 };
  const a = minutes(c.now[0]);
  const b = minutes(c.now[1]);
  const t = minutes(CLOCK);
  const live = Math.min(1, Math.max(0, (t - a) / (b - a)));
  const at = S.behind ? Math.max(0, (t - 4.2 - a) / (b - a)) : live;
  return { live, at };
}

function esc(s) {
  return String(s).replace(/[&<>"]/g, (x) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[x]);
}

/* A real picture of the set; a missing file leaves the drawn ground of the frame, never a broken image. */
function pic(file, cls = '', alt = '') {
  return `<img class="${cls}" src="${IMG}${file}" alt="${esc(alt)}" decoding="async" onerror="this.hidden=true">`;
}

/* A channel logo: drawn initials in one of the accent tones. */
function logo(c, cls) {
  return `<span class="chlogo ${cls}" data-tone="${c.tone}" aria-hidden="true">${esc(c.ini)}</span>`;
}

/* The icons of web/src/ui/Icon.tsx (viewBox 24, stroke 1.75). The apps draw their own set
   (SlouchcatIcon); the mockup uses these for all three. */
const ICONS = {
  back: '<path d="M15 5l-7 7 7 7" fill="none"/>',
  play: '<path d="M8 5.5v13a1 1 0 0 0 1.5.86l10.4-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5Z"/>',
  pause: '<rect x="6.5" y="5" width="3.5" height="14" rx="1"/><rect x="14" y="5" width="3.5" height="14" rx="1"/>',
  replay: '<path d="M4 12a8 8 0 1 0 2.3-5.7M4 5v5h5" fill="none"/>',
  forward: '<path d="M20 12a8 8 0 1 1-2.3-5.7M20 5v5h-5" fill="none"/>',
  previous: '<path d="M18 6.5v11a1 1 0 0 1-1.5.86L8.4 13.3a1.5 1.5 0 0 1 0-2.6l8.1-5.06A1 1 0 0 1 18 6.5Z"/><path d="M6 5.5v13" fill="none"/>',
  next: '<path d="M6 6.5v11a1 1 0 0 0 1.5.86l8.1-5.06a1.5 1.5 0 0 0 0-2.6L7.5 5.64A1 1 0 0 0 6 6.5Z"/><path d="M18 5.5v13" fill="none"/>',
  volume: '<path d="M4 9.5v5h3.5L12 19V5L7.5 9.5H4Z"/><path d="M15.5 9a4 4 0 0 1 0 6M18 6.5a7.5 7.5 0 0 1 0 11" fill="none"/>',
  subtitles: '<rect x="3" y="5" width="18" height="14" rx="2" fill="none"/><path d="M7 12h3M12.5 12H17M7 15.5h6.5M16 15.5h1" fill="none"/>',
  audioTrack: '<path d="M4 10.5v3M8 7.5v9M12 4.5v15M16 8v8M20 10.5v3" fill="none"/>',
  settings: '<path d="M10.4 3.5h3.2l.5 2.4 1.7 1 2.3-.8 1.6 2.8-1.8 1.6v2l1.8 1.6-1.6 2.8-2.3-.8-1.7 1-.5 2.4h-3.2l-.5-2.4-1.7-1-2.3.8-1.6-2.8 1.8-1.6v-2L4.3 8.9l1.6-2.8 2.3.8 1.7-1Z" fill="none"/><circle cx="12" cy="12" r="2.75" fill="none"/>',
  help: '<circle cx="12" cy="12" r="9" fill="none"/><path d="M9.6 9.4a2.5 2.5 0 1 1 3.4 2.3c-.6.3-1 .8-1 1.5v.6M12 16.6v.1" fill="none"/>',
  fullscreen: '<path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" fill="none"/>',
  pictureInPicture: '<rect x="3.5" y="5" width="17" height="14" rx="2" fill="none"/><rect x="12" y="12" width="6" height="4.5" rx="1"/>',
  list: '<path d="M9 6.5h11M9 12h11M9 17.5h11M4.5 6.5h.1M4.5 12h.1M4.5 17.5h.1" fill="none"/>',
  grid: '<rect x="4" y="4" width="7" height="7" rx="1" fill="none"/><rect x="13" y="4" width="7" height="7" rx="1" fill="none"/><rect x="4" y="13" width="7" height="7" rx="1" fill="none"/><rect x="13" y="13" width="7" height="7" rx="1" fill="none"/>',
  star: '<path d="M12 3.8l2.5 5.1 5.6.8-4 4 .9 5.6-5-2.6-5 2.6.9-5.6-4-4 5.6-.8Z" fill="none"/>',
  close: '<path d="M6 6l12 12M18 6L6 18" fill="none"/>',
  info: '<circle cx="12" cy="12" r="9" fill="none"/><path d="M12 11v5.5M12 7.6v.1" fill="none"/>',
  alert: '<path d="M12 4 2.8 19.5h18.4L12 4Z" fill="none"/><path d="M12 10v4.5M12 17v.1" fill="none"/>',
  /* Not in the web set (the phone app has its own «Hd» and «Speed»): drawn for the mockup. */
  hd: '<rect x="3" y="5.5" width="18" height="13" rx="2" fill="none"/><path d="M7 9.5v5M7 12h3.5M10.5 9.5v5M14 9.5v5h1.5a2.5 2.5 0 0 0 0-5Z" fill="none"/>',
  speed: '<path d="M4.5 17a8 8 0 1 1 15 0" fill="none"/><path d="M12 13l3.5-4" fill="none"/>',
};
function icon(name, cls = '') {
  return `<svg class="ic ${cls}" viewBox="0 0 24 24" aria-hidden="true" focusable="false">${ICONS[name]}</svg>`;
}

/* A control inside a drawn screen: clickable with the mouse, out of the Tab order (the shell's
   switches are the keyboard's way through the mockup). */
function act(name, extra = '') {
  return `data-act="${name}" tabindex="-1" ${extra}`;
}

/* «Danach 21:45 · Nachrichten am Abend», «Jetzt · Leben im Schnee» (liveTv.now, liveTv.next, format.separator). */
const SEP = ' · ';
const nowTitle = (c) => (c.now ? c.now[2] : '');
const nowTimes = (c) => (c.now ? `${c.now[0]} – ${c.now[1]}` : '');

/* A mark for what a variant adds that the concept does not have: yellow, dashed, only in the mockup. */
function mockvar(text) {
  return `<span class="mockvar">${esc(text)}</span>`;
}
