import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Check, ChevronLeft, ChevronRight, Play } from 'lucide-react';
import useEmblaCarousel from 'embla-carousel-react';
import { Link } from 'react-router-dom';
import { useShowEpisodes, useShowSeasons, useTogglePlayed } from '@/lib/api/hooks';
import type { BaseItem } from '@/lib/api/types';
import { getBackdropUrl, getThumbUrl } from '@/lib/utils/image';
import { buildWatchPath } from '@/lib/utils/player';
import { compareEpisodes } from '@/lib/utils/sort';
import { InternalPreviewVideo } from './InternalPreviewVideo';

interface EpisodeBrowserProps {
  seriesId: string;
  seriesName?: string;
  currentEpisodeId?: string;
  compact?: boolean;
  onEpisodeSelect?: () => void;
  replaceNavigation?: boolean;
}

interface EpisodeGroup {
  key: string;
  label: string;
  seasonNumber: number;
  episodes: BaseItem[];
}

function isGenericSeasonName(name?: string) {
  if (!name) {
    return true;
  }

  const normalized = name.trim().toLowerCase();
  return normalized === ''
    || normalized === 'season'
    || normalized === 'temporada'
    || normalized.startsWith('season ')
    || normalized.startsWith('temporada ');
}

function formatEpisodeLabel(episode: BaseItem) {
  const season = episode.ParentIndexNumber ?? 1;
  const episodeNumber = episode.IndexNumber ?? 1;
  return `S${String(season).padStart(2, '0')}E${String(episodeNumber).padStart(2, '0')}`;
}

function buildEpisodeGroups(seasons: BaseItem[], episodes: BaseItem[]) {
  const sortedEpisodes = [...episodes].sort(compareEpisodes);
  const seasonLookup = new Map<string, BaseItem>();
  seasons.forEach((season) => seasonLookup.set(season.Id, season));

  const groups = new Map<string, EpisodeGroup>();
  for (const episode of sortedEpisodes) {
    const seasonNumber = episode.ParentIndexNumber ?? 1;
    const seasonKey = episode.SeasonId || `season-number:${seasonNumber}`;
    const season = episode.SeasonId ? seasonLookup.get(episode.SeasonId) : undefined;
    const label = season?.Name && !isGenericSeasonName(season.Name)
      ? season.Name
      : `Temporada ${season?.IndexNumber ?? seasonNumber}`;

    if (!groups.has(seasonKey)) {
      groups.set(seasonKey, {
        key: seasonKey,
        label,
        seasonNumber: season?.IndexNumber ?? seasonNumber,
        episodes: [],
      });
    }

    groups.get(seasonKey)?.episodes.push(episode);
  }

  if (groups.size === 0) {
    groups.set('season-number:1', {
      key: 'season-number:1',
      label: 'Temporada 1',
      seasonNumber: 1,
      episodes: [],
    });
  }

  return [...groups.values()].sort((left, right) => left.seasonNumber - right.seasonNumber);
}

function toItemArray(items: BaseItem[] | null | undefined) {
  return Array.isArray(items) ? items : [];
}

function resolveEpisodeArtwork(episode: BaseItem, width: number) {
  if (episode.ImageTags?.Thumb) {
    return getThumbUrl(episode.Id, episode.ImageTags.Thumb, width);
  }

  const backdropTag = episode.BackdropImageTags?.[0] || episode.ParentBackdropImageTags?.[0];
  if (backdropTag) {
    return getBackdropUrl(episode.SeriesId || episode.Id, backdropTag, 82, width);
  }

  return null;
}

