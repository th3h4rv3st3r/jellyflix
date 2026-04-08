import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { api } from './client';
import type {
  BaseItem,
  DisplayPreferences,
  User,
  QueryResult,
  MediaSegment,
  IngestionSummary,
  IngestionJob,
  PlaybackInfoResponse,
  UserItemData,
} from './types';
import { persistStoredUser, readAuthSession, setStoredAccessToken } from '@/lib/auth/session';
import { removeSavedProfile, upsertSavedProfile } from '@/lib/utils/profiles';

export const WEB_CLIENT_ID = 'jellyflix-web';
export const PLAYER_DISPLAY_PREFERENCES_ID = 'jellyflix-player';

interface LatestItemsParams {
  IncludeItemTypes?: string;
  Limit?: number;
  ParentId?: string;
}

interface HomeSectionLike {
  Items: BaseItem[];
}

interface HomeResponseLike {
  Sections: HomeSectionLike[];
}

function isBaseItem(value: unknown): value is BaseItem {
  return typeof value === 'object' && value !== null && 'Id' in value && 'Type' in value;
}

function isQueryResult(value: unknown): value is QueryResult<BaseItem> {
  return typeof value === 'object' && value !== null && 'Items' in value && Array.isArray((value as QueryResult<BaseItem>).Items);
}

function isHomeResponse(value: unknown): value is HomeResponseLike {
  return typeof value === 'object'
    && value !== null
    && 'Sections' in value
    && Array.isArray((value as HomeResponseLike).Sections);
}

function isBaseItemArray(value: unknown): value is BaseItem[] {
  return Array.isArray(value) && value.every((entry) => isBaseItem(entry));
}

function mergeUserData(current: UserItemData | undefined, next: Partial<UserItemData>): UserItemData {
  return {
    PlaybackPositionTicks: current?.PlaybackPositionTicks ?? 0,
    PlayCount: current?.PlayCount ?? 0,
    IsFavorite: current?.IsFavorite ?? false,
    Played: current?.Played ?? false,
    LastPlayedDate: current?.LastPlayedDate,
    PlayedPercentage: current?.PlayedPercentage,
    ...next,
  };
}

function patchItems(items: BaseItem[], itemId: string, patch: (current: UserItemData | undefined) => UserItemData): BaseItem[] {
  let changed = false;
  const nextItems = items.map((item) => {
    if (item.Id !== itemId) {
      return item;
    }
    changed = true;
    return {
      ...item,
      UserData: patch(item.UserData),
    };
  });
  return changed ? nextItems : items;
}

const MEDIA_QUERY_KEYS = [
  ['item'],
  ['items'],
  ['show'],
  ['resume'],
  ['watchlist'],
  ['recommendations'],
  ['trending'],
  ['nextup'],
  ['similar'],
  ['search'],
  ['home'],
] as const;

function patchCachedUserData(queryClient: QueryClient, itemId: string, patch: (current: UserItemData | undefined) => UserItemData) {
  for (const key of MEDIA_QUERY_KEYS) {
    queryClient.setQueriesData({ queryKey: key }, (current: unknown) => {
      if (!current) {
        return current;
      }
      if (isBaseItemArray(current)) {
        return patchItems(current, itemId, patch);
      }
      if (isBaseItem(current)) {
        if (current.Id !== itemId) {
          return current;
        }
        return {
          ...current,
          UserData: patch(current.UserData),
        };
      }
      if (isQueryResult(current)) {
        return {
          ...current,
          Items: patchItems(current.Items, itemId, patch),
        };
      }
      if (isHomeResponse(current)) {
        return {
          ...current,
          Sections: current.Sections.map((section) => ({
            ...section,
            Items: patchItems(section.Items, itemId, patch),
          })),
        };
      }
      return current;
    });
  }
}

