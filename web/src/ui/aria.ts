// react-aria based UI for forms, dialogs and the player, kept apart from '@/ui' so the browsing
// pages (start, detail) never load react-aria (P-10). Features import it only from '@/ui/aria'.
// The table, the chart, the storage meter, the command block, the counter
// tiles and the link cards of the admin, settings and downloads pages live here too: they carry
// CSS, and anything in '@/ui' lands in the start bundle. So do the administration's sidebar and
// the overview's cards and rows: the app shell loads its admin column lazily (React.lazy), while
// `data-shell="admin"` reserves the column's width before the first paint.
export { AriaButton } from './AriaButton';
export { AccentPicker } from './AccentPicker';
export { ActivityFeed, type ActivityEntry, type ActivityTone } from './ActivityFeed';
export { DashCard } from './DashCard';
export { StreamRow } from './StreamRow';
export { ToggleToolbar, type ToggleToolbarOption } from './ToggleToolbar';
export { TaskRow } from './TaskRow';
export {
  AdminSideNav,
  AdminSideNavContent,
  type AdminSideNavBranch,
  type AdminSideNavBranchData,
  type AdminSideNavEntry,
  type AdminSideNavGroup,
  type AdminSideNavProfile,
  type AdminSideNavProps,
  type AdminSideNavTone,
} from './AdminSideNav';
export { AdminSideNavMenu, type AdminSideNavMenuProps } from './AdminSideNavMenu';
// The frame of the administration's pages (redesign, build plan 2.5, 2.6): the area's tabs and the
// context AdminPage reads them from; the search palette of the header's «Bereich suchen».
export { AdminFrame, useAdminFrame, type AdminFrameValue } from './adminFrame';
export { AreaTabs, type AreaTab, type AreaTabsProps } from './AreaTabs';
export {
  CommandPalette,
  filterCommandItems,
  type CommandPaletteItem,
  type CommandPaletteProps,
} from './CommandPalette';
export {
  BarChart,
  ChartSwatch,
  StackedBarChart,
  type BarDatum,
  type StackSeries,
  type StackedBarDatum,
} from './BarChart';
export { CheckboxGroup } from './CheckboxGroup';
export { Choices, type Choice } from './Choices';
export { CodeBlock } from './CodeBlock';
export { CopyField } from './CopyField';
export { DataTable, type DataColumn } from './DataTable';
export { ConfirmDialog, ConfirmInputDialog, FormDialog } from './Dialog';
export { EditorDialog } from './EditorDialog';
// The question «Weiterschauen ab … / Von vorn starten» before a direct start (concept 20 P-4).
export { ResumeChoice } from './ResumeChoice';
// The question of the check mark of a season, series or podcast (concept 20 P-5).
export { WatchedChoice } from './WatchedChoice';
export {
  FolderList,
  contentsOf,
  defaultProviders,
  folderListError,
  newFolderEntry,
  type FolderEntry,
} from './FolderList';
export { Form } from './Form';
export { LinkCard } from './LinkCard';
export { LockToggle } from './LockToggle';
export { MenuButton } from './Menu';
export { CellMenu, type CellMenuItem } from './CellMenu';
export { MessageContent, MessageDialog } from './MessageDialog';
export { PathList, type PathItem } from './PathList';
export { PinField } from './PinField';
export {
  ProviderList,
  allowedProviders,
  canIdentify,
  providerChain,
  providerListError,
} from './ProviderList';
export { RadioGroup } from './RadioGroup';
export { SelectCheck } from './SelectCheck';
export { StatTile } from './StatTile';
export { StorageMeter, type StoragePart } from './StorageMeter';
export { Switch } from './Switch';
export { Tabs } from './Tabs';
export { TextField } from './TextField';
export { TrailerDialog } from './TrailerDialog';
// The radio's «Jetzt läuft» (concept 16, 10.3), loaded when the mini player opens it.
export { NowPlayingDialog } from './NowPlayingDialog';
// The radio page's filters (concept 16, 10.1): a facet with counts, the phone's sheet.
export { FacetOptions, FacetSelect, type FacetOption } from './FacetSelect';
export { FilterSheet } from './FilterSheet';
export { AudioPlayer, type AudioPlayerMenu } from './AudioPlayer';
// Building blocks of the player (concept 13, 11.10).
export { ChapterCard } from './ChapterCard';
export { PlayerCard } from './PlayerCard';
export {
  OptionLinkRow,
  OptionList,
  OptionMoreRow,
  OptionRow,
  OptionSection,
  type OptionMark,
} from './OptionRow';
export {
  PlayerChrome,
  playerEndTime,
  playerRemainingMs,
  type PlayerChromeEpisode,
  type PlayerChromePanelButton,
  type PlayerChromeLayout,
  type PlayerChromeStep,
  type PlayerChromeTab,
} from './PlayerChrome';
export { PlayerPanel, PlayerPanelAnchor, pressClosedPanel } from './PlayerPanel';
export type { PlayerStepCard } from './PlayerStep';
export {
  SeekBar,
  type SeekBarChapter,
  type SeekBarSegment,
  type SeekBarTrickplay,
} from './SeekBar';
export { BOOST_MAX, clampVolume, VOLUME_STEP, VolumeControl } from './VolumeControl';
// Building blocks of the administration pages (concept 12, 11.2).
export { ActionMenu, type ActionMenuItem } from './ActionMenu';
export { AdminDensityScope, useDensityPortalProps } from './adminDensity';
export { AdminPage } from './AdminPage';
export { BandPanel } from './BandPanel';
export { type DataTableExpand } from './DataTable';
export { DisclosureGroup } from './DisclosureGroup';
export { DragList, type DragListDrop } from './DragList';
export { HeatGrid } from './HeatGrid';
export { ImageTile } from './ImageTile';
export { MasterDetail, type MasterDetailItem } from './MasterDetail';
export { RankedChoiceList, type RankedChoice } from './RankedChoiceList';
export { RankHint, RankSelect, rankTo, type RankMode } from './RankSelect';
export { SaveBar } from './SaveBar';
// The QR code with the server's address for the phone app (concept 35).
export { ServerCode } from './ServerCode';
export { SectionHeader } from './SectionHeader';
export { SettingRow } from './SettingRow';
export { StatusStrip } from './StatusStrip';
export { StreamTile, type StreamFact, type StreamImage, type StreamKind } from './StreamTile';
export { type TabItem } from './Tabs';
export { useDrafts, type Drafts } from './useDrafts';
export { useSearchSelection } from './useSearchSelection';
export { useUnsavedChanges, type UnsavedChangesDialog } from './useUnsavedChanges';
// The big lists of the administration (concept 31, 20.3.8): the group picker of the dialogs, the
// filter column with its summary, the bar of a selection and the bar of a draft. Here and not in
// '@/ui': they are react-aria based or carry CSS, which would land in the start bundle (P-10).
export { BulkBar, BulkDock, type BulkAction, type BulkRefusal } from './BulkBar';
export { ComboField, type ComboFieldItem } from './ComboField';
export { DraftBar, type Draft } from './DraftBar';
export {
  FacetPanel,
  FacetSummary,
  type Facet,
  type FacetPanelLabels,
  type FacetSummaryLabels,
  type FacetValue,
  type SummaryChip,
} from './FacetPanel';

export { afterDialogsClosed, afterRender, focusLost, focusTitleIfLost } from './focusAfter';
export { focusOnMount } from './focusOnMount';
export { StatusRegion, useStatusMessage, type StatusMessage } from './StatusRegion';
