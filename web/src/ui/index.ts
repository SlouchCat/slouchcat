// Public surface of the shared UI primitives, used by viewer and admin pages alike (C-2).
// Features import from '@/ui' only (ESLint rule); react-aria based parts (forms, dialogs, the
// player's buttons) come from '@/ui/aria', so the browsing pages never load react-aria (P-10).
export { isAccentName, itemAccentStyle, swatchStyle } from './accent';
export {
  AppHeader,
  HEADER_MENU_KEY,
  type HeaderAdmin,
  type HeaderCrumb,
  type HeaderFinder,
  type HeaderMenu,
  type HeaderNotifications,
  type HeaderSearch,
  type NavItem,
} from './AppHeader';
export { ActiveFilters, type ActiveFilter } from './ActiveFilters';
export { Avatar } from './Avatar';
export { Backdrop } from './Backdrop';
export { AppLink, LinkRouterProvider } from './AppLink';
export { Button, ButtonLink, SpatialButton, SpatialButtonLink, type ButtonVariant } from './Button';
export { CandidateCard } from './CandidateCard';
export { CastCard } from './CastCard';
export { Chip } from './Chip';
export { ChoiceChips } from './ChoiceChips';
export { CollectionCard } from './CollectionCard';
export { EpisodeCard } from './EpisodeCard';
export { EpisodeListItem } from './EpisodeListItem';
export { EpisodeRow } from './EpisodeRow';
export { FactList } from './FactList';
export { FilterChips } from './FilterChips';
export { GenreChip } from './GenreChip';
export { dismissHeroPrepaint, HeroCarousel, HERO_PLAY_KEY, type HeroSlide } from './HeroCarousel';
export { Icon, type IconName } from './Icon';
export { InboxEntry } from './InboxEntry';
export { LetterBar } from './LetterBar';
export { DisclosureTile } from './DisclosureTile';
export { LibraryTile, type LibraryTileCover } from './LibraryTile';
export { InstanceBadge } from './InstanceBadge';
export { Logo } from './Logo';
export { MiniPlayer, type MiniPlayerState } from './MiniPlayer';
export { Notice } from './Notice';
export { NoticeBand } from './NoticeBand';
export { BADGE_MAX, NotificationBadge } from './NotificationBadge';
export { Page, PageNav } from './Page';
export { MenuButton, type MenuOption } from './Menu';
export { Panel } from './Panel';
export { dismissPosterPrepaint, PosterCard } from './PosterCard';
export { PosterFallback } from './PosterFallback';
export { ProfileAvatar, ProfileTile } from './ProfileTile';
export { ProgressBar } from './ProgressBar';
export { RequestMark } from './RequestMark';
export { RoundAction } from './RoundAction';
export { Row, RowList, RowTitle } from './Row';
export { SearchField } from './SearchField';
export { SelectField, type SelectGroup, type SelectOption } from './SelectField';
export {
  SIDENAV_HIDE_KEY,
  SideNav,
  SideNavMenu,
  sideNavFocusKey,
  type SideNavEntry,
  type SideNavProps,
} from './SideNav';
export { Skeleton } from './Skeleton';
export { SkipLink } from './SkipLink';
export {
  loadSpatialNavigation,
  setSpatialFocus,
  SpatialGroup,
  SpatialPage,
  spatialFocusKey,
  useSpatialHold,
  useSpatialItem,
} from './spatial';
export { Stack } from './Stack';
export { SquareCover } from './SquareCover';
export { StationLogo } from './StationLogo';
export { StationTile } from './StationTile';
export { StatusDot, type StatusDotState } from './StatusDot';
export { StorageMeter, type StoragePart } from './StorageMeter';
export { Text } from './Text';
export { SpatialTextLink, TextLink } from './TextLink';
export { TitleOrLogo } from './TitleOrLogo';
export { VirtualList } from './VirtualList';
export { useNearEnd } from './useNearEnd';
export { useVirtualPlaces, windowCovers, type PlaceSpan } from './useVirtualPlaces';
export { VisuallyHidden } from './VisuallyHidden';
export { VolumeRow } from './VolumeRow';
export { WatchedToggle, type WatchedState } from './WatchedToggle';
export { ImageCandidateGrid, type ImageCandidateTile } from './ImageCandidateGrid';