function readCachedBaseItem(queryClient: QueryClient, itemId: string): BaseItem | undefined {
  for (const key of MEDIA_QUERY_KEYS) {
    const current = queryClient.getQueryData<unknown>(key);
    if (!current) {
      continue;
    }

    if (isBaseItemArray(current)) {
      const match = current.find((item) => item.Id === itemId);
      if (match) {
        return match;
      }
      continue;
    }

    if (isBaseItem(current)) {
      if (current.Id === itemId) {
        return current;
      }
      continue;
    }

    if (isQueryResult(current)) {
      const match = current.Items.find((item) => item.Id === itemId);
      if (match) {
        return match;
      }
      continue;
    }

    if (isHomeResponse(current)) {
      for (const section of current.Sections) {
        const match = section.Items.find((item) => item.Id === itemId);
        if (match) {
          return match;
        }
      }
    }
  }

  return undefined;
}

function sortWatchlistItems(items: BaseItem[]): BaseItem[] {
  return [...items].sort((left, right) => left.Name.localeCompare(right.Name, 'pt-BR', { sensitivity: 'base' }));
}

function hasResumeState(item: BaseItem | undefined) {
  if (!item?.UserData) {
    return false;
  }
  const percentage = item.UserData.PlayedPercentage ?? 0;
  return percentage > 0 && percentage < 100 && !item.UserData.Played;
}

function calculatePlayedPercentage(positionTicks: number, runtimeTicks?: number) {
  if (!runtimeTicks || runtimeTicks <= 0 || positionTicks <= 0) {
    return 0;
  }
  return Math.max(0, Math.min(100, (positionTicks / runtimeTicks) * 100));
}

function qualifiesForResume(positionTicks: number, runtimeTicks?: number) {
  if (!runtimeTicks || runtimeTicks <= 0) {
    return false;
  }
  if (positionTicks < 5 * 10_000_000) {
    return false;
  }
  const percentage = calculatePlayedPercentage(positionTicks, runtimeTicks);
  return percentage >= 0.1 && percentage < 95;
}

function patchWatchlistQueries(
  queryClient: QueryClient,
  itemId: string,
  shouldInclude: boolean,
  itemTemplate?: BaseItem,
) {
  queryClient.setQueriesData({ queryKey: ['watchlist'] }, (current: unknown) => {
    if (!isQueryResult(current)) {
      return current;
    }

    const withoutTarget = current.Items.filter((item) => item.Id !== itemId);
    const nextItems = shouldInclude && itemTemplate
      ? sortWatchlistItems([itemTemplate, ...withoutTarget])
      : withoutTarget;

    return {
      ...current,
      Items: nextItems,
      TotalRecordCount: nextItems.length,
    };
  });
}

function patchResumeQueries(
  queryClient: QueryClient,
  itemId: string,
  shouldInclude: boolean,
  itemTemplate?: BaseItem,
) {
  queryClient.setQueriesData({ queryKey: ['resume'] }, (current: unknown) => {
    if (!isQueryResult(current)) {
      return current;
    }

    const withoutTarget = current.Items.filter((item) => item.Id !== itemId);
    const nextItems = shouldInclude && itemTemplate && hasResumeState(itemTemplate)
      ? [itemTemplate, ...withoutTarget]
      : withoutTarget;

    return {
      ...current,
      Items: nextItems,
      TotalRecordCount: nextItems.length,
    };
  });
}

function invalidateMediaStateQueries(queryClient: QueryClient) {
  queryClient.invalidateQueries({ queryKey: ['item'] });
  queryClient.invalidateQueries({ queryKey: ['items'] });
  queryClient.invalidateQueries({ queryKey: ['show'] });
  queryClient.invalidateQueries({ queryKey: ['watchlist'] });
  queryClient.invalidateQueries({ queryKey: ['recommendations'] });
  queryClient.invalidateQueries({ queryKey: ['resume'] });
  queryClient.invalidateQueries({ queryKey: ['trending'] });
  queryClient.invalidateQueries({ queryKey: ['nextup'] });
  queryClient.invalidateQueries({ queryKey: ['similar'] });
  queryClient.invalidateQueries({ queryKey: ['search'] });
}

