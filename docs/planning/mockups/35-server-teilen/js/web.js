/* Web pages of concept 35: «Zugang erstellt» on a computer and a phone, «Konten» with its two dialogs. */
'use strict';
(() => {
  const $ = s => document.querySelector(s);
  const TABS = [['welcome', 'Zugang erstellt (PC)'], ['phone', 'Zugang erstellt (Handy)'], ['accounts', 'Verwaltung: Konten']];
  let pick = 'public';
  const key = () => ($('#pub').checked ? pick : 'local');
  const address = () => CODES[key()].address;
  const linkBase = () => CODES[$('#pub').checked ? 'public' : 'local'].address;
  const choice = () => ($('#pub').checked ? `<div class="seg" role="group" aria-label="Wo gilt der Code?">${[['public', 'Überall'], ['local', 'Nur hier im Netz']].map(([k, l]) => `<button type="button" class="btn" data-pick="${k}" aria-pressed="${pick === k}">${l}</button>`).join('')}</div>${pick === 'local' ? '<p class="note">Dieser Code gilt nur in diesem Netz. Für unterwegs trägt das andere Handy später die Adresse für überall ein und meldet sich neu an.</p>' : ''}` : '');
  const field = (label, value) => `<div class="addr"><input readonly aria-label="${label}" value="${value}"><button type="button" class="btn" data-copy="${label}">Kopieren</button></div>`;
  const hint = admin => ($('#pub').checked ? '' : `<p class="note">Das ist die Adresse, über die du gerade verbunden bist. Unterwegs funktioniert sie nur, wenn der Server dort erreichbar ist.${admin ? ' <a href="#accounts" data-msg="Führt zu Verwaltung › Integrationen">Öffentliche Adresse eintragen</a>' : ''}</p>`);
  const steps = scan => `<ol class="steps"><li>Slouchcat-App auf dem Handy öffnen. Die App bekommst du von der Person, die dich eingeladen hat.</li><li>${scan ? '«QR-Code scannen» antippen und diesen Code scannen.' : 'Die Adresse des Servers eintragen.'}</li><li>Mit deiner E-Mail und deinem Passwort anmelden.</li></ol>`;
  const code = (admin, text, quiet) => `<div class="code">${qrSvg(key())}<div class="stack">${text}${choice()}${field('Adresse des Servers', address())}${quiet ? '' : hint(admin)}<p class="small muted">Der Code enthält nur die Adresse des Servers, kein Passwort.</p></div></div>`;
  const ios = '<p class="small muted">Die App gibt es für Android. Auf dem iPhone benutzt du Slouchcat im Browser.</p>';
  const head = '<p class="logo">Slouch<i>cat</i></p><div class="stack"><h1>Dein Zugang ist erstellt</h1><p class="muted">Du kannst gleich hier schauen oder zuerst die App auf deinem Handy einrichten.</p></div>';
  const go = '<div><a class="btn primary" href="#welcome" data-msg="Führt zur Startseite">Weiter zu Slouchcat</a></div>';

  const VIEWS = {
    welcome: () => `<div class="wrap">${head}<section class="panel stack"><h2>App auf dem Handy einrichten</h2>${code(false, steps(true))}${ios}</section>${go}</div>`,
    phone: () => `<div class="phone"><div class="wrap">${head}${go}<section class="panel stack"><h2>App einrichten</h2>${steps(false)}${field('Adresse des Servers', address())}${hint(false)}<details><summary>QR-Code trotzdem zeigen</summary><div>${qrSvg(key())}</div></details>${ios}</section></div></div>`,
    accounts: () => `<div class="wrap"><div class="row"><h1>Konten</h1><button type="button" class="btn" data-open="code">Server-Code zeigen</button><button type="button" class="btn primary" data-open="invite">Konto einladen</button></div>
      <section class="panel"><table><thead><tr><th>Konto</th><th>Rolle</th><th>Profile</th></tr></thead><tbody><tr><td>marco@example.org</td><td>Eigentümer</td><td>3</td></tr><tr><td>lea@example.org</td><td>Benutzer</td><td>1</td></tr></tbody></table></section><dialog aria-labelledby="dh"></dialog></div>`,
  };
  const close = '<div class="row"><button type="button" class="btn" data-close>Schliessen</button></div>';
  const DIALOGS = {
    code: () => `<div class="stack"><h2 id="dh">Server-Code für die Handy-App</h2>${code(true, '<p>Wer schon einen Zugang hat, scannt diesen Code in der Slouchcat-App. Der Server ist dann eingetragen.</p>')}${close}</div>`,
    invite: () => `<div class="stack"><h2 id="dh">Einladung erstellt</h2><p class="note">Der Link wird nur dieses eine Mal gezeigt. Er gilt 7 Tage.</p>${field('Einladungslink', linkBase() + '/invite/Beispiel-Token')}${hint(true)}
      <details><summary>Server-Code für die Handy-App</summary><div>${code(true, '<p>Der Code ersetzt den Einladungslink nicht. Zuerst öffnet die Person den Link und erstellt ihren Zugang.</p>', true)}</div></details>${close}</div>`,
  };
  let timer;
  const say = t => { $('#live').textContent = t; clearTimeout(timer); timer = setTimeout(() => { $('#live').textContent = ''; }, 2200); };
  const draw = () => {
    const tab = VIEWS[location.hash.slice(1)] ? location.hash.slice(1) : 'welcome';
    $('#tabs').innerHTML = TABS.map(([k, l]) => `<a href="#${k}"${k === tab ? ' aria-current="page"' : ''}>${l}</a>`).join('');
    $('#view').innerHTML = VIEWS[tab]();
  };
  document.addEventListener('click', e => {
    const b = e.target.closest('[data-pick],[data-open],[data-close],[data-copy],[data-msg]');
    if (!b) return;
    const d = $('dialog');
    if (b.dataset.pick) {
      pick = b.dataset.pick;
      const kind = d && d.open ? d.dataset.kind : '';
      if (kind) { d.innerHTML = DIALOGS[kind](); const f = d.querySelector('details'); if (f) f.open = true; } else draw();
      $(`${kind ? 'dialog ' : ''}[data-pick="${pick}"]`).focus();
    } else if (b.dataset.open) { d.dataset.kind = b.dataset.open; d.innerHTML = DIALOGS[b.dataset.open](); d.showModal(); }
    else if (b.dataset.copy) say(`${b.dataset.copy} kopiert`);
    else if (b.dataset.msg) { e.preventDefault(); say(b.dataset.msg); }
    else d.close();
  });
  $('#pub').addEventListener('change', () => { pick = 'public'; draw(); });
  addEventListener('hashchange', draw);
  draw();
})();
