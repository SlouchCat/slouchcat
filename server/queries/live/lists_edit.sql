-- Channel lists in guided steps, concept 34 sections 4.2, 5.1 and 5.2 (package store/liveq,
-- internal/live/lists_edit.go): the draft of a source that is not saved yet, the marks "neu" and
-- saving the lists. Keep these comments ASCII: sqlc counts bytes.

-- name: GetLiveSourceSetup :one
-- The draft of a source (NULL: its channel lists were saved, or it never had one).
SELECT setup FROM live_sources WHERE id = @id;

-- name: SetLiveSourceSetup :execrows
-- Stores the draft, or ends it with NULL.
UPDATE live_sources SET setup = @setup, updated_at = @now WHERE id = @id;

-- name: ClearLiveSourceNew :execrows
-- "Nicht mehr zeigen" for every entry of one source.
UPDATE live_source_entries SET is_new = 0 WHERE source_id = @source_id AND is_new = 1;
