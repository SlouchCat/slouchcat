package liveq

const listChannels = `-- name: ListChannels :many
SELECT id, name FROM live_channels`

const recordingFile = /* want `SQL "JOIN media_files" accesses a title table` */ `-- name: RecordingFile :one
SELECT f.rel_path FROM live_recordings r JOIN media_files f ON f.id = r.file_id`
