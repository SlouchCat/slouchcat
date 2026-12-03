// Package dvr records live TV for a profile (concept 28 stage 5, 11-dvr.md, architecture T-1,
// T-6, T-8, T-16, T-17, T-19 and T-25): the writer of a recording at the ring of its channel, the
// parts and the index on the storage location «Aufnahmen», the gaps, the recovery at the start,
// and (from the planner on, P5 and P11) the appointments, the quota, the access, the retention and
// the matching to the programme guide.
//
// The package is built by three parts at once. This file and types.go are the seams they share:
//
//   - P4 (writer.go, part*.go, index*.go, recover*.go): Recorder, Writer, PartReader.
//   - P5 (planner*.go, service*.go, quota*.go, conflicts*.go, access*.go, retention*.go, purge*.go,
//     jobs*.go): the planner and the recording service on top of the Recorder.
//   - P11 (reconcile*.go): the matching to the programme guide.
//
// Outside the package: storage (P3) fulfils Space for the role recordings, package live (P6)
// fulfils Streams and Budget in recording_holds.go and admission.go, notify (P9) fulfils Notifier,
// and the sessions of package live (P7) play a recording through PartReader. The fakes of the
// seams are in package dvrtest.
//
// Rules the package keeps:
//
//   - A recording is written in the original quality: the packets of the ring unchanged, every
//     track, into MPEG-TS parts <recording-ulid>/<seq:06>.ts (0600, the folder 0700) with an
//     index <seq:06>.idx beside each (11 5.1, 5.2, 10.2). Names hold only identifiers.
//   - A new part starts only at the start of the recording, at a new section of the stream (T-6:
//     changed tracks, codec, picture parameters, a switch of the source), after a restart of the
//     server and when writing resumes after a gap of the location (full, missing, too slow). A
//     break of the same source with the same parameters is a discontinuity in the same part. No cut
//     by time (T-16). A part starts with PAT and PMT and then the packets from a keyframe.
//   - Each recording has a writer of its own: its own reader at the ring, its own backlog in memory
//     (at most 64 MiB or 60 s at the stored bitrate, the smaller). The first 16 MiB of every backlog
//     are its least part of the byte budget, which nothing else takes; beyond that the writers share
//     the rest. The writer never holds up the ring: a full backlog drops data up to the next keyframe
//     and the recording gets a gap «disk_too_slow» (11 5.3, T-8).
//   - Data is written in blocks of 1 MiB (whole packets), with fdatasync every 10 s and at the end of a part; the
//     stand that is synced goes to the database afterwards, outside every transaction (07 8.1).
//   - Every file is created relative to the folder the location opened when it was checked
//     (Space.OpenRoot): never in an empty mount point, never in another location (T-25, 10.3). A
//     write error is a state of the location, never a program error; the recording gets a gap and
//     resumes with a new part once the location is in order again (checked every 30 s).
//   - At the start, open parts are checked: their length is set to the last whole packet, their
//     index is rebuilt from the TS where it is missing, shorter or unreadable, and the time after the
//     last saved stand is a gap «server_not_running» (11 5.7, 3.7).
//
// The API of the writers (P4), which the planner and the sessions use:
//
//	NewRecorder(Options) *Recorder
//	(*Recorder).Start(ctx, Job) (*Writer, error)   at the start of writing, after Streams.Hold
//	(*Writer).Stop(ctx, end) (Result, error)        at the end of writing; closes the part and a running gap
//	(*Writer).Done() <-chan struct{}               the writer ended by itself (its hold ended)
//	(*Recorder).Recover(ctx) ([]Recovered, error)  at the start, before the planner loads its list
//	(*Recorder).Parts(ctx, recordingID) (*PartReader, error)
//	(*PartReader).List(ctx) (Listing, error); Read(ctx, Segment) ([]byte, error); Changed() <-chan struct{}
//	(*Recorder).Shutdown(ctx)                      closes every part in parallel, recordings stay «recording»
//
// Stage 6 (series and recurring recordings, 11-dvr.md 2.1, 2.4, 3.5, 8.2; 07-datenmodell.md 3.9)
// adds the rules: a rule (live_recording_rules, rule_types.go) creates appointments of kind rule
// (KindRule) with rule_id and rule_key; the memory of the episodes (live_rule_episodes) keeps what a
// rule recorded. The parts of stage 6 and their files:
//
//   - P3 (rule_types.go, rules*.go): create, preview, read, list, change and end a rule, clear its
//     memory, and the access to the rules (07 4.3: owner, or the primary profile reading only).
//   - P4 (expand*.go, rulekey.go, episodes.go): the appointments of the rules and the job
//     livetv.dvr.expand, the key (RD-09) and the memory.
//   - P5 (retention.go, planner.go, service_ops.go, conflicts.go, service_rights.go): «Behalte die
//     letzten N», leaving an appointment out (CancelSkipped), the memory and the handed back key at
//     the end of an appointment, rules that rest while the right is gone.
//   - P6 (reconcile.go): a moved appointment gets its key anew in the same transaction (RD-09).
//
// The seams of stage 6, besides Rule, RuleKind, SeriesGuide, SeriesAiring and RulePlan:
//
//	ServiceOptions.Series SeriesGuide                         the guide of the series (main: adapter of epg.Guide)
//	(*Service).Expand(ctx) error                              the job livetv.dvr.expand
//	(*Service).ExpandProfile(ctx, accountID, profileID) error the right «Aufnahmen» came back
//	(*Service).ExpandChannel(ctx, channelID) error            the channel is visible again
//	(*Service).expandRule(ctx, ruleID) error                  a rule created or changed, in the request
//	(*Service).planRule(ctx, q, Rule, now) (RulePlan, error)  what a rule plans, for expand and the preview
//	ruleKey(kind, loc, sourceID, Programme, coreStart) string the key of an appointment
//	retireKey(ctx, q, recordingID) error                      failed or incomplete: the key becomes r:<id>
//	rememberEpisode(ctx, q, row, now) error                   completed: the episode goes into the memory
//	Service.rulesMu                                           expand and reconcile one after the other (Z-24)
//
// The fake of SeriesGuide is dvrtest.Series.
//
// How expand runs (P4, review L-7):
//
//   - Locks in this order only: rulesMu, then the write transaction, then s.mu. Expand,
//     ExpandProfile, ExpandChannel and expandRule take rulesMu themselves, per rule and only around
//     its transaction, so reconcile and a request go between two rules of a run (security review
//     M-3); their caller holds none of the three (expandRule after the transaction of the request,
//     ExpandProfile outside s.mu).
//   - Per rule: the guide (airings, reruns, how far the programme data reach) is read first, outside
//     any transaction and without rulesMu; the transaction reads the rule again and drops the run when
//     its updated_at or state changed (M-6), so a change of a rule raises updated_at every time.
//   - It writes only appointments in the state scheduled before their pre-roll and never moves one;
//     a change of the rule reaches a row only when the rule changed after the row was written last.
//   - A key bars a new appointment while its row lives, holds the episode (completed, deleting,
//     cancelled with data) or was left out by the profile until its time is over; any other ended row
//     hands its key back (r:<id>). A completed recording keeps its key, so «Gedächtnis leeren» does
//     not plan an episode again while the recording with its ns: or ext: key stands.
//   - A series compares with every own appointment and recording of the profile (09 7.1, DR-10):
//     each episode and each programme once per profile.
//
// Interpretation of the build session Z-8: the index has fixed records with a header that carries
// its version and a checksum per record (index.go); an unreadable rest is rebuilt from the TS.
package dvr
