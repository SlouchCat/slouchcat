// Package epgschema embeds the schema of epg.db, the programme data of live TV (concept 28,
// 07-datenmodell.md 3.7, ADR 0049). The file is rebuilt instead of migrated: store.OpenEPG applies
// SQL to an empty file and stamps Version into PRAGMA user_version.
package epgschema

import _ "embed" // embeds epg.sql

// Version is the schema version of epg.db. Raise it with every change of epg.sql: a file with
// another version is rebuilt, never migrated.
const Version = 1

// SQL is the whole schema, applied in one transaction.
//
//go:embed epg.sql
var SQL string