function EpisodeCard({
  episode,
  compact = false,
  currentEpisodeId,
  onEpisodeSelect,
  replaceNavigation = false,
}: {
  episode: BaseItem;
  compact?: boolean;
  currentEpisodeId?: string;
  onEpisodeSelect?: () => void;
  replaceNavigation?: boolean;
}) {
  const [hovered, setHovered] = useState(false);
  const [playedOverride, setPlayedOverride] = useState<{ episodeId: string; value: boolean } | null>(null);
  const isCurrent = episode.Id === currentEpisodeId;
  const togglePlayed = useTogglePlayed(episode.Id);
  const cachedPlayed = episode.UserData?.Played ?? false;
  const playedOverrideValue = playedOverride?.episodeId === episode.Id ? playedOverride.value : null;
  const isPlayed = playedOverrideValue ?? cachedPlayed;
  const artworkUrl = resolveEpisodeArtwork(episode, compact ? 640 : 960);
  const progress = Math.max(
    0,
    Math.min(
      100,
      playedOverrideValue === null
        ? episode.UserData?.PlayedPercentage ?? 0
        : playedOverrideValue
          ? 100
          : 0,
    ),
  );
  const watchPath = buildWatchPath(episode);
  const watchLabel = progress > 0 && progress < 100 ? 'Resume' : 'Play';

  if (compact) {
    return (
      <div
        className={`flex items-stretch gap-3 rounded-[1.5rem] border px-3 py-3 transition-colors ${
          isCurrent
            ? 'border-netflix-red/36 bg-netflix-red/8'
            : 'border-white/8 bg-white/[0.03] hover:border-white/16 hover:bg-white/[0.05]'
        }`}
      >
        <Link
          to={watchPath}
          replace={replaceNavigation}
          state={{ autoplay: true, itemId: episode.Id }}
          onClick={onEpisodeSelect}
          className="group flex min-w-0 flex-1 gap-3"
          onMouseEnter={() => setHovered(true)}
          onMouseLeave={() => setHovered(false)}
        >
          <div className="relative h-[99px] w-[176px] flex-none overflow-hidden rounded-[1rem] bg-netflix-dark">
            {artworkUrl ? (
              <img src={artworkUrl} alt={episode.Name} className="h-full w-full object-cover" loading="lazy" />
            ) : (
              <div className="flex h-full w-full items-center justify-center bg-netflix-dark text-xs text-white/45">
                Episódio
              </div>
            )}
            <InternalPreviewVideo item={episode} active={hovered} delayMs={140} />
            <div className="absolute inset-0 bg-gradient-to-t from-black/82 via-transparent to-transparent" />
            <div className="absolute left-2 top-2 rounded-lg border border-white/10 bg-black/58 px-2 py-1 text-[10px] font-semibold uppercase tracking-[0.16em] text-white/80">
              {formatEpisodeLabel(episode)}
            </div>
            {progress > 0 && progress < 100 && (
              <div className="absolute bottom-0 left-0 right-0 h-1 bg-white/10">
                <div className="h-full bg-netflix-red" style={{ width: `${progress}%` }} />
              </div>
            )}
          </div>

          <div className="min-w-0 flex-1 py-1 pr-1">
            <p className="line-clamp-1 text-sm font-semibold text-white">{episode.Name}</p>
            {episode.Overview && (
              <p className="mt-1 line-clamp-2 text-xs leading-5 text-white/52">{episode.Overview}</p>
            )}
          </div>
        </Link>

        <button
          type="button"
          onClick={() => {
            const nextValue = !isPlayed;
            setPlayedOverride({ episodeId: episode.Id, value: nextValue });
            togglePlayed.mutate(nextValue, {
              onError: () => {
                setPlayedOverride((current) => (current?.episodeId === episode.Id ? null : current));
              },
              onSuccess: () => {
                setPlayedOverride((current) => (current?.episodeId === episode.Id ? null : current));
              },
            });
          }}
          disabled={togglePlayed.isPending}
          className={`flex h-10 w-10 flex-none items-center justify-center self-center rounded-[0.95rem] border transition-colors ${
            isPlayed
              ? 'border-netflix-red/35 bg-netflix-red/18 text-netflix-red'
              : 'border-white/10 bg-white/[0.05] text-white/72 hover:bg-white/[0.1]'
          } ${togglePlayed.isPending ? 'cursor-wait opacity-70' : ''}`}
          aria-label={isPlayed ? 'Marcar como não assistido' : 'Marcar como assistido'}
        >
          <Check className="h-4 w-4" />
        </button>
      </div>
    );
  }

  return (
    <article
      className={`group flex w-[20.5rem] flex-none flex-col overflow-hidden rounded-[1.45rem] border transition-colors xl:w-[22rem] ${
        isCurrent
          ? 'border-netflix-red/36 bg-netflix-red/8'
          : 'border-white/8 bg-white/[0.03] hover:border-white/16 hover:bg-white/[0.05]'
      }`}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
    >
      <Link
        to={watchPath}
        replace={replaceNavigation}
        state={{ autoplay: true, itemId: episode.Id }}
        onClick={onEpisodeSelect}
        className="block"
      >
        <div className="relative aspect-video overflow-hidden bg-netflix-dark">
          {artworkUrl ? (
            <img src={artworkUrl} alt={episode.Name} className="h-full w-full object-cover" loading="lazy" />
          ) : (
            <div className="flex h-full w-full items-center justify-center bg-netflix-dark text-sm text-white/45">
              Episódio
            </div>
          )}
          <InternalPreviewVideo item={episode} active={hovered} delayMs={180} />
          <div className="absolute inset-0 bg-gradient-to-t from-black/84 via-black/15 to-transparent" />
          <div className="absolute left-3 top-3 rounded-xl border border-white/10 bg-black/62 px-2.5 py-1 text-[10px] font-semibold uppercase tracking-[0.16em] text-white/84">
            {formatEpisodeLabel(episode)}
          </div>
          <div className="absolute bottom-3 right-3 flex h-10 w-10 items-center justify-center rounded-[0.9rem] border border-white/18 bg-black/48 text-white shadow-lg backdrop-blur-sm transition-transform duration-300 group-hover:scale-[1.03]">
            <Play className="h-4 w-4 fill-current" />
          </div>
          {progress > 0 && progress < 100 && (
            <div className="absolute bottom-0 left-0 right-0 h-1 bg-white/10">
              <div className="h-full bg-netflix-red" style={{ width: `${progress}%` }} />
            </div>
          )}
        </div>
      </Link>

      <div className="flex flex-1 flex-col gap-2 px-4 pb-3.5 pt-3">
        <Link
          to={watchPath}
          replace={replaceNavigation}
          state={{ autoplay: true, itemId: episode.Id }}
          onClick={onEpisodeSelect}
          className="line-clamp-2 text-[0.95rem] font-semibold leading-6 text-white transition-colors hover:text-white/78"
        >
          {episode.Name}
        </Link>
        {episode.Overview && (
          <p className="line-clamp-1 text-sm leading-5 text-white/50">{episode.Overview}</p>
        )}

        <div className="mt-auto flex items-center justify-between gap-2 pt-0.5">
          <Link
            to={watchPath}
            replace={replaceNavigation}
            state={{ autoplay: true, itemId: episode.Id }}
            onClick={onEpisodeSelect}
            className="inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/[0.06] px-3.5 py-2 text-xs font-semibold text-white transition-colors hover:bg-white/[0.12]"
          >
            <Play className="h-3.5 w-3.5 fill-current" />
            {watchLabel}
          </Link>

          <button
            type="button"
            onClick={() => {
              const nextValue = !isPlayed;
              setPlayedOverride({ episodeId: episode.Id, value: nextValue });
              togglePlayed.mutate(nextValue, {
                onError: () => {
                  setPlayedOverride((current) => (current?.episodeId === episode.Id ? null : current));
                },
                onSuccess: () => {
                  setPlayedOverride((current) => (current?.episodeId === episode.Id ? null : current));
                },
              });
            }}
            disabled={togglePlayed.isPending}
            className={`inline-flex h-9 min-w-9 items-center justify-center gap-1.5 rounded-full border px-3 transition-colors ${
              isPlayed
                ? 'border-netflix-red/32 bg-netflix-red/16 text-netflix-red hover:bg-netflix-red/22'
                : 'border-white/10 bg-white/[0.05] text-white/72 hover:bg-white/[0.1]'
            } ${togglePlayed.isPending ? 'cursor-wait opacity-70' : ''}`}
            aria-label={isPlayed ? 'Marcar como não assistido' : 'Marcar como assistido'}
            title={isPlayed ? 'Marcar como não assistido' : 'Marcar como assistido'}
          >
            <Check className="h-4 w-4" />
            {isPlayed ? <span className="text-[10px] font-semibold uppercase tracking-[0.14em]">Assistido</span> : null}
          </button>
        </div>
      </div>
    </article>
  );
}

