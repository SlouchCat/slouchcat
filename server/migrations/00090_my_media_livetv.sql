-- «Meine Medien» gets the entry livetv (concept 28, 07-datenmodell.md section 3.11, DR-23, LA-26;
-- stage 1a). The column key has a closed list (00059), so the table is rebuilt: every row is copied
-- as it is, the index and the trigger my_media_library_added of 00059 are created anew (the trigger
-- is dropped first, because renaming the new table would otherwise check its reference to the
-- dropped one).
--
-- The new entry goes directly behind Radio (the entries behind it move one place down), shown in
-- the side navigation and without a tile on the start page (DR-23, 14 LS-26). Without a Radio entry
-- it goes to the end. Whether a profile sees it the server decides from the right «Live-TV»
-- (rule 12); the table holds the same order for every profile.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

DROP TRIGGER my_media_library_added;

CREATE TABLE my_media_new (
    id           TEXT    PRIMARY KEY CHECK (id = CASE WHEN key = 'library' THEN 'library:' || library_id ELSE key END),
    key          TEXT    NOT NULL CHECK (key IN ('library', 'radio', 'livetv', 'collections', 'picks')),
    library_id   INTEGER REFERENCES libraries (id) ON DELETE CASCADE,
    position     INTEGER NOT NULL CHECK (position >= 0),
    hide_sidebar INTEGER NOT NULL DEFAULT 0 CHECK (hide_sidebar IN (0, 1)),
    hide_home    INTEGER NOT NULL DEFAULT 0 CHECK (hide_home IN (0, 1)),
    updated_at   INTEGER NOT NULL,
    CHECK ((key = 'library') = (library_id IS NOT NULL))
) STRICT;

INSERT INTO my_media_new (id, key, library_id, position, hide_sidebar, hide_home, updated_at)
SELECT id, key, library_id, position, hide_sidebar, hide_home, updated_at FROM my_media;

DROP TABLE my_media;
ALTER TABLE my_media_new RENAME TO my_media;

CREATE INDEX my_media_library ON my_media (library_id) WHERE library_id IS NOT NULL;

UPDATE my_media SET position = position + 1
WHERE position > (SELECT position FROM my_media WHERE key = 'radio');

INSERT INTO my_media (id, key, library_id, position, hide_sidebar, hide_home, updated_at)
VALUES ('livetv', 'livetv', NULL,
        COALESCE((SELECT position + 1 FROM my_media WHERE key = 'radio'),
                 (SELECT COALESCE(max(position) + 1, 0) FROM my_media)),
        0, 1, 0);

-- As in 00059: a new library directly behind the last library (first place without one), visible
-- in the side navigation and on the start page (O-20). The entries behind it move one place down.
-- +goose StatementBegin
CREATE TRIGGER my_media_library_added AFTER INSERT ON libraries
BEGIN
    UPDATE my_media SET position = position + 1
    WHERE position >= (SELECT COALESCE(max(position) + 1, 0) FROM my_media WHERE key = 'library');
    INSERT INTO my_media (id, key, library_id, position, hide_sidebar, hide_home, updated_at)
    VALUES ('library:' || NEW.id, 'library', NEW.id,
            (SELECT COALESCE(max(position) + 1, 0) FROM my_media WHERE key = 'library'), 0, 0, NEW.created_at);
END;
-- +goose StatementEnd

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
