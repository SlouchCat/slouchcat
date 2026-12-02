-- Merge, split and the uploaded logo of live TV channels (concept 28 stage 1b, LA-06, LA-07,
-- 07 7.4). A merge runs in one transaction: the source entries move to the channel that stays,
-- profile data moves without doubles (UPDATE OR IGNORE, RD-11), the given up channels become
-- tombstones with merged_into.

-- name: MoveLiveChannelStream :execrows
UPDATE live_channel_streams SET channel_id = @channel_id, rank = @rank, updated_at = @now WHERE id = @id;

-- name: ListLiveMergeFavoriteProfiles :many
SELECT profile_id FROM live_favorites WHERE channel_id = @channel_id;

-- name: ListLiveMergeRecentProfiles :many
SELECT profile_id FROM live_recent_channels WHERE channel_id = @channel_id;

-- name: MoveLiveMergeFavorites :exec
-- A profile that has the channel that stays already keeps its own favourite (and its position).
UPDATE OR IGNORE live_favorites SET channel_id = @to_channel WHERE channel_id = @from_channel;

-- name: MoveLiveMergeReminders :exec
-- Stage 2: the open reminders of a channel given up go to the channel that stays; the reconcile
-- run the merge queues checks them against its programmes (moved or dropped with a message in the
-- bell). One the profile has there for the same programme already stays behind (live_reminders_once).
UPDATE OR IGNORE live_reminders SET channel_id = @to_channel, updated_at = @now
WHERE channel_id = @from_channel AND state = 'planned';

-- name: DropLiveMergeReminders :exec
-- The open reminders left on a channel given up: the profile has the same one on the channel that
-- stays, so this one is dropped without a message.
UPDATE live_reminders SET state = 'dropped', prog_match_state = 'missing', updated_at = @now
WHERE channel_id = @from_channel AND state = 'planned';

-- name: CountLiveMergeRecording :one
-- Stage 5 (08 3.8, 07 7.4): a channel given up that records right now blocks the merge.
SELECT count(*) FROM live_recordings
WHERE channel_id = @channel_id AND state IN ('waiting', 'recording', 'recording_gap');

-- name: ListLiveMergeRecordings :many
-- The recordings of a channel of the merge that count for live_recordings_single_once and
-- _manual_once, for the number of doubles of the summary.
SELECT kind, state, profile_id, core_start, core_end, prog_start_utc, prog_title_norm FROM live_recordings
WHERE channel_id = @channel_id AND state NOT IN ('cancelled', 'deleting');

-- name: MoveLiveMergeRecordings :exec
-- Stage 5 (07 7.4, 10.4): the appointments of a channel given up go to the channel that stays with
-- its name; one the profile has there for the same programme or time already stays behind
-- (live_recordings_single_once, _manual_once). rev tells the planner.
UPDATE OR IGNORE live_recordings
SET channel_id = @to_channel, channel_name = @channel_name, channel_number = sqlc.narg('channel_number'), rev = rev + 1,
    updated_at = @now
WHERE channel_id = @from_channel AND state IN ('scheduled', 'suspended');

-- name: CancelLiveMergeRecordings :exec
-- The appointments left on a channel given up are doubles: cancelled with the reason merged (RD-11).
UPDATE live_recordings
SET state = 'cancelled', cancel_reason = 'merged', updated_at = @now, ended_at = @now, rev = rev + 1
WHERE channel_id = @from_channel AND state IN ('scheduled', 'suspended');

-- name: InsertLiveChannelGoneBells :exec
-- Eighth amendment to question 37 (07 3.11): before the appointments of a deleted channel are
-- cancelled, every profile that has one gets one bell entry live_channel_gone for the channel with
-- the number of them; live_ref is one of them, the lowest id (the contract wants a reference; the
-- header of migration 00100 says live_ref stays empty, which this query replaces: live_ref = one
-- cancelled appointment), the detail names the channel as the appointments copied it. In the
-- transaction of the tombstone.
INSERT INTO notifications (profile_id, kind, live_ref, live_detail, dedupe_key, created_at)
SELECT profile_id, 'live_channel_gone', min(id),
       json_object('channelId', CAST(@channel_id AS INTEGER), 'channelName', min(channel_name), 'count', count(*)),
       'live:channel:' || CAST(@channel_id AS INTEGER) || ':' || @now, @now
FROM live_recordings
WHERE channel_id = CAST(@channel_id AS INTEGER) AND state IN ('scheduled', 'suspended') AND profile_id IS NOT NULL
GROUP BY profile_id
ON CONFLICT (profile_id, dedupe_key) DO NOTHING;

