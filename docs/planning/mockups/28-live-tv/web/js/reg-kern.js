/* Web, Kern (Musterseiten).
   Register entries of this agent (see shared/live-register.js). Keep «stand» up to date: 'offen' or 'gebaut'. */
'use strict';
LIVE_REG.add('kern', 'web/js/page-ls02.js, web/js/page-la02.js, web/js/shell.js', [
  ["LS-02", "Senderübersicht", "web", "/live/channels", null, "gebaut", ""],
  ["LS-20", "Hauptnavigation mit «Live-TV»", "web", null, "#/live/channels", "gebaut", "Seitenleiste und Menü-Schublade: «Live-TV» in «Meine Medien» und oben neben Start und Suche, nur mit wirksamem Recht (entschieden am 28. November 2026, E-28-16)"],
  ["LA-02", "Quellen", "admin", "/admin/live/sources", null, "gebaut", "Spalte «Vorladen» je Quelle (an/aus, ab Werk aus; E-28-02 (b))"],
  ["LA-25", "Seitenleiste und Suchpalette", "admin", null, "#/admin/live/sources", "gebaut", "Bereich «Live-TV» im Baum erst, wenn eine Quelle besteht (entschieden am 28. November 2026, E-28-15), Pillen, Suchpalette Strg+K"],
]);