export function EpisodeBrowser({
  seriesId,
  seriesName,
  currentEpisodeId,
  compact = false,
  onEpisodeSelect,
  replaceNavigation = false,
}: EpisodeBrowserProps) {
  const [emblaRef, emblaApi] = useEmblaCarousel({
    align: 'start',
    containScroll: 'trimSnaps',
    dragFree: false,
    skipSnaps: false,
  });
  const { data: seasonsData } = useShowSeasons(seriesId, 60);
  const { data: episodesData, isLoading } = useShowEpisodes(seriesId, 2000);
  const seasonItems = toItemArray(seasonsData?.Items);
  const episodeItems = toItemArray(episodesData?.Items);
  const groups = useMemo(
    () => buildEpisodeGroups(seasonItems, episodeItems),
    [episodeItems, seasonItems],
  );
  const [manualGroupKey, setManualGroupKey] = useState<string | null>(null);
  const currentGroupKey = useMemo(
    () => groups.find((group) => group.episodes.some((episode) => episode.Id === currentEpisodeId))?.key ?? groups[0]?.key ?? null,
    [currentEpisodeId, groups],
  );
  const activeGroupKey = manualGroupKey && groups.some((group) => group.key === manualGroupKey)
    ? manualGroupKey
    : currentGroupKey;
  const activeGroup = groups.find((group) => group.key === activeGroupKey) ?? groups[0];
  const activeGroupIndex = activeGroup ? groups.findIndex((group) => group.key === activeGroup.key) : -1;
  const [canScrollPrev, setCanScrollPrev] = useState(false);
  const [canScrollNext, setCanScrollNext] = useState(false);
  const groupTransitionDirectionRef = useRef<'prev' | 'next' | null>(null);
  const canBrowsePrev = !compact && (canScrollPrev || activeGroupIndex > 0);
  const canBrowseNext = !compact && (canScrollNext || activeGroupIndex < groups.length - 1);

  const getEmblaPositionState = useCallback(() => {
    if (!emblaApi) {
      return { atStart: true, atEnd: true };
    }

    const snaps = emblaApi.scrollSnapList();
    if (snaps.length <= 1) {
      return { atStart: true, atEnd: true };
    }

    const currentSnap = emblaApi.selectedScrollSnap();
    return {
      atStart: currentSnap <= 0,
      atEnd: currentSnap >= snaps.length - 1,
    };
  }, [emblaApi]);

  const handleBrowsePrev = useCallback(() => {
    if (compact) {
      return;
    }

    const positionState = getEmblaPositionState();
    if (emblaApi && !positionState.atStart) {
      emblaApi.scrollPrev();
      return;
    }

    if (activeGroupIndex > 0) {
      groupTransitionDirectionRef.current = 'prev';
      setManualGroupKey(groups[activeGroupIndex - 1]?.key ?? null);
    }
  }, [activeGroupIndex, compact, emblaApi, getEmblaPositionState, groups]);

  const handleBrowseNext = useCallback(() => {
    if (compact) {
      return;
    }

    const positionState = getEmblaPositionState();
    if (emblaApi && !positionState.atEnd) {
      emblaApi.scrollNext();
      return;
    }

    if (activeGroupIndex >= 0 && activeGroupIndex < groups.length - 1) {
      groupTransitionDirectionRef.current = 'next';
      setManualGroupKey(groups[activeGroupIndex + 1]?.key ?? null);
    }
  }, [activeGroupIndex, compact, emblaApi, getEmblaPositionState, groups]);

  useEffect(() => {
    if (compact || !emblaApi) {
      return undefined;
    }

    const syncScrollState = () => {
      const positionState = getEmblaPositionState();
      setCanScrollPrev(!positionState.atStart);
      setCanScrollNext(!positionState.atEnd);
    };

    syncScrollState();
    emblaApi.on('select', syncScrollState);
    emblaApi.on('reInit', syncScrollState);

    return () => {
      emblaApi.off('select', syncScrollState);
      emblaApi.off('reInit', syncScrollState);
    };
  }, [compact, emblaApi, getEmblaPositionState]);

  useLayoutEffect(() => {
    if (compact || !emblaApi) {
      return;
    }

    const snaps = emblaApi.scrollSnapList();
    if (groupTransitionDirectionRef.current === 'prev') {
      emblaApi.scrollTo(Math.max(snaps.length - 1, 0), true);
    } else {
      emblaApi.scrollTo(0, true);
    }
    groupTransitionDirectionRef.current = null;
  }, [activeGroup?.key, compact, emblaApi]);

  if (isLoading) {
    return (
      <div className="flex justify-center py-10">
        <div className="h-7 w-7 animate-spin rounded-full border-2 border-netflix-red border-t-transparent" />
      </div>
    );
  }

  if (!activeGroup || activeGroup.episodes.length === 0) {
    return null;
  }

  return (
    <section className={compact ? 'flex h-full min-h-0 flex-col px-4 pb-4 pt-6' : 'relative group/row mb-8 md:mb-12'}>
      <div className={compact ? 'mb-5 px-1' : 'mb-5 px-4 pt-4 md:px-12 md:pt-5'}>
        <div>
          <h2 className={compact ? 'text-lg font-semibold text-white' : 'text-2xl font-semibold text-white'}>
            Episódios
          </h2>
          {seriesName && (
            <p className="mt-1 text-sm text-white/45">
              {seriesName}
            </p>
          )}
        </div>

      </div>

      <div className={`mb-4 flex gap-2 overflow-x-auto pb-2 ${compact ? 'row-scroll px-1' : 'row-scroll px-4 md:px-12'}`}>
        {groups.map((group) => (
          <button
            key={group.key}
            type="button"
            onClick={() => setManualGroupKey(group.key)}
            className={`rounded-xl px-4 py-2 text-sm font-medium transition-colors ${
              group.key === activeGroup.key
                ? 'bg-white text-black'
                : 'bg-white/[0.06] text-white/78 hover:bg-white/[0.12]'
            }`}
          >
            {group.label}
          </button>
        ))}
      </div>

      {compact ? (
        <div className="panel-scrollbar flex-1 overflow-y-auto pr-1">
          <div className="space-y-3 px-1 pb-1">
            {activeGroup.episodes.map((episode) => (
              <EpisodeCard
                key={episode.Id}
                episode={episode}
                compact
                currentEpisodeId={currentEpisodeId}
                onEpisodeSelect={onEpisodeSelect}
                replaceNavigation={replaceNavigation}
              />
            ))}
          </div>
        </div>
      ) : (
        <div className="relative">
          <button
            type="button"
            onClick={handleBrowsePrev}
            disabled={!canBrowsePrev}
            className={`absolute left-0 top-0 bottom-2 z-10 flex w-10 items-center justify-center bg-netflix-black/70 transition-opacity md:w-12 ${
              canBrowsePrev
                ? 'opacity-0 group-hover/row:opacity-100 hover:bg-netflix-black/90'
                : 'pointer-events-none cursor-default opacity-0'
            }`}
            aria-label="Episódio anterior"
          >
            <ChevronLeft className="h-6 w-6" />
          </button>

          <div ref={emblaRef} className="overflow-hidden row-scroll pb-2 pl-4 md:pl-12">
            <div className="flex gap-4">
              {activeGroup.episodes.map((episode) => (
                <EpisodeCard
                  key={episode.Id}
                  episode={episode}
                  currentEpisodeId={currentEpisodeId}
                  onEpisodeSelect={onEpisodeSelect}
                  replaceNavigation={replaceNavigation}
                />
              ))}
            </div>
          </div>

          <button
            type="button"
            onClick={handleBrowseNext}
            disabled={!canBrowseNext}
            className={`absolute right-0 top-0 bottom-2 z-10 flex w-10 items-center justify-center bg-netflix-black/70 transition-opacity md:w-12 ${
              canBrowseNext
                ? 'opacity-0 group-hover/row:opacity-100 hover:bg-netflix-black/90'
                : 'pointer-events-none cursor-default opacity-0'
            }`}
            aria-label="Next episode"
          >
            <ChevronRight className="h-6 w-6" />
          </button>
        </div>
      )}
    </section>
  );
}
