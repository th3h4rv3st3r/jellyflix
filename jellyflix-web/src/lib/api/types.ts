export interface BaseItem {
  Id: string;
  Name: string;
  Type: string;
  Overview?: string;
  ProductionYear?: number;
  PremiereDate?: string;
  DateCreated?: string;
  RunTimeTicks?: number;
  CommunityRating?: number;
  PrimaryImageTag?: string;
  BackdropImageTags?: string[];
  ParentBackdropImageTags?: string[];
  ParentId?: string;
  ParentTitle?: string;
  SeriesId?: string;
  SeriesName?: string;
  SeasonId?: string;
  SeasonName?: string;
  IndexNumber?: number;
  ParentIndexNumber?: number;
  Genres?: string[];
  People?: Person[];
  MediaSources?: MediaSource[];
  UserData?: UserItemData;
  ImageTags?: Record<string, string>;
  ProviderIds?: Record<string, string>;
  Status?: string;
  Taglines?: string[];
  Studios?: NameIdPair[];
}

export interface Person {
  Name: string;
  Id: string;
  Role?: string;
  Type: string;
  PrimaryImageTag?: string;
  ImageTags?: Record<string, string>;
}

export interface MediaSource {
  Id: string;
  Protocol: string;
  Path: string;
  Container: string;
  Size: number;
  RunTimeTicks: number;
  MediaStreams: MediaStream[];
  SupportsTranscoding: boolean;
  DefaultAudioStreamIndex?: number;
  DefaultSubtitleStreamIndex?: number;
}

export interface PlaybackInfoResponse {
  MediaSources: MediaSource[];
  PlaySessionId?: string;
  ErrorCode?: string;
}

export interface MediaStream {
  Index?: number;
  Codec: string;
  Type: string;
  Language?: string;
  Title?: string;
  DisplayTitle: string;
  Width?: number;
  Height?: number;
  Channels?: number;
  BitRate?: number;
  IsDefault: boolean;
  IsForced: boolean;
  IsExternal?: boolean;
}

export interface UserItemData {
  PlaybackPositionTicks: number;
  PlayCount: number;
  IsFavorite: boolean;
  Played: boolean;
  LastPlayedDate?: string;
  PlayedPercentage?: number;
}

export interface NameIdPair {
  Name: string;
  Id: string;
}

export interface QueryResult<T> {
  Items: T[];
  TotalRecordCount: number;
}

export interface User {
  Id: string;
  Name: string;
  ServerId: string;
  HasPassword: boolean;
  PrimaryImageTag?: string;
  Policy: UserPolicy;
  Configuration: UserConfiguration;
}

export interface UserPolicy {
  IsAdministrator: boolean;
  EnableContentDeletion: boolean;
  EnableMediaPlayback: boolean;
  EnableAudioPlaybackTranscoding: boolean;
  EnableVideoPlaybackTranscoding: boolean;
}

export interface UserConfiguration {
  AudioLanguagePreference?: string;
  CastReceiverId?: string;
  EnableNextEpisodeAutoPlay: boolean;
  DisplayCollectionsView: boolean;
  DisplayMissingEpisodes?: boolean;
  EnableLocalPassword?: boolean;
  HidePlayedInLatest?: boolean;
  OrderedViews: string[];
  GroupedFolders?: string[];
  LatestItemsExcludes?: string[];
  MyMediaExcludes?: string[];
  PlayDefaultAudioTrack?: boolean;
  RememberAudioSelections?: boolean;
  RememberSubtitleSelections?: boolean;
  SubtitleLanguagePreference?: string;
  SubtitleMode?: string;
}

export interface MediaSegment {
  Id: string;
  ItemId: string;
  StartTicks: number;
  EndTicks: number;
  Type: string;
}

export interface DisplayPreferences {
  Id: string;
  ViewType?: string;
  SortBy?: string;
  IndexBy?: string;
  RememberIndexing: boolean;
  PrimaryImageHeight: number;
  PrimaryImageWidth: number;
  CustomPrefs: Record<string, string>;
  ScrollDirection: number;
  ShowBackdrop: boolean;
  RememberSorting: boolean;
  SortOrder: number;
  ShowSidebar: boolean;
  Client?: string;
}

export interface IngestionSummary {
  Running: number;
  Completed: number;
  Failed: number;
  Preview: number;
  Total: number;
  ApplyTotal: number;
  TerminalTotal: number;
  PreviewOnlyTotal: number;
  LatestStarted?: string;
  LatestFinished?: string;
}

export interface IngestionJob {
  JobId: string;
  SourcePath: string;
  DetectedTitle: string;
  MatchedTitle: string;
  Status: string;
  FailureReason?: string;
  MediaType: string;
  TmdbId: number;
  ItemId: string;
  DestinationPath: string;
}

export interface UserProfileUpdateRequest {
  Name: string;
}

export interface UserPasswordChangeRequest {
  CurrentPassword?: string;
  NewPassword: string;
}