function invalidateCurrentUserQueries(queryClient: QueryClient) {
  queryClient.invalidateQueries({ queryKey: ['user'] });
  queryClient.invalidateQueries({ queryKey: ['users'] });
  queryClient.invalidateQueries({ queryKey: ['admin', 'users'] });
}

async function cancelPlaybackStateQueries(queryClient: QueryClient) {
  await Promise.all([
    queryClient.cancelQueries({ queryKey: ['item'] }),
    queryClient.cancelQueries({ queryKey: ['items'] }),
    queryClient.cancelQueries({ queryKey: ['show'] }),
    queryClient.cancelQueries({ queryKey: ['resume'] }),
    queryClient.cancelQueries({ queryKey: ['nextup'] }),
  ]);
}

async function cancelFavoriteStateQueries(queryClient: QueryClient) {
  await Promise.all([
    queryClient.cancelQueries({ queryKey: ['item'] }),
    queryClient.cancelQueries({ queryKey: ['items'] }),
    queryClient.cancelQueries({ queryKey: ['show'] }),
    queryClient.cancelQueries({ queryKey: ['watchlist'] }),
    queryClient.cancelQueries({ queryKey: ['recommendations'] }),
    queryClient.cancelQueries({ queryKey: ['similar'] }),
    queryClient.cancelQueries({ queryKey: ['search'] }),
    queryClient.cancelQueries({ queryKey: ['trending'] }),
  ]);
}

async function cancelPlayedStateQueries(queryClient: QueryClient) {
  await Promise.all([
    queryClient.cancelQueries({ queryKey: ['item'] }),
    queryClient.cancelQueries({ queryKey: ['items'] }),
    queryClient.cancelQueries({ queryKey: ['show'] }),
    queryClient.cancelQueries({ queryKey: ['resume'] }),
    queryClient.cancelQueries({ queryKey: ['nextup'] }),
    queryClient.cancelQueries({ queryKey: ['search'] }),
    queryClient.cancelQueries({ queryKey: ['trending'] }),
    queryClient.cancelQueries({ queryKey: ['recommendations'] }),
    queryClient.cancelQueries({ queryKey: ['similar'] }),
  ]);
}

export function persistCurrentUser(user: User) {
  persistStoredUser({
    userId: user.Id,
    userName: user.Name,
    userImageTag: user.PrimaryImageTag || null,
    isAdmin: user.Policy.IsAdministrator,
  });
  upsertSavedProfile({
    id: user.Id,
    name: user.Name,
    imageTag: user.PrimaryImageTag || undefined,
  });
}

export function useItems(params?: Record<string, string | number | undefined>) {
  return useQuery({
    queryKey: ['items', params],
    queryFn: () => api.get<QueryResult<BaseItem>>('/api/Items', params),
  });
}

export function useUserItems(userId?: string | null, params?: Record<string, string | number | undefined>, enabled = true) {
  return useQuery({
    queryKey: ['users', userId, 'items', params],
    queryFn: () => api.get<QueryResult<BaseItem>>(`/api/Users/${userId}/Items`, params),
    enabled: enabled && !!userId,
  });
}

export function useWatchlistItems(limit = 50) {
  return useQuery({
    queryKey: ['watchlist', limit],
    queryFn: () =>
      api.get<QueryResult<BaseItem>>('/api/Items', {
        Filters: 'IsInWatchlist',
        Recursive: 'true',
        IncludeItemTypes: 'Movie,Series',
        Limit: limit,
        SortBy: 'SortName',
        SortOrder: 'Ascending',
      }),
  });
}

export function useItem(id: string) {
  return useQuery({
    queryKey: ['item', id],
    queryFn: () => api.get<BaseItem>(`/api/Items/${id}`),
    enabled: !!id,
  });
}

export function useLatestItems(params: LatestItemsParams = {}, enabled = true) {
  const { Limit = 20, IncludeItemTypes, ParentId } = params;
  return useQuery({
    queryKey: ['items', 'latest', Limit, IncludeItemTypes, ParentId],
    queryFn: () => api.get<BaseItem[]>('/api/Items/Latest', {
      Limit,
      IncludeItemTypes,
      ParentId,
    }),
    enabled,
  });
}

