/* Concept 35: «Server teilen», scanning on «Serveradresse». Extends the pages of mockup 27: a route
   registered here comes first, the original page is drawn and completed. */
'use strict';
(() => {
  const U = (ui.su = ui.su || {});
  const X = { pub: true, pick: 'public', v: 'ok' };
  const original = p => ROUTES.find(r => r.pattern === p).fn;
  const first = (p, fn) => { route(p, fn); ROUTES.unshift(ROUTES.pop()); };
  const more = original('/more');
  const setup = original('/setup');

  first('/more', (p, q) => {
    const v = more(p, q);
    const row = li('share', 'Server teilen', 'QR-Code für ein anderes Handy', null, 'href="#/share" data-fid="sh-more"');
    const at = v.html.indexOf('<div class="li su-static"');
    return { ...v, html: v.html.slice(0, at) + row + v.html.slice(at) };
  });

  const chips = (list, cur, act) => list.map(([k, l]) => `<button type="button" class="chip" data-act="${act}" data-v="${k}" data-fid="${act}-${k}" aria-pressed="${cur === k}">${cur === k ? icon('check', 16) : ''}${esc(l)}</button>`).join('');
  const box = (list, cur, act) => `<div class="su-var"><span>Varianten (nur im Mockup)</span><div class="su-var-chips">${chips(list, cur, act)}</div></div>`;

  route('/share', () => {
    const key = X.pub ? X.pick : 'local';
    const c = CODES[key];
    const local = key === 'local';
    const hint = !X.pub
      ? 'Das ist die Adresse, über die du gerade verbunden bist. Unterwegs funktioniert sie nur, wenn der Server dort erreichbar ist.'
      : local ? 'Dieser Code gilt nur in diesem Netz. Für unterwegs trägt das andere Handy später die Adresse für überall ein und meldet sich neu an.' : '';
    const steps = ['Slouchcat-App auf dem anderen Handy öffnen.', '«QR-Code scannen» antippen und diesen Code scannen.', 'Mit dem eigenen Konto anmelden.'];
    return { nav: 'more', html: `${bar('Server teilen')}
      <div class="su-page su-form-w">
        ${X.pub ? `<div class="sh-pick" role="group" aria-label="Wo gilt der Code?">${chips([['public', 'Überall'], ['local', 'Nur hier im Netz']], X.pick, 'shPick')}</div>` : ''}
        <div class="sh-code">${qrSvg(key, 'sh-qr')}</div>
        <p class="sh-srv"><b>${esc(c.address.replace(/^https?:\/\//, ''))}</b><small>${esc(c.address)}</small></p>
        ${hint ? `<div class="note" role="note">${icon('globe', 20)}<span>${hint}</span></div>` : ''}
        ${local ? `<div class="note warn" role="note">${icon('alert', 20)}<span><b>Unverschlüsselte Verbindung.</b> In fremden Netzen kann jemand das Passwort mitlesen.</span></div>` : ''}
        <button type="button" class="btn secondary sh-copy" data-act="toast" data-msg="Adresse kopiert" data-fid="sh-copy">${icon('link', 20)} Adresse kopieren</button>
        <ol class="su-steps">${steps.map((t, k) => `<li><span class="su-n">${k + 1}</span><span>${t}</span></li>`).join('')}</ol>
        <p class="hint su-center sh-hint">Der Code enthält nur die Adresse des Servers, kein Passwort.</p>
        ${box([['yes', 'Öffentliche Adresse gesetzt'], ['no', 'Nicht gesetzt']], X.pub ? 'yes' : 'no', 'shPub')}
      </div>` };
  });
  ACT.shPick = d => { X.pick = d.v; render(); };
  ACT.shPub = d => { X.pub = d.v === 'yes'; render(); };

  const MSG = {
    off: 'Der Server antwortet nicht. Bist du im richtigen WLAN, oder ist die Adresse nur zu Hause erreichbar?',
    key: 'Unter dieser Adresse antwortet ein anderer Server. Lass dir den Code neu zeigen.',
    ver: 'Dieser Code braucht eine neuere App.',
    tv: 'Das ist der Code eines Fernsehers. Richte zuerst dieses Handy ein, danach verbindest du den Fernseher unter «Mehr».',
    no: 'Das ist kein Code von Slouchcat.',
  };
  const VARIANTS = [['ok', 'Klappt'], ['off', 'Keine Antwort'], ['key', 'Anderer Server'], ['ver', 'Neuere Fassung'], ['tv', 'Code eines Fernsehers'], ['no', 'Fremder Code']];

  first('/setup', (p, q) => {
    const v = setup(p, q);
    if (U.found) return v;
    const err = X.err ? `<div class="note warn sh-err" role="alert">${icon('alert', 20)}<span>${esc(MSG[X.err])}</span></div>` : '';
    const scan = `${err}<button type="button" class="btn primary block" data-act="shScan" data-fid="sh-scan"${U.busy ? ' disabled' : ''}>${icon('qr', 20)} QR-Code scannen</button>
      <p class="hint su-center su-mt8">Den Code zeigt dir ein Handy mit Slouchcat unter «Mehr», «Server teilen».</p>
      <div class="sh-or">oder Adresse eintippen</div>`;
    const html = v.html.replace('<label class="field">', scan + '<label class="field">').replace('<button type="submit" class="btn primary block"', '<button type="submit" class="btn secondary block"');
    return { ...v, html };
  });
  ACT.shScan = () => { X.err = null; go('#/setup/scan'); };

  route('/setup/scan', () => ({ full: true, html: `<div class="su-cam">
      <div class="su-scene" aria-hidden="true"><div class="su-room"></div><div class="sh-dev"><b>Server teilen</b>${qrSvg('public', 'sh-dq')}medien.example.org</div></div>
      <div class="su-vf" aria-hidden="true"><i></i><i></i><i></i><i></i><span class="su-line"></span></div>
      <header class="su-camtop"><button type="button" class="ib" data-act="go" data-to="#/setup" data-fid="sh-x" aria-label="Scanner schliessen">${icon('close')}</button><h1>QR-Code scannen</h1></header>
      <div class="su-cambot"><p>Richte die Kamera auf den Server-Code.</p>
        <button type="button" class="btn primary" data-act="shRead" data-fid="sh-read">${icon('qr', 20)} Code erkannt</button>
        ${box(VARIANTS, X.v, 'shVar')}</div></div>` }));
  ACT.shVar = d => { X.v = d.v; render(); };
  ACT.shRead = () => {
    const bad = X.v !== 'ok';
    const asks = !bad || X.v === 'off' || X.v === 'key';
    X.err = null; U.found = null; U.addrErr = '';
    if (asks) { U.addr = CODES.public.address; U.busy = true; }
    go('#/setup');
    const done = () => { U.busy = false; if (bad) X.err = X.v; else U.found = { addr: U.addr, secure: true }; render(); const f = document.querySelector(bad ? '[data-fid="sh-scan"]' : '[data-fid="su-next"]'); if (f) f.focus(); };
    setTimeout(done, asks ? 800 : 60);
  };

  const keep = PAGES.filter(p => ['#/setup', '#/setup/login', '#/more', '#/tv'].includes(p[0]));
  PAGES.length = 0;
  PAGES.push(['#/share', 'Server teilen (Betreiber)'], ['#/setup/scan', 'Einrichten: Scanner (User)'], ...keep);
})();