-- name: CancelLiveTombstoneRecordings :exec
-- Stage 5 (07 10.4): the appointments of a deleted channel are cancelled with the reason
-- channel_deleted; recordings that ran or run keep the channel id and the copy of its name.
UPDATE live_recordings
SET state = 'cancelled', cancel_reason = 'channel_deleted', updated_at = @now, ended_at = @now, rev = rev + 1
WHERE channel_id = @channel_id AND state IN ('scheduled', 'suspended');

-- name: KeepLatestLiveMergeRecent :exec
-- Before the move: a profile that watched both channels keeps the later time.
UPDATE live_recent_channels
SET watched_at = max(live_recent_channels.watched_at,
                     COALESCE((SELECT r.watched_at FROM live_recent_channels r
                               WHERE r.profile_id = live_recent_channels.profile_id AND r.channel_id = @from_channel), 0))
WHERE live_recent_channels.channel_id = @to_channel;

-- name: MoveLiveMergeRecent :exec
UPDATE OR IGNORE live_recent_channels SET channel_id = @to_channel WHERE channel_id = @from_channel;

-- name: UniteLiveMergeGroups :exec
-- The groups of a given up channel become groups of the channel that stays, with their origin.
INSERT OR IGNORE INTO live_group_channels (group_id, channel_id, origin)
SELECT g.group_id, @to_channel, g.origin FROM live_group_channels g WHERE g.channel_id = @from_channel;

-- name: SetLiveChannelMergedInto :exec
-- Only information for the diagnosis (07 10.4); the CHECK of the table needs the tombstone first.
UPDATE live_channels SET merged_into = @merged_into WHERE id = @id AND deleted_at IS NOT NULL;

-- name: UpdateLiveMergeKeep :exec
-- The values the channel that stays takes over; it is no longer missing once a present source
-- entry came with the merge.
UPDATE live_channels
SET name = @name, name_norm = @name_norm, sort_key = @sort_key, number = sqlc.narg('number'),
    country = sqlc.narg('country'), language = sqlc.narg('language'), logo_mode = @logo_mode,
    logo_url_enc = sqlc.narg('logo_url_enc'), logo_state = @logo_state, logo_hash = sqlc.narg('logo_hash'),
    missing_since = CASE WHEN EXISTS (SELECT 1 FROM live_channel_streams s
                                      WHERE s.channel_id = live_channels.id AND s.missing_since IS NULL)
                         THEN NULL ELSE missing_since END,
    updated_at = @now
WHERE live_channels.id = @id AND live_channels.deleted_at IS NULL;

-- name: GetLiveSplitStream :one
SELECT id, channel_id, source_id, name_in_source, group_in_source, logo_url_enc, missing_since
FROM live_channel_streams WHERE id = @id AND channel_id = @channel_id;

-- name: InsertLiveSplitChannel :one
-- The new channel of a split source entry: the name in its source, missing when the entry is.
INSERT INTO live_channels (name, name_norm, sort_key, country, language, enabled, disabled_at, missing_since,
                           logo_state, created_at, updated_at)
VALUES (@name, @name_norm, @sort_key, sqlc.narg('country'), sqlc.narg('language'), @enabled, sqlc.narg('disabled_at'),
        sqlc.narg('missing_since'), @logo_state, @now, @now)
RETURNING id;

-- name: SetLiveSplitOldMissing :exec
-- The old channel after a split: missing once none of its remaining source entries is present
-- (03 DR-16, like MarkLiveSourceChannelsMissing), no longer missing while one is (like
-- UpdateLiveMergeKeep).
UPDATE live_channels
SET missing_since = CASE WHEN EXISTS (SELECT 1 FROM live_channel_streams s
                                      WHERE s.channel_id = live_channels.id AND s.missing_since IS NULL)
                         THEN NULL ELSE COALESCE(missing_since, @now) END,
    updated_at = @now
WHERE live_channels.id = @id AND live_channels.deleted_at IS NULL;

-- name: AddLiveSplitSourceGroup :exec
-- The new channel joins the group of its source entry, when the source delivers one.
INSERT OR IGNORE INTO live_group_channels (group_id, channel_id, origin)
SELECT g.id, @channel_id, 'source' FROM live_groups g WHERE g.source_id = @source_id AND g.source_key = @source_key;

-- name: SetLiveChannelUploadedLogo :execrows
-- The own logo of the administrator (uploadLiveChannelLogo): stored as PNG under its hash.
UPDATE live_channels
SET logo_mode = 'upload', logo_url_enc = NULL, logo_state = 'ok', logo_hash = @logo_hash, logo_tried_at = @now,
    updated_at = @now
WHERE id = @id AND deleted_at IS NULL;