export function useResumeItems(params?: Record<string, string | number | undefined>) {
  return useQuery({
    queryKey: ['resume', params],
    queryFn: () => api.get<QueryResult<BaseItem>>('/api/UserItems/Resume', params),
  });
}

export function useNextUp(params?: Record<string, string | number | undefined>, enabled = true) {
  return useQuery({
    queryKey: ['nextup', params],
    queryFn: () => api.get<QueryResult<BaseItem>>('/api/Shows/NextUp', params),
    enabled,
  });
}

export function useSimilarItems(id: string) {
  return useQuery({
    queryKey: ['similar', id],
    queryFn: () => api.get<QueryResult<BaseItem>>(`/api/Items/${id}/Similar`),
    enabled: !!id,
  });
}

export function useTrendingItems(limit = 20) {
  return useQuery({
    queryKey: ['trending', limit],
    queryFn: () => api.get<QueryResult<BaseItem>>('/api/Items/Trending', { Limit: limit }),
  });
}

export function useUserRecommendations(userId?: string, limit = 20) {
  return useQuery({
    queryKey: ['recommendations', userId, limit],
    queryFn: () => api.get<QueryResult<BaseItem>>(`/api/Users/${userId}/Recommendations`, { Limit: limit }),
    enabled: !!userId,
  });
}

export function useMediaSegments(id: string) {
  return useQuery({
    queryKey: ['segments', id],
    queryFn: () => api.get<QueryResult<MediaSegment>>(`/api/Items/${id}/MediaSegments`),
    enabled: !!id,
  });
}

export function usePlaybackInfo(id: string) {
  return useQuery({
    queryKey: ['playback-info', id],
    queryFn: () => api.get<PlaybackInfoResponse>(`/api/Items/${id}/PlaybackInfo`),
    enabled: !!id,
  });
}

export function useSearch(query: string, includeTypes?: string, limit = 20) {
  return useQuery({
    queryKey: ['search', query, includeTypes, limit],
    queryFn: () =>
      api.get<QueryResult<BaseItem>>('/api/Items', {
        SearchTerm: query,
        IncludeItemTypes: includeTypes ?? 'Movie,Series',
        Limit: limit,
        Recursive: 'true',
      }),
    enabled: query.length >= 2,
  });
}

export function useShowSeasons(seriesId?: string, limit = 50) {
  return useQuery({
    queryKey: ['show', 'seasons', seriesId, limit],
    queryFn: () => api.get<QueryResult<BaseItem>>(`/api/Shows/${seriesId}/Seasons`, { Limit: limit }),
    enabled: !!seriesId,
  });
}

export function useShowEpisodes(seriesId?: string, limit = 2000) {
  return useQuery({
    queryKey: ['show', 'episodes', seriesId, limit],
    queryFn: async ({ signal }) => {
      if (!seriesId) {
        return { Items: [], TotalRecordCount: 0 } satisfies QueryResult<BaseItem>;
      }

      const pageSize = 500;
      const items: BaseItem[] = [];
      let totalRecordCount = 0;
      let startIndex = 0;

      while (items.length < limit) {
        if (signal.aborted) {
          throw signal.reason;
        }

        let page: QueryResult<BaseItem> | undefined;
        try {
          page = await api.get<QueryResult<BaseItem>>(
            `/api/Shows/${seriesId}/Episodes`,
            {
              Limit: Math.min(pageSize, limit - items.length),
              StartIndex: startIndex,
            },
            { signal },
          );
        } catch (error) {
          if (signal.aborted || items.length === 0) {
            throw error;
          }
          break;
        }

        if (!page || !Array.isArray(page.Items)) {
          break;
        }

        items.push(...page.Items);
        totalRecordCount = page.TotalRecordCount;
        startIndex += page.Items.length;

        if (page.Items.length === 0 || startIndex >= page.TotalRecordCount) {
          break;
        }
      }

      return {
        Items: items,
        TotalRecordCount: totalRecordCount || items.length,
      } satisfies QueryResult<BaseItem>;
    },
    enabled: !!seriesId,
  });
}

