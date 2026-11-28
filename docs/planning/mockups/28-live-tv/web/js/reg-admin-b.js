/* Web Verwaltung B.
   Register entries of this agent (see shared/live-register.js). Keep «stand» up to date: 'offen' or 'gebaut'. */
'use strict';
LIVE_REG.add('admin-b', 'web/js/admin-b.js', [
  ["LA-09", "Empfang: Strategien und Zeitpläne", "admin", "/admin/live/reception", "#/admin/live/reception?tab=strategy", "gebaut", "Vorladen global an; Verweis auf den Schalter je Quelle; Dauersender ohne Abnehmer weichen (E-28-29, E-28-30)"],
  ["LA-10", "EPG-Quellen", "admin", "/admin/live/epg", "#/admin/live/epg?tab=sources", "gebaut", "Dialog mit festen Zielen im Heimnetz, gebaut in Stufe H (E-28-25)"],
  ["LA-11", "EPG-Zuordnungen", "admin", "/admin/live/epg", "#/admin/live/epg?tab=mapping", "gebaut", ""],
  ["LA-12", "Aktive Streams", "admin", "/admin/live/streams", "#/admin/live/streams", "gebaut", "Zustand «zurückgestellt: Platz für einen Zuschauer / eine Aufnahme» (E-28-30)"],
  ["LA-13", "Überwachung und Diagnose", "admin", "/admin/live/diagnostics", "#/admin/live/diagnostics", "gebaut", ""],
  ["LA-14", "Aufnahmen (DVR-Einstellungen)", "admin", "/admin/live/storage", "#/admin/live/storage?tab=dvr", "gebaut", "Höchstzahl gleichzeitiger Aufnahmen, ab Werk keine Grenze (E-28-49); Kontingent über das Ende laufender Aufnahmen hinaus (E-28-46)"],
  ["LA-15", "Timeshift", "admin", "/admin/live/storage", "#/admin/live/storage?tab=timeshift", "gebaut", ""],
  ["LA-16", "Speicher", "admin", "/admin/live/storage", "#/admin/live/storage?tab=storage", "gebaut", "Startpuffer nur im Arbeitsspeicher, nur die Grösse einstellbar (E-28-10); Standard-Kontingent 20 GB (E-28-39)"],
]);
