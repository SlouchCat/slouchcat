/* The mockup's data model: channels of both example sources, themes of a list, programme matching. */
'use strict';
const nf = (n) => new Intl.NumberFormat('de-CH').format(n);
const pl = (n, one, other) => `${nf(n)} ${n === 1 ? one : other}`;
const kan = (n) => pl(n, 'Kanal', 'Kanäle');
const kanD = (n) => (n === 1 ? '1 Kanal' : `${nf(n)} Kanälen`);
const LANG = { de: 'Deutsch', fr: 'Französisch', it: 'Italienisch', en: 'Englisch', es: 'Spanisch', pt: 'Portugiesisch', nl: 'Niederländisch', ro: 'Rumänisch', pl: 'Polnisch', hu: 'Ungarisch', ba: 'Bosnisch', me: 'Montenegrinisch', gr: 'Griechisch', al: 'Albanisch', tr: 'Türkisch', ar: 'Arabisch', qa: 'Al Jazeera' };
const EPG = window.INIT7.epg;
const EPG_ENDS = '29.12.';

const MC = window.INIT7.ch.map(([n, g, l, a, e], i) => ({ id: `m${i}`, n, g: LANG[g] ?? g, lang: g, logo: `img/logo/${l}`, addr: a, epg: e, v: [] }));
const XT = [];
for (const [g, list] of window.XTREAM?.g ?? []) {
  list.forEach(([n, v, l]) => XT.push({ id: `x${XT.length}`, n, g, logo: l ? `img/xt/${l}.webp` : '', v }));
}
const BYID = new Map([...MC, ...XT].map((c) => [c.id, c]));
const C = (id) => BYID.get(id);
const pool = () => (S.kind === 'xt' ? XT : MC);

/* What a list is about: by its name. Regexes over the name (multicast) and the provider's group (Xtream). */
const THEMES = [
  { key: 'Deutsch', mc: (c) => c.lang === 'de', xt: /GERMANY (GENERAL|ENTERT)|SWITZERLAND (GENERAL|ENTERT)|^EU \| AUSTRIA$/ },
  { key: 'Sport', mc: (c) => /sport|tennis|arryadia/i.test(c.n), xt: /GERMANY (SPORTS|SKY SPORT|EUROSPORT|DAZN)|SWITZERLAND (MYSPORTS|BLUE SPORTS|SKY)|AUSTRIA SPORTS/ },
  { key: 'Kinder', mc: (c) => /kika|disney|toggo|super rtl|gulli|boing|cartoon|^k2$|frisbee|super!|yoyo|gulp|cbbc|cbeebies|cocuk|family/i.test(c.n), xt: /GERMANY KIDS/ },
  { key: 'News', mc: (c) => /news|n-tv|welt|tagesschau|cnn|cnbc|bloomberg|24|phoenix|srf info|jazeera|bfm|haber/i.test(c.n) && !/zdf|n24 doku/i.test(c.n), xt: /GERMANY NEWS/ },
  { key: 'Doku', mc: (c) => /doku|zdfinfo|focus|storia|dmax|alpha/i.test(c.n), xt: /GERMANY DOCUM/ },
  { key: 'Musik', mc: (c) => /deluxe|mtv|deejay|radioitalia|102\.5/i.test(c.n), xt: /GERMANY MUSIC/ },
  { key: 'Film', mc: (c) => /movie|film|iris|warner/i.test(c.n), xt: /GERMANY CINEMA/ },
  { key: 'Französisch', mc: (c) => c.lang === 'fr', xt: /^EU \| (FRANCE GENERAL|FRANCE$|SWITZERLAND FR)/ },
  { key: 'Italienisch', mc: (c) => c.lang === 'it', xt: /^EU \| (ITALY GENERAL|ITALY$)/ },
  { key: 'Englisch', mc: (c) => c.lang === 'en', xt: /^EU \| (UK GENERAL|UK$|UK ENTERT)/ },
];
const ALIAS = { german: 'Deutsch', deutschland: 'Deutsch', schweiz: 'Deutsch', sports: 'Sport', kids: 'Kinder', nachrichten: 'News', dokus: 'Doku', filme: 'Film', kino: 'Film', music: 'Musik', english: 'Englisch', italiano: 'Italienisch', 'français': 'Französisch' };
function themeOf(name) {
  const k = name.trim().toLowerCase();
  return THEMES.find((t) => t.key.toLowerCase() === (ALIAS[k] ?? k).toLowerCase());
}
const fitCache = new Map();
function fitting(name) {
  const key = `${S.kind}|${name.toLowerCase()}`;
  if (!fitCache.has(key)) {
    const t = themeOf(name);
    let hit = [];
    if (t) hit = pool().filter((c) => (S.kind === 'xt' ? t.xt.test(c.g) : t.mc(c)));
    else if (name.trim().length > 1) hit = pool().filter((c) => c.n.toLowerCase().includes(name.trim().toLowerCase()));
    fitCache.set(key, hit);
  }
  return fitCache.get(key);
}

/* ---------- programme matching: same name = sure, similar name = please check, else none ---------- */
const plain = (s) => s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/\[.*?\]/g, '').replace(/\bhd\b/g, '')
  .replace(/pro ?7/g, 'prosieben').replace(/rtlii zwei|rtl ?2\b/g, 'rtlzwei').replace(/kabel 1/g, 'kabel eins').replace(/\+/g, 'plus').replace(/[^a-z0-9]/g, '');