-- Stage 6 (07 7.4, 10.4; interpretation Z-22): the recording rules of a channel given up go to the
-- channel that stays with the merge, the only command that moves them; an import never does (RD-02).
-- A rule of the same profile and the same series or time there is united with it: the older rule
-- stays with its filters and N, the appointments and the episode memory of the other come to it and
-- the other goes. Of two rows with one key the older stays; the other gives its key back (r:<id>)
-- and, as an appointment, is cancelled with the reason merged (rev + 1). A deleted channel ends its
-- rules as channel_gone; a series on all channels has no channel and stays active.

-- name: ListLiveMergeRules :many
-- The rules of a channel given up, each with the rule of the same profile and the same series or time
-- on the channel that stays (live_recording_rules_once, _recurring_once), if any.
SELECT f.id, f.created_at, k.id AS keep_rule_id, k.created_at AS keep_created_at
FROM live_recording_rules f
LEFT JOIN live_recording_rules k ON k.channel_id = @to_channel AND k.profile_id = f.profile_id AND k.kind = f.kind
    AND ((f.kind = 'series' AND k.title_norm = f.title_norm)
         OR (f.kind = 'recurring' AND k.weekdays = f.weekdays AND k.start_minute = f.start_minute
             AND k.duration_minutes = f.duration_minutes))
WHERE f.channel_id = @from_channel
ORDER BY f.id;

-- name: ListLiveMergeRuleDoubles :many
-- The rows of the rule that goes whose key the rule that stays has too.
SELECT g.id AS gone_row, g.state AS gone_state, g.created_at AS gone_created_at,
       s.id AS stay_row, s.state AS stay_state, s.created_at AS stay_created_at
FROM live_recordings g
JOIN live_recordings s ON s.rule_id = @stay_rule AND s.rule_key = g.rule_key
WHERE g.rule_id = @gone_rule
ORDER BY g.id;

-- name: DropLiveMergeRuleDouble :exec
-- The younger of two rows with one key gives it back; an appointment is cancelled (merged).
UPDATE live_recordings
SET rule_key = 'r:' || id,
    state = CASE WHEN state IN ('scheduled', 'suspended') THEN 'cancelled' ELSE state END,
    cancel_reason = CASE WHEN state IN ('scheduled', 'suspended') THEN 'merged' ELSE cancel_reason END,
    ended_at = CASE WHEN state IN ('scheduled', 'suspended') THEN @now ELSE ended_at END,
    rev = rev + 1, updated_at = @now
WHERE id = @id AND kind = 'rule';

-- name: MoveLiveMergeRuleRows :exec
UPDATE live_recordings SET rule_id = @stay_rule, rev = rev + 1, updated_at = @now WHERE rule_id = @gone_rule;

-- name: MoveLiveMergeRuleEpisodes :exec
INSERT OR IGNORE INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at)
SELECT CAST(@stay_rule AS TEXT), e.epg_source_id, e.system, e.value, e.recorded_at FROM live_rule_episodes e
WHERE e.rule_id = @gone_rule;

-- name: WidenLiveMergeRuleKeep :exec
-- The rule that stays keeps the more generous N of the two (review of the security of stage 6, M-2):
-- none when one of them keeps all, else the larger one, so the merge deletes no recording.
UPDATE live_recording_rules
SET keep_last = CASE WHEN live_recording_rules.keep_last IS NULL
                       OR (SELECT g.keep_last FROM live_recording_rules g WHERE g.id = CAST(@gone_rule AS TEXT)) IS NULL THEN NULL
                     ELSE max(live_recording_rules.keep_last,
                              (SELECT g.keep_last FROM live_recording_rules g WHERE g.id = CAST(@gone_rule AS TEXT))) END
WHERE live_recording_rules.id = CAST(@stay_rule AS TEXT);

-- name: DeleteLiveMergeRule :exec
-- Its episode memory goes with it (CASCADE); its rows belong to the rule that stays already.
DELETE FROM live_recording_rules WHERE id = @id;

-- name: TouchLiveMergeRule :exec
-- updated_at always grows, so a run of livetv.dvr.expand that read the rule before plans it again
-- (review M-6).
UPDATE live_recording_rules SET updated_at = max(CAST(@now AS INTEGER), updated_at + 1) WHERE id = @id;

-- name: MoveLiveMergeRules :exec
UPDATE live_recording_rules SET channel_id = @to_channel, updated_at = max(CAST(@now AS INTEGER), updated_at + 1)
WHERE channel_id = @from_channel;

-- name: EndLiveTombstoneRules :exec
-- In the transaction of the tombstone, after its appointments were cancelled.
UPDATE live_recording_rules SET state = 'channel_gone', updated_at = max(CAST(@now AS INTEGER), updated_at + 1)
WHERE channel_id = @channel_id AND state <> 'channel_gone';
