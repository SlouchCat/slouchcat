/* Invented data for the mockup: sources, the offer of each source (groups and channels), the
   viewer groups and the programme sources. Every name is invented; nothing is a real broadcaster
   or provider. Generated with a fixed seed, so every reload shows the same rows. */
'use strict';

function rng(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const CATS = [
  'Sport', 'Kino', 'Nachrichten', 'Doku', 'Kinder', 'Musik', 'Unterhaltung', 'Serien', 'Regional',
  'Fussball', 'Sport Extra', 'Kino Premiere', 'Tennis', 'Motorsport', 'Natur', 'Wissen', 'Reise',
  'Kochen', 'Krimi', 'Komödie', 'Familie', 'Event', 'Wetter', 'Klassik', 'Lokal', 'Shopping',
  'Religion', 'Spielfilm', 'UHD', 'Radio',
];
const BASES = {
  Sport: ['Sportblick', 'Sportfeld', 'Sport Arena', 'Sport Live', 'Rennbahn', 'Ring Kanal', 'Golf Grün'],
  Fussball: ['Fussball Live', 'Ballkanal', 'Tor TV', 'Stadion Eins'],
  'Sport Extra': ['Sport Extra', 'Arena Plus', 'Sport Live'],
  Tennis: ['Tennis Arena', 'Sandplatz TV'],
  Motorsport: ['Motor Kanal', 'Boxengasse', 'Rennbahn'],
  Kino: ['Kino 1', 'Kino 2', 'Kino 3', 'Klassik Kino', 'Filmpalast', 'Abendfilm'],
  'Kino Premiere': ['Kino Premiere', 'Filmpalast Plus'],
  Spielfilm: ['Abendfilm', 'Spielfilm Plus', 'Kino 3'],
  Nachrichten: ['Nachrichten Plus', 'Tagesecho', 'Tagesblick', 'Info Kanal'],
  Wetter: ['Wetter Jetzt', 'Wetterblick'],
  Doku: ['Erdkunde TV', 'Geschichte TV', 'Doku Plus'],
  Natur: ['Natur Kanal', 'Tierwelt', 'Seeblick TV'],
  Wissen: ['Wissen Plus', 'Labor TV'],
  Reise: ['Reise Kanal', 'Fernweh TV'],
  Kinder: ['Kinderland', 'Trickfilm', 'Spielwiese', 'Kleine Welt'],
  Familie: ['Familien TV', 'Sonntag TV'],
  Musik: ['Klangkiste', 'Hitkanal', 'Tanzfläche'],
  Klassik: ['Klassik TV', 'Konzertsaal'],
  Radio: ['Radio Bild Eins', 'Radio Bild Zwei'],
  Unterhaltung: ['Abenteuer TV', 'Show Kanal', 'Quiz Kanal', 'Abend Eins'],
  Komödie: ['Komödie TV', 'Lachkanal'],
  Serien: ['Serienwelt', 'Serien Plus', 'Folge Eins'],
  Krimi: ['Krimi Kanal', 'Fallakte TV'],
  Regional: ['Regional Nord', 'Regional Süd', 'Regional West', 'Bergkanal'],
  Lokal: ['Stadt TV', 'Seeblick TV', 'Talkanal'],
  Kochen: ['Koch Kanal', 'Pfanne TV'],
  Event: ['Event', 'Pay Event'],
  Shopping: ['Einkauf TV', 'Markt Kanal'],
  Religion: ['Stille TV'],
  UHD: ['UHD Eins', 'UHD Natur'],
};
const QUALITIES = [
  ['HD', 0.4], ['FHD', 0.2], ['SD', 0.12], ['4K', 0.06], ['HEVC', 0.05], ['', 0.17],
];
const QUALITY_ORDER = ['4K', 'FHD', 'HD', 'SD', 'HEVC', ''];

/* A source's offer: groups with sizes summing to `total`. */
function buildOffer(src, spec) {
  const r = rng(spec.seed);
  const groups = [];
  for (const [code, n] of spec.prefixes) {
    for (let i = 0; i < n; i += 1) {
      const cat = CATS[i % CATS.length];
      const round = Math.floor(i / CATS.length);
      const label = round > 0 ? `${cat} ${round + 1}` : cat;
      groups.push({ code, cat, name: spec.style(code, label) });
    }
  }
  for (let i = 0; i < spec.loose; i += 1) {
    const names = ['PPV Event', '24/7 Serien', '24/7 Kino', 'Sport Event', 'Live Event'];
    groups.push({ code: '', cat: 'Event', name: `${names[i % names.length]} ${Math.floor(i / names.length) + 1}` });
  }
  if (spec.alpine) {
    const at = groups.findIndex((g) => g.code === spec.alpine.code && g.cat === 'Sport');
    groups.splice(at + 1, 0, { code: spec.alpine.code, cat: 'Sport', name: spec.alpine.group, alpine: true });
  }
  // Sizes: a heavy tail, scaled to the total; the alpine group has its fixed channels.
  const raw = groups.map(() => 6 + Math.floor(Math.pow(r(), 2.6) * 220));
  const sum = raw.reduce((a, b) => a + b, 0);
  const sizes = raw.map((v) => Math.max(4, Math.round((v / sum) * spec.total)));
  const ai = groups.findIndex((g) => g.alpine);
  if (ai >= 0) sizes[ai] = spec.alpine.channels.length;
  let diff = spec.total - sizes.reduce((a, b) => a + b, 0);
  for (let i = 0; diff !== 0; i = (i + 1) % sizes.length) {
    if (i === ai) continue;
    if (diff > 0) { sizes[i] += 1; diff -= 1; } else if (sizes[i] > 5) { sizes[i] -= 1; diff += 1; }
  }
  const sgroups = [];
  const channels = [];
  groups.forEach((g, gi) => {
    const sg = {
      id: `${src.id}:${gi}`, src: src.id, idx: gi, name: g.name, prefix: g.code, follow: false,
      isNew: false, channels: [],
    };
    sgroups.push(sg);
    const bases = BASES[g.cat] ?? ['Kanal'];
    for (let k = 0; k < sizes[gi]; k += 1) {
      let name;
      let q;
      let tail = '';
      if (g.alpine) {
        [name, q, tail] = spec.alpine.channels[k];
      } else {
        const base = bases[k % bases.length];
        const n = Math.floor(k / bases.length) + 1;
        const x = r();
        let acc = 0;
        q = '';
        for (const [qq, p] of QUALITIES) { acc += p; if (x <= acc) { q = qq; break; } }
        const y = r();
        tail = y < 0.05 ? ' (backup)' : y < 0.08 ? ' +1' : y < 0.1 ? ' ALT' : '';
        name = n > 1 ? `${base} ${n}` : base;
        if (spec.caps) name = name.toUpperCase();
      }
      const full = `${spec.channelPrefix(g.code)}${name}${q ? ` ${q}` : ''}${tail}`;
      const ch = {
        id: channels.length + spec.idBase, src: src.id, sg: sg.id, name: full, own: '',
        prefix: g.code, quality: q, backup: tail !== '',
        srcLogo: g.alpine ? k !== 7 && k !== 9 : r() < 0.72,
        epgId: g.alpine ? `alpin${k + 1}.ch` : r() < 0.58 ? `${name.toLowerCase().replace(/[^a-z0-9]+/g, '')}.${(g.code || 'xx').toLowerCase()}` : '',
        alpine: !!g.alpine,
        taken: false, enabled: true, keepWarm: false, missing: false, unplayable: false,
        number: null, vgroups: [], logo: 'fehlt', guide: 'none', guideSrc: null, watched: '', isNew: false,
      };
      channels.push(ch);
      sg.channels.push(ch);
    }
  });
  return { sgroups, channels };
}

const ALPINE_NORD = [
  ['Sport Alpin 1', 'HD', ''], ['Sport Alpin 2', 'HD', ''], ['Sport Alpin 3', 'HD', ''],
  ['Sport Alpin 4', 'FHD', ''], ['Sport Alpin 5', 'FHD', ''], ['Sport Alpin 6', 'FHD', ''],
  ['Sport Alpin Ski', 'HD', ''], ['Sport Alpin Event 1', '', ''], ['Sport Alpin Event 2', '', ''],
  ['Sport Alpin 1', '4K', ''], ['Sport Alpin 1', 'HD', ' (backup)'],
];

const SPECS = {
  nord: {
    seed: 31, total: 24812, idBase: 10000, loose: 27, caps: false,
    prefixes: [['DE', 60], ['UK', 55], ['US', 45], ['FR', 40], ['IT', 35], ['ES', 32], ['TR', 30],
      ['AR', 30], ['PL', 28], ['NL', 25], ['PT', 20], ['SE', 18], ['AT', 14], ['CH', 11]],
    style: (code, label) => (code === 'UK' ? `UK | ${label}` : `${code}: ${label}`),
    channelPrefix: (code) => (code === '' ? '' : code === 'UK' ? 'UK | ' : `${code}: `),
    alpine: { code: 'CH', group: 'CH: Sport Alpin', channels: ALPINE_NORD },
  },
  sued: {
    seed: 77, total: 9806, idBase: 60000, loose: 12, caps: true,
    prefixes: [['DE', 40], ['UK', 30], ['FR', 26], ['IT', 24], ['ES', 22], ['TR', 20], ['AR', 18],
      ['NL', 16], ['PL', 14], ['PT', 12], ['AT', 10], ['CH', 18]],
    style: (code, label) => `${code}| ${label.toUpperCase()}`,
    channelPrefix: (code) => (code === '' ? '' : `${code}| `),
    alpine: {
      code: 'CH', group: 'CH| SPORT ALPIN',
      channels: ALPINE_NORD.map(([n, q, t]) => [n.toUpperCase(), q, t]),
    },
  },
};

/* The states of a mapping as the product names them (concept 13.3, item 5). */
function guideOf(x) {
  return x < 0.62 ? 'id' : x < 0.78 ? 'name' : x < 0.88 ? 'manual' : x < 0.93 ? 'stale' : 'suggest';
}

/* Kabel Haus: a small M3U list (multicast in the home network), already tidy. */
function buildKabel(src) {
  const groups = ['Schweiz', 'Deutschland', 'Österreich', 'Frankreich', 'Italien', 'Sport', 'Kinder',
    'Doku', 'Musik', 'Regional', 'Nachrichten', 'Unterhaltung'];
  const sizes = [28, 26, 14, 16, 14, 18, 12, 14, 10, 16, 10, 8];
  const cat = { Schweiz: 'Regional', Deutschland: 'Unterhaltung', Österreich: 'Regional', Frankreich: 'Kino',
    Italien: 'Kino', Sport: 'Sport', Kinder: 'Kinder', Doku: 'Doku', Musik: 'Musik', Regional: 'Lokal',
    Nachrichten: 'Nachrichten', Unterhaltung: 'Unterhaltung' };
  const r = rng(5);
  const sgroups = [];
  const channels = [];
  groups.forEach((g, gi) => {
    const sg = { id: `${src.id}:${gi}`, src: src.id, idx: gi, name: g, prefix: '', follow: true, isNew: false, channels: [] };
    sgroups.push(sg);
    const bases = BASES[cat[g]];
    for (let k = 0; k < sizes[gi]; k += 1) {
      const base = bases[k % bases.length];
      const n = Math.floor(k / bases.length) + 1;
      const q = r() < 0.6 ? 'HD' : '';
      const name = `${base}${n > 1 ? ` ${n}` : ''} ${g === 'Schweiz' ? 'CH' : ''}${q ? ` ${q}` : ''}`.replace(/\s+/g, ' ').trim();
      const ch = {
        id: 1000 + channels.length, src: src.id, sg: sg.id, name, own: '', prefix: '', quality: q, backup: false,
        srcLogo: true, epgId: `k${channels.length}`, alpine: false, taken: true, enabled: true, keepWarm: false,
        missing: false, unplayable: false, number: channels.length + 1, vgroups: [], logo: 'da',
        guide: guideOf(r()), guideSrc: 'pk', watched: '', isNew: false,
      };
      channels.push(ch);
      sg.channels.push(ch);
    }
  });
  return { sgroups, channels };
}

/* ---------- the whole state ---------- */

function freshState(stand) {
  const S = {
    stand,
    sources: [
      { id: 'nord', name: 'Anbieter Nord', kind: 'xtream', user: 'haushalt', slots: 2, state: 'ok', lastSync: 'heute, 06:12',
        expires: '30.06.2027', newGroups: 3 },
      { id: 'kabel', name: 'Kabel Haus', kind: 'list', origin: 'Datei kabel-haus.m3u', slots: 4, state: 'ok', lastSync: 'heute, 06:00', newGroups: 0 },
      { id: 'strom', name: 'Stadt TV Live', kind: 'stream', origin: 'Multicast im Heimnetz', slots: 1, state: 'ok', lastSync: '–', newGroups: 0 },
    ],
    offers: {},
    channels: [],
    vgroups: [],
    guideSources: [
      { id: 'pn', name: 'Programm Nord', origin: 'Aus «Anbieter Nord»', channels: 18412, programmes: 0, state: 'ok', last: 'heute, 06:20', pct: 0, error: '' },
      { id: 'pk', name: 'Programm Kabel', origin: 'Adresse (XMLTV)', channels: 196, programmes: 9104, state: 'ok', last: 'heute, 06:05', pct: 0, error: '' },
      { id: 'ps', name: 'Sport-Programm', origin: 'Adresse (XMLTV)', channels: 64, programmes: 0, state: 'never', last: '', pct: 0, error: '' },
      { id: 'pa', name: 'Programm Ausland', origin: 'Adresse (XMLTV)', channels: 2310, programmes: 0, state: 'failed', last: '', pct: 0, error: 'Zeitüberschreitung beim Laden (gestern, 18:00)' },
    ],
    prep: null,
    nextGroupId: 1,
  };
  const nord = buildOffer(S.sources[0], SPECS.nord);
  // Three groups are new since the last look (the last sync brought them).
  const ng = nord.sgroups.filter((g) => /Wintersport|Eishockey/.test(g.name));
  ['DE: Wintersport', 'CH: Eishockey', 'UK | Event Extra'].forEach((n, i) => {
    const g = nord.sgroups[nord.sgroups.length - 1 - i];
    g.name = n; g.isNew = true; g.prefix = n.slice(0, 2);
    g.channels.forEach((c) => { c.isNew = true; });
  });
  void ng;
  const kabel = buildKabel(S.sources[1]);
  const strom = { sgroups: [{ id: 'strom:0', src: 'strom', idx: 0, name: '–', prefix: '', follow: true, isNew: false, channels: [] }], channels: [] };
  const sc = { id: 900, src: 'strom', sg: 'strom:0', name: 'Stadt TV Live', own: '', prefix: '', quality: '', backup: false,
    srcLogo: true, epgId: 'stadt', alpine: false, taken: true, enabled: true, keepWarm: false, missing: false, unplayable: false,
    number: 199, vgroups: [], logo: 'da', guide: 'manual', guideSrc: 'pk', watched: '', isNew: false };
  strom.channels.push(sc);
  strom.sgroups[0].channels.push(sc);
  S.offers = { nord, kabel, strom };
  S.channels = [...kabel.channels, sc, ...nord.channels];
  S.byId = new Map(S.channels.map((c) => [c.id, c]));

  const vg = (name, origin, hidden = false) => {
    const g = { id: S.nextGroupId++, name, origin, hidden };
    S.vgroups.push(g);
    return g;
  };
  // Kabel Haus: its groups became viewer groups (12, tidy).
  for (const sg of kabel.sgroups) {
    const g = vg(sg.name, 'kabel');
    g.fromSg = sg.id;
    for (const c of sg.channels) c.vgroups.push(g.id);
  }
  const fam = vg('Familie', null);
  kabel.channels.filter((c) => /Kinderland|Familien|Natur/.test(c.name)).slice(0, 6).forEach((c) => c.vgroups.push(fam.id));
  kabel.channels.filter((c) => /Sportblick|Sportfeld|Arena/.test(c.name)).slice(0, 3).forEach((c) => { c.keepWarm = true; });
  kabel.channels[4].watched = 'Lena (Wohnzimmer)';
  kabel.channels[30].watched = 'Noah (Handy)';

  const r = rng(99);
  if (stand === 'heute') {
    // What the owner has today: every channel came in switched on, every group became a group.
    nord.channels.forEach((c, i) => {
      c.taken = true;
      c.number = 1000 + i;
      c.logo = c.srcLogo ? (i < 9912 ? 'da' : 'kommt') : 'fehlt';
      const x = r();
      c.guide = c.epgId ? (x < 0.5 ? 'id' : x < 0.6 ? 'name' : x < 0.63 ? 'stale' : 'suggest') : 'none';
      c.guideSrc = c.guide === 'none' ? null : 'pn';
      if (c.alpine) { c.guide = 'none'; c.guideSrc = null; }
    });
    for (const sg of nord.sgroups) {
      if (sg.isNew) continue;
      sg.follow = true;
      const g = vg(sg.name, 'nord', /^(TR|AR|PL): (Shopping|Religion|Radio)/.test(sg.name));
      g.fromSg = sg.id;
      for (const c of sg.channels) c.vgroups.push(g.id);
    }
    for (const sg of nord.sgroups.filter((g) => g.isNew)) for (const c of sg.channels) { c.taken = false; c.number = null; }
    nord.channels.filter((_, i) => i % 991 === 17).forEach((c, k) => { c.missing = true; c.missingDays = 3 + (k % 9); });
    nord.channels.filter((_, i) => i % 1777 === 40).forEach((c) => { c.unplayable = true; });
    nord.channels[812].watched = 'Lena (Wohnzimmer)';
    S.guideSources[0].programmes = 61208;
    S.prep = { kind: 'legacy', logosDone: 9912, logosTotal: nord.channels.filter((c) => c.srcLogo).length, guide: { id: 'pn', state: 'wait' } };
  } else {
    tidyNord(S, vg);
  }
  // The last scheduled sync of Anbieter Nord: its result stands on the source until dismissed.
  // Parts that are zero are left out.
  const newGroups = nord.sgroups.filter((g) => g.isNew);
  const inNewGroups = newGroups.reduce((n, g) => n + g.channels.length, 0);
  const newOld = nord.channels.filter((c) => c.isNew && !sgOf(S, c).isNew);
  const inChosen = newOld.filter((c) => sgOf(S, c).follow).length;
  const inPartly = newOld.filter((c) => !sgOf(S, c).follow && sgOf(S, c).channels.some((x) => x.taken)).length;
  const inOther = newOld.length - inChosen - inPartly;
  const miss = nord.channels.filter((c) => c.missing).length;
  S.sources[0].sync = {
    when: 'heute, 03:00', auto: true, tone: 'info',
    parts: [
      newGroups.length && `${pl(newGroups.length, 'neue Gruppe', 'neue Gruppen')} mit ${pl(inNewGroups, 'Sender', 'Sendern')}, nur in der Senderliste`,
      inChosen && `${pl(inChosen, 'neuer Sender', 'neue Sender')} in gewählten Gruppen, im Angebot und eingeschaltet`,
      inPartly && `${pl(inPartly, 'neuer Sender', 'neue Sender')} in teils markierten Gruppen, nur in der Senderliste`,
      inOther && `${pl(inOther, 'neuer Sender', 'neue Sender')} in Gruppen ohne Markierung, nur in der Senderliste`,
      miss && `${pl(miss, 'Sender fehlt', 'Sender fehlen')} in der Quelle und ${miss === 1 ? 'wird' : 'werden'} nach 14 Tagen entfernt`,
    ].filter(Boolean),
  };
  S.alerts = [];
  return S;
}
const sgOf = (S, c) => S.offers[c.src].sgroups[Number(c.sg.split(':')[1])];

/* «Mit Angebot»: from Anbieter Nord only «CH: Sport Alpin» (whole group, follows) and three single channels. */
function tidyNord(S, vg) {
  const nord = S.offers.nord;
  const alp = nord.sgroups.find((g) => g.name === 'CH: Sport Alpin');
  alp.follow = true;
  const ga = vg('Sport Alpin', 'nord');
  ga.fromSg = alp.id;
  const aus = vg('Ausland', null);
  let n = 201;
  const guides = ['id', 'id', 'id', 'name', 'id', 'id', 'suggest', 'id', 'none', 'stale', 'suggest'];
  alp.channels.forEach((c, i) => {
    c.taken = true; c.number = n++; c.vgroups.push(ga.id); c.logo = c.srcLogo ? 'da' : 'fehlt';
    c.guide = guides[i]; c.guideSrc = c.guide === 'none' ? null : 'ps';
  });
  const singles = ['DE: Kino 3 HD', 'UK | Regional Nord HD', 'FR: Erdkunde TV FHD'];
  for (const s of singles) {
    const c = nord.channels.find((x) => x.name === s) ?? nord.channels.find((x) => x.name.startsWith(s.replace(/ (HD|FHD)$/, '')));
    if (!c) continue;
    c.taken = true; c.number = n++; c.vgroups.push(aus.id); c.logo = c.srcLogo ? 'da' : 'fehlt';
    c.guide = c.epgId ? 'id' : 'none'; c.guideSrc = c.epgId ? 'pn' : null;
  }
  const kino = nord.channels.find((x) => x.name.startsWith('DE: Kino 3'));
  if (kino) sgOf(S, kino).channels.filter((x) => !x.taken).slice(-2).forEach((x) => { x.isNew = true; });
  S.guideSources[0].programmes = 412;
  S.guideSources[2].state = 'ok';
  S.guideSources[2].last = 'heute, 06:22';
  S.guideSources[2].programmes = 1880;
  S.sources[0].newGroups = 3;
}

/* Anbieter Süd: the source the owner adds in «Erste Wahl». Built on demand. */
function addSued(S) {
  const src = { id: 'sued', name: 'Anbieter Süd', kind: 'xtream', user: 'familie', slots: 1, state: 'ok', lastSync: 'gerade eben',
    expires: '15.03.2027', newGroups: 0, fresh: true };
  S.sources.push(src);
  const offer = buildOffer(src, SPECS.sued);
  S.offers.sued = offer;
  for (const c of offer.channels) { S.channels.push(c); S.byId.set(c.id, c); }
  S.guideSources.push({ id: 'pd', name: 'Programm Süd', origin: 'Aus «Anbieter Süd»', channels: 7120, programmes: 0, state: 'never', last: '', pct: 0, error: '' });
  return src;
}

/* Kabel Gast: a small, tidy M3U list (38 channels in 4 groups). Added in «Neue Quelle: klein». */
function addSmall(S) {
  const src = { id: 'gast', name: 'Kabel Gast', kind: 'list', origin: 'Adresse kabel-gast.example/liste.m3u', slots: 2, state: 'ok', lastSync: 'gerade eben', newGroups: 0, fresh: true };
  S.sources.push(src);
  const groups = [['Schweiz', 12, 'Regional'], ['Sport', 9, 'Sport'], ['Kinder', 7, 'Kinder'], ['Nachrichten', 10, 'Nachrichten']];
  const sgroups = [];
  const channels = [];
  groups.forEach(([g, n, cat], gi) => {
    const sg = { id: `gast:${gi}`, src: 'gast', idx: gi, name: g, prefix: '', follow: false, isNew: false, channels: [] };
    sgroups.push(sg);
    const bases = BASES[cat];
    for (let k = 0; k < n; k += 1) {
      const base = bases[k % bases.length];
      const m = Math.floor(k / bases.length) + 1;
      const ch = { id: 3000 + channels.length, src: 'gast', sg: sg.id, name: `${base}${m > 1 ? ` ${m}` : ''} HD`, own: '', prefix: '', quality: 'HD', backup: false,
        srcLogo: true, epgId: `g${channels.length}`, alpine: false, taken: false, enabled: true, keepWarm: false, missing: false, unplayable: false,
        number: null, vgroups: [], logo: 'fehlt', guide: 'none', guideSrc: null, watched: '', isNew: false };
      channels.push(ch);
      sg.channels.push(ch);
    }
  });
  S.offers.gast = { sgroups, channels };
  for (const c of channels) { S.channels.push(c); S.byId.set(c.id, c); }
  return src;
}