const grams = (s) => { const o = new Set(); for (let i = 0; i < s.length - 1; i++) o.add(s.slice(i, i + 2)); return o; };
const digits = (s) => (s.match(/\d+/g) ?? []).map(Number).join();
const core = (s) => plain(s).replace(/fernsehen/g, '').replace(/(schweiz|tv)$/, '');
const LANGOF = new Map(MC.filter((c) => c.epg).map((c) => [c.epg, c.lang]));
const EP = Object.entries(EPG).map(([id, e]) => ({ id, ...e, k: plain(e.n), kc: core(e.n), gr: grams(core(e.n)) }));
const EK = new Map(EP.map((e) => [e.k, e.id]));
/* Same core name (without «Schweiz», «TV») first, then shared letter pairs; another number or another language counts against it. */
function similar(c, count = 5) {
  const k = core(c.n); const g = grams(k); const de = c.lang === 'de' || /GERMAN|SWITZ|AUSTRIA/.test(c.g);
  return EP.map((e) => {
    let same = 0; g.forEach((x) => { if (e.gr.has(x)) same += 1; });
    let score = k === e.kc ? 1.2 : (2 * same) / (g.size + e.gr.size || 1);
    if (k !== e.kc && k.length > 2 && e.kc.startsWith(k)) score += 0.2;
    if (digits(c.n) !== digits(e.n)) score -= 0.4;
    if (de && LANGOF.get(e.id) !== 'de') score -= 0.35;
    return { id: e.id, score };
  }).sort((a, b) => b.score - a.score).slice(0, count);
}
function matchOne(c) {
  if (c.epg) return { e: c.epg, st: 'ok' };
  const exact = EK.get(plain(c.n));
  if (exact && (S.kind === 'mc' || LANGOF.get(exact) === 'de' || !/GERMAN|SWITZ|AUSTRIA/.test(c.g))) return { e: exact, st: S.kind === 'mc' ? 'check' : 'ok' };
  const [best] = similar(c, 1);
  return best.score >= 0.85 ? { e: best.id, st: 'check' } : { e: '', st: 'none' };
}

/* ---------- state ---------- */
let S;
function fresh(keep = {}) {
  return {
    companion: 'off', signal: 'good', ...keep,
    step: 1, reached: 1, saved: false, draft: false,
    addr: '', file: '', user: '', pass: '', name: '', nameTouched: false, probe: 'idle', kind: null, iface: 'eth0',
    lists: [], active: null, view: 'add', q: '', only: 'fit', group: '', shown: 120, renaming: false, naming: false,
    epgSrc: 'tv7', epgUrl: '', epgState: 'idle', map: {}, mq: '',
    weak: [], other: null, run: null, open: {}, tv: null, dialog: null,
  };
}
const active = () => S.lists.find((l) => l.id === S.active);
const chosen = () => [...new Set(S.lists.flatMap((l) => l.ch))];
let seq = 1;
function addList(name, ch = []) {
  const l = { id: `l${seq++}`, name: name.trim(), ch };
  S.lists.push(l);
  focusList(l.id);
  return l;
}
function focusList(id) {
  S.active = id; S.view = 'add'; S.q = ''; S.group = ''; S.shown = 120; S.renaming = false;
  S.only = active() && fitting(active().name).length ? 'fit' : 'all';
}
function matchAll() {
  for (const id of chosen()) if (!S.map[id]) S.map[id] = matchOne(C(id));
}
/* The programme that counts: only what is certain or confirmed. */
const epgOf = (id) => (S.epgSrc !== 'none' && S.map[id]?.st === 'ok' ? S.map[id].e : '');
/* Another programme source: forget what was matched by itself, keep what was chosen by hand. */
function forgetMatches() { for (const id of Object.keys(S.map)) if (!S.map[id].hand) delete S.map[id]; S.epgState = 'idle'; }
const WORDS = { deutschland: 'german', deutsch: 'german', schweiz: 'switz', 'österreich': 'austria', kinder: 'kids', frankreich: 'france', italien: 'italy', film: 'cinema', filme: 'cinema', doku: 'docum', musik: 'music' };
const wordsOf = (q) => q.split(/\s+/).map((w) => [w, WORDS[w]].filter(Boolean));
const has = (text, words) => words.every((alts) => alts.some((w) => text.includes(w)));
function nets() {
  const m = new Map();
  for (const id of chosen()) {
    const a = /@?(\d+\.\d+\.\d+)\.\d+:(\d+)/.exec(C(id).addr ?? '');
    if (a) { const k = `${a[1]}.0/24 · Port ${a[2]}`; m.set(k, (m.get(k) ?? 0) + 1); }
  }
  return [...m];
}
const SAMPLE = {
  mc: 'https://api.init7.net/tvchannels.m3u', xt: 'http://anbieter.example:8080', web: 'https://www.init7.net/de/tv/',
};
/* What the address turns out to be. The mockup knows its examples; anything else goes by its form. */
function detect(a) {
  if (/init7\.net\/tvchannels/.test(a)) return 'mc';
  if (/anbieter\.example/.test(a)) return 'login';
  if (/^https?:\/\/\S+\.\S+/.test(a)) return 'web';
  return a.trim().length > 6 ? 'bad' : 'idle';
}