export function useUser(userId?: string) {
  return useQuery({
    queryKey: ['user', userId],
    queryFn: () => api.get<User>(`/api/Users/${userId}`),
    enabled: !!userId,
    staleTime: 15000,
  });
}

export function usePublicUsers() {
  return useQuery({
    queryKey: ['users', 'public'],
    queryFn: () => api.get<User[]>('/api/Users/Public'),
  });
}

export function useIngestionSummary() {
  return useQuery({
    queryKey: ['ingestion', 'summary'],
    queryFn: () => api.get<IngestionSummary>('/api/Ingestion/Summary'),
    refetchInterval: 5000,
  });
}

export function useIngestionJobs() {
  return useQuery({
    queryKey: ['ingestion', 'jobs'],
    queryFn: () => api.get<QueryResult<IngestionJob>>('/api/Ingestion/Jobs'),
    refetchInterval: 5000,
  });
}

export function useAuthenticate() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async ({ username, password }: { username: string; password: string }) => {
      const data = await api.post<{ AccessToken: string; User: User }>('/api/Users/AuthenticateByName', {
        Username: username,
        Pw: password,
      });
      setStoredAccessToken(data.AccessToken);
      persistCurrentUser(data.User);
      return data;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['user'] });
    },
  });
}

export function useMarkPlayed() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (itemId: string) =>
      api.post(`/api/UserPlayedItems/${itemId}`),
    onSuccess: () => {
      invalidateMediaStateQueries(queryClient);
    },
  });
}

export function useMarkUnplayed() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (itemId: string) =>
      api.delete(`/api/UserPlayedItems/${itemId}`),
    onSuccess: () => {
      invalidateMediaStateQueries(queryClient);
    },
  });
}

export function useToggleFavorite(itemId: string, itemSnapshot?: BaseItem) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (desiredFavorite: boolean) => {
      const userId = readAuthSession().userId;
      if (!userId) {
        throw new Error('Session expired');
      }

      if (!desiredFavorite) {
        return api.delete<UserItemData>(`/api/Users/${userId}/PersonalItems/${itemId}`);
      }
      return api.post<UserItemData>(`/api/Users/${userId}/PersonalItems/${itemId}`);
    },
    onMutate: async (desiredFavorite) => {
      await cancelFavoriteStateQueries(queryClient);
      const cachedItem = readCachedBaseItem(queryClient, itemId) ?? itemSnapshot;
      const nextUserData = (current: UserItemData | undefined) => mergeUserData(current, { IsFavorite: desiredFavorite });
      patchCachedUserData(queryClient, itemId, nextUserData);
      patchWatchlistQueries(
        queryClient,
        itemId,
        desiredFavorite,
        cachedItem
          ? {
              ...cachedItem,
              UserData: nextUserData(cachedItem.UserData),
            }
          : undefined,
      );
      return { nextFavorite: desiredFavorite };
    },
    onError: () => {
      queryClient.invalidateQueries({ queryKey: ['item'] });
      queryClient.invalidateQueries({ queryKey: ['items'] });
      queryClient.invalidateQueries({ queryKey: ['watchlist'] });
      queryClient.invalidateQueries({ queryKey: ['search'] });
      queryClient.invalidateQueries({ queryKey: ['trending'] });
      queryClient.invalidateQueries({ queryKey: ['recommendations'] });
      queryClient.invalidateQueries({ queryKey: ['similar'] });
    },
    onSuccess: (userData) => {
      const cachedItem = readCachedBaseItem(queryClient, itemId) ?? itemSnapshot;
      const nextUserData = (current: UserItemData | undefined) => mergeUserData(current, userData);
      patchCachedUserData(queryClient, itemId, nextUserData);
      patchWatchlistQueries(
        queryClient,
        itemId,
        userData.IsFavorite,
        cachedItem
          ? {
              ...cachedItem,
              UserData: nextUserData(cachedItem.UserData),
            }
          : undefined,
      );
      queryClient.invalidateQueries({ queryKey: ['watchlist'] });
      queryClient.invalidateQueries({ queryKey: ['item', itemId] });
      queryClient.invalidateQueries({ queryKey: ['recommendations'] });
      queryClient.invalidateQueries({ queryKey: ['similar'] });
      queryClient.invalidateQueries({ queryKey: ['search'] });
      queryClient.invalidateQueries({ queryKey: ['trending'] });
    },
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: ['watchlist'] });
    },
  });
}

