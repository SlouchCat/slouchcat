import type { components } from '@slouchcat/api-client';

// The schemas of live TV in the administration (contract 1.51.0), named once for the pages.
type Schemas = components['schemas'];

export type LiveOverview = Schemas['LiveOverview'];
export type LiveAttention = Schemas['LiveAttention'];
export type LiveContainmentState = Schemas['LiveContainmentState'];
export type LiveIngest = Schemas['LiveIngest'];
export type LiveIngestState = Schemas['LiveIngestState'];
export type LiveHoldReason = Schemas['LiveHoldReason'];
export type LiveIngestViewer = Schemas['LiveIngestViewer'];
export type LiveStreamParams = Schemas['LiveStreamParams'];
export type LiveDiagnostics = Schemas['LiveDiagnostics'];
export type LiveDisturbance = Schemas['LiveDisturbance'];
export type LiveSourceDiagnosis = Schemas['LiveSourceDiagnosis'];
export type LiveSourceRuntime = Schemas['LiveSourceRuntime'];
export type LiveEvent = Schemas['LiveEvent'];
export type LiveEventPage = Schemas['LiveEventPage'];
export type LiveSource = Schemas['LiveSource'];
export type LiveSourceKind = Schemas['LiveSourceKind'];
export type LiveSourceWrite = Schemas['LiveSourceWrite'];
export type LiveSourceTest = Schemas['LiveSourceTest'];
export type LiveSourceTestRequest = Schemas['LiveSourceTestRequest'];
export type LiveImport = Schemas['LiveImport'];
export type LiveImportItem = Schemas['LiveImportItem'];
export type LiveImportItemKind = Schemas['LiveImportItemKind'];
export type LiveImportItemPage = Schemas['LiveImportItemPage'];
export type LiveUpload = Schemas['LiveUpload'];
export type AdminLiveChannelRow = Schemas['AdminLiveChannelRow'];
export type AdminLiveChannelPage = Schemas['AdminLiveChannelPage'];
export type AdminLiveChannel = Schemas['AdminLiveChannel'];
export type AdminLiveChannelStatus = Schemas['AdminLiveChannelStatus'];
export type AdminLiveStream = Schemas['AdminLiveStream'];
export type LiveChannelUpdate = Schemas['LiveChannelUpdate'];
export type LiveStreamTest = Schemas['LiveStreamTest'];
export type LiveCategory = Schemas['LiveCategory'];
export type DashboardLive = Schemas['DashboardLive'];
// Fixed targets in the home network (stage H, contract 1.47.0).
export type LiveNetTarget = Schemas['LiveNetTarget'];
export type LiveNetTargetWrite = Schemas['LiveNetTargetWrite'];
export type LiveNetTargetResolveRequest = Schemas['LiveNetTargetResolveRequest'];
export type LiveNetTargetResolution = Schemas['LiveNetTargetResolution'];
export type LiveNetTargetCandidate = Schemas['LiveNetTargetCandidate'];
export type LiveNetTargetRefused = Schemas['LiveNetTargetRefused'];
export type LiveLocalNotAllowed = Schemas['LiveLocalNotAllowed'];
export type LiveLocalHint = Schemas['LiveLocalHint'];
export type LiveNetwork = Schemas['LiveNetwork'];
export type LiveNetInterface = Schemas['LiveNetInterface'];
export type LiveUdpCounters = Schemas['LiveUdpCounters'];
export type LiveNetProtocol = Schemas['LiveNetProtocol'];
// The proposal of fixed targets the server computes (contract 1.55.0, ninth addendum to question 37).
export type LiveNetTargetProposal = Schemas['LiveNetTargetProposal'];
export type LiveNetTargetProposed = Schemas['LiveNetTargetProposed'];
export type LiveNetTargetUncovered = Schemas['LiveNetTargetUncovered'];
export type LiveNetTargetProposalAccept = Schemas['LiveNetTargetProposalAccept'];
// Groups, bulk changes, duplicates and merging (stage 1b, contract 1.48.0).
export type LiveGroup = Schemas['LiveGroup'];
export type LiveGroupWrite = Schemas['LiveGroupWrite'];
export type LiveBulkRequest = Schemas['LiveBulkRequest'];
export type LiveBulkResult = Schemas['LiveBulkResult'];
export type LiveBulkFilter = Schemas['LiveBulkFilter'];
export type LiveMergeRequest = Schemas['LiveMergeRequest'];
export type LiveMergePreview = Schemas['LiveMergePreview'];
export type LiveDuplicate = Schemas['LiveDuplicate'];
export type LiveDuplicateChannel = Schemas['LiveDuplicateChannel'];
export type LiveDuplicatePage = Schemas['LiveDuplicatePage'];
export type LiveSourceRefresh = Schemas['LiveSourceRefresh'];
// Programme data: EPG sources, their imports and the mapping (stage 2, contract 1.49.0).
export type LiveEpgSource = Schemas['LiveEpgSource'];
export type LiveEpgSourceKind = Schemas['LiveEpgSourceKind'];
export type LiveEpgSourceState = Schemas['LiveEpgSourceState'];
export type LiveEpgSourceWrite = Schemas['LiveEpgSourceWrite'];
export type LiveEpgSourceTest = Schemas['LiveEpgSourceTest'];
export type LiveEpgSourceTestRequest = Schemas['LiveEpgSourceTestRequest'];
export type LiveEpgImport = Schemas['LiveEpgImport'];
export type LiveEpgProgrammePreview = Schemas['LiveEpgProgrammePreview'];
export type LiveEpgMapping = Schemas['LiveEpgMapping'];
export type LiveEpgMappingMode = Schemas['LiveEpgMappingMode'];
export type LiveEpgMappingPage = Schemas['LiveEpgMappingPage'];
export type LiveEpgMappingState = Schemas['LiveEpgMappingState'];
export type LiveEpgMappingWrite = Schemas['LiveEpgMappingWrite'];
export type LiveEpgSuggestionAccept = Schemas['LiveEpgSuggestionAccept'];
export type LiveEpgChannel = Schemas['LiveEpgChannel'];
export type LiveEpgOffer = Schemas['LiveEpgOffer'];
export type LiveOverviewEpg = Schemas['LiveOverviewEpg'];
export type LiveConfig = Schemas['LiveConfig'];
export type LiveConfigUpdate = Schemas['LiveConfigUpdate'];
// Reception: strategies, schedules, deferral and the preload switch (stage 3, contract 1.50.0).
export type LiveStrategy = Schemas['LiveStrategy'];
export type LiveChannelStrategy = Schemas['LiveChannelStrategy'];
export type LiveStrategyFilter = Schemas['LiveStrategyFilter'];
export type LiveSchedule = Schemas['LiveSchedule'];
export type LiveScheduleWindow = Schemas['LiveScheduleWindow'];
export type LiveScheduleWrite = Schemas['LiveScheduleWrite'];
export type LiveDeferral = Schemas['LiveDeferral'];
export type LiveDeferralCause = Schemas['LiveDeferralCause'];
export type LiveDeferredChannel = Schemas['LiveDeferredChannel'];
export type LiveSourceHint = Schemas['LiveSourceHint'];
// Timeshift and its storage location (stage 4, contract 1.51.0).
export type LiveTimeshiftConfig = Schemas['LiveTimeshiftConfig'];
export type LiveTimeshiftConfigUpdate = Schemas['LiveTimeshiftConfigUpdate'];
export type LiveTimeshiftMinutes = Schemas['LiveTimeshiftMinutes'];
export type LiveStorage = Schemas['LiveStorage'];
export type LiveStorageLocation = Schemas['LiveStorageLocation'];
export type LiveStorageHealth = Schemas['LiveStorageHealth'];
export type LiveStorageOrphans = Schemas['LiveStorageOrphans'];
export type LiveStorageCandidate = Schemas['LiveStorageCandidate'];
export type LiveStorageCheck = Schemas['LiveStorageCheck'];
export type LiveStorageValidation = Schemas['LiveStorageValidation'];
export type LiveStorageRenewal = Schemas['LiveStorageRenewal'];
export type LiveStorageReserve = Schemas['LiveStorageReserve'];
export type LiveStorageLocationUpdate = Schemas['LiveStorageLocationUpdate'];
// Recordings and their storage location «Aufnahmen» (stage 5, contract 1.52.0).
export type LiveStorageRole = Schemas['LiveStorageRole'];
export type LiveStorageAccount = Schemas['LiveStorageAccount'];
export type LiveRecordingConfig = Schemas['LiveRecordingConfig'];
export type LiveRecordingConfigUpdate = Schemas['LiveRecordingConfigUpdate'];
export type LiveRetentionSuggestion = Schemas['LiveRetentionSuggestion'];
export type LiveUpdateImpact = Schemas['LiveUpdateImpact'];

/** One tile of a StatusStrip as the pages build it. */
export interface StripTile {
  key: string;
  label: string;
  value: string;
  note?: string;
  tone?: 'neutral' | 'success' | 'warning' | 'danger';
  href?: string;
}
