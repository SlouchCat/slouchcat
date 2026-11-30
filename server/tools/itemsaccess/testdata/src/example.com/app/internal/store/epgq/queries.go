package epgq

const listProgrammes = `-- name: ListProgrammes :many
SELECT id, start_utc FROM epg_programmes WHERE epg_channel_id = ?`

const programmeItem = /* want `SQL "JOIN items" accesses a title table` */ `-- name: ProgrammeItem :one
SELECT i.id FROM epg_programmes p JOIN items i ON i.title = p.title_norm`