export function useTogglePlayed(itemId: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (desiredPlayed: boolean) => {
      if (!desiredPlayed) {
        return api.delete<UserItemData>(`/api/UserPlayedItems/${itemId}`);
      }
      return api.post<UserItemData>(`/api/UserPlayedItems/${itemId}`);
    },
    onMutate: async (desiredPlayed) => {
      await cancelPlayedStateQueries(queryClient);
      const itemTemplate = readCachedBaseItem(queryClient, itemId);
      const nextTimestamp = desiredPlayed ? new Date().toISOString() : undefined;
      patchCachedUserData(queryClient, itemId, (current) =>
        mergeUserData(current, {
          Played: desiredPlayed,
          PlayCount: desiredPlayed ? Math.max(current?.PlayCount ?? 0, 1) : 0,
          PlaybackPositionTicks: 0,
          PlayedPercentage: desiredPlayed ? 100 : 0,
          LastPlayedDate: nextTimestamp,
        }),
      );
      patchResumeQueries(queryClient, itemId, !desiredPlayed, itemTemplate);
      return { nextPlayed: desiredPlayed };
    },
    onSuccess: (userData) => {
      patchCachedUserData(queryClient, itemId, (current) => mergeUserData(current, userData));
    },
    onError: () => {
      invalidateMediaStateQueries(queryClient);
    },
    onSettled: () => {
      invalidateMediaStateQueries(queryClient);
    },
  });
}

export function useUpdatePlaybackProgress() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      itemId,
      positionTicks,
      audioStreamIndex,
      subtitleStreamIndex,
      isPaused,
      isMuted,
    }: {
      itemId: string;
      positionTicks: number;
      audioStreamIndex?: number;
      subtitleStreamIndex?: number;
      isPaused?: boolean;
      isMuted?: boolean;
    }) =>
      api.post('/api/Sessions/Playing/Progress', {
        ItemId: itemId,
        PositionTicks: positionTicks,
        AudioStreamIndex: audioStreamIndex,
        SubtitleStreamIndex: subtitleStreamIndex,
        IsPaused: isPaused ?? false,
        IsMuted: isMuted ?? false,
        EventName: 'timeupdate',
      }),
    onMutate: async ({ itemId, positionTicks }) => {
      await cancelPlaybackStateQueries(queryClient);

      const itemTemplate = readCachedBaseItem(queryClient, itemId);
      const playedPercentage = calculatePlayedPercentage(positionTicks, itemTemplate?.RunTimeTicks);
      const shouldIncludeInResume = qualifiesForResume(positionTicks, itemTemplate?.RunTimeTicks);
      const lastPlayedDate = new Date().toISOString();
      const completed = playedPercentage >= 95;

      patchCachedUserData(queryClient, itemId, (current) =>
        mergeUserData(current, {
          PlaybackPositionTicks: positionTicks,
          PlayedPercentage: playedPercentage,
          Played: completed,
          LastPlayedDate: lastPlayedDate,
        }),
      );

      if (itemTemplate) {
        patchResumeQueries(
          queryClient,
          itemId,
          shouldIncludeInResume,
          {
            ...itemTemplate,
            UserData: mergeUserData(itemTemplate.UserData, {
              PlaybackPositionTicks: positionTicks,
              PlayedPercentage: playedPercentage,
              Played: completed,
              LastPlayedDate: lastPlayedDate,
            }),
          },
        );
      }

      if (completed) {
        queryClient.invalidateQueries({ queryKey: ['nextup'] });
      }
    },
    onError: () => {
      queryClient.invalidateQueries({ queryKey: ['resume'] });
      queryClient.invalidateQueries({ queryKey: ['item'] });
      queryClient.invalidateQueries({ queryKey: ['items'] });
    },
  });
}

export function useDisplayPreferences(displayPreferencesId: string, userId?: string, client = WEB_CLIENT_ID) {
  return useQuery({
    queryKey: ['display-preferences', userId, displayPreferencesId, client],
    queryFn: () =>
      api.get<DisplayPreferences>(`/api/DisplayPreferences/${displayPreferencesId}`, {
        UserId: userId,
        Client: client,
      }),
    enabled: !!userId && !!displayPreferencesId,
  });
}

export function useUpdateDisplayPreferences(displayPreferencesId: string, userId?: string, client = WEB_CLIENT_ID) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (payload: DisplayPreferences) => {
      if (!userId) {
        throw new Error('Session expired');
      }

      await api.post<void>(`/api/DisplayPreferences/${displayPreferencesId}`, payload, {
        params: {
          UserId: userId,
          Client: client,
        },
        parseAs: 'none',
      });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['display-preferences', userId, displayPreferencesId, client] });
    },
  });
}

export function useUpdateUserProfile(userId?: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async ({ name }: { name: string }) => {
      if (!userId) {
        throw new Error('Session expired');
      }
      return api.post<User>(`/api/Users/${userId}/Profile`, { Name: name });
    },
    onSuccess: (user) => {
      persistCurrentUser(user);
      invalidateCurrentUserQueries(queryClient);
    },
  });
}

export function useUpdateUserConfiguration(userId?: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (payload: User['Configuration']) => {
      if (!userId) {
        throw new Error('Session expired');
      }
      return api.post<User>(`/api/Users/${userId}/Configuration`, payload);
    },
    onSuccess: (user) => {
      if (readAuthSession().userId === user.Id) {
        persistCurrentUser(user);
      }
      invalidateCurrentUserQueries(queryClient);
    },
  });
}

export function useChangePassword(userId?: string) {
  return useMutation({
    mutationFn: async ({ currentPassword, newPassword }: { currentPassword?: string; newPassword: string }) => {
      if (!userId) {
        throw new Error('Session expired');
      }

      await api.post<void>(
        `/api/Users/${userId}/Password`,
        {
          CurrentPassword: currentPassword,
          NewPassword: newPassword,
        },
        { parseAs: 'none' },
      );
    },
  });
}

export function useUploadUserImage(userId?: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (file: File) => {
      if (!userId) {
        throw new Error('Session expired');
      }

      const formData = new FormData();
      formData.append('file', file);
      return api.post<User>(`/api/Users/${userId}/Images/Primary`, formData);
    },
    onSuccess: (user) => {
      if (readAuthSession().userId === user.Id) {
        persistCurrentUser(user);
      }
      invalidateCurrentUserQueries(queryClient);
    },
  });
}

export function useDeleteUserImage(userId?: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async () => {
      if (!userId) {
        throw new Error('Session expired');
      }

      return api.delete<User>(`/api/Users/${userId}/Images/Primary`);
    },
    onSuccess: (user) => {
      if (readAuthSession().userId === user.Id) {
        persistCurrentUser(user);
      }
      invalidateCurrentUserQueries(queryClient);
    },
  });
}

export function useCreateUser() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (payload: { name: string; password: string; isAdministrator: boolean }) =>
      api.post<User>('/api/Users', {
        Name: payload.name,
        Password: payload.password,
        IsAdministrator: payload.isAdministrator,
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['admin', 'users'] });
    },
  });
}

export function useDeleteUser() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (userId: string) => {
      await api.delete<void>(`/api/Users/${userId}`, { parseAs: 'none' });
      removeSavedProfile(userId);
    },
    onSuccess: () => {
      invalidateCurrentUserQueries(queryClient);
    },
  });
}
