import { useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useQueryClient, type QueryClient } from '@tanstack/react-query';
import { Play } from 'lucide-react';
import { api } from '@/lib/api/client';
import { getProgressPercentage } from '@/lib/utils/format';
import { getImageUrl } from '@/lib/utils/image';
import { buildWatchPath } from '@/lib/utils/player';
import type { BaseItem, QueryResult } from '@/lib/api/types';
import { InternalPreviewVideo } from '../media/InternalPreviewVideo';
import { PlayedIndicator } from '../status/PlayedIndicator';

interface MediaCardProps {
  item: BaseItem;
  size?: 'sm' | 'md' | 'lg';
  showProgress?: boolean;
  layout?: 'rail' | 'grid';
}

function buildEpisodeSubtitle(item: BaseItem) {
  const prefix = typeof item.ParentIndexNumber === 'number' && item.ParentIndexNumber > 0
    ? `S${String(item.ParentIndexNumber).padStart(2, '0')}E${String(item.IndexNumber ?? 0).padStart(2, '0')}`
    : typeof item.IndexNumber === 'number' && item.IndexNumber > 0
      ? `EP ${String(item.IndexNumber).padStart(2, '0')}`
      : 'Episódio';

  return `${prefix} · ${item.Name}`;
}

function buildTitleSubtitle(item: BaseItem) {
  if (item.Type === 'Episode') {
    return {
      title: item.SeriesName || item.Name,
      subtitle: buildEpisodeSubtitle(item),
    };
  }

  const metadata: string[] = [];
  const year = item.ProductionYear || (item.PremiereDate ? Number(item.PremiereDate.slice(0, 4)) : undefined);
  if (year) {
    metadata.push(String(year));
  }
  if (item.CommunityRating) {
    metadata.push(`★ ${item.CommunityRating.toFixed(1)}`);
  }

  return {
    title: item.Name,
    subtitle: metadata.join(' · '),
  };
}

function compareSeriesEpisodes(left: BaseItem, right: BaseItem) {
  const leftSeason = left.ParentIndexNumber ?? Number.MAX_SAFE_INTEGER;
  const rightSeason = right.ParentIndexNumber ?? Number.MAX_SAFE_INTEGER;
  if (leftSeason !== rightSeason) {
    return leftSeason - rightSeason;
  }

  const leftEpisode = left.IndexNumber ?? Number.MAX_SAFE_INTEGER;
  const rightEpisode = right.IndexNumber ?? Number.MAX_SAFE_INTEGER;
  if (leftEpisode !== rightEpisode) {
    return leftEpisode - rightEpisode;
  }

  return left.Name.localeCompare(right.Name, 'pt-BR', { sensitivity: 'base' });
}

function resolveSeriesPlayTarget(episodes: BaseItem[]) {
  const safeEpisodes = episodes ?? [];
  const sorted = [...safeEpisodes].sort(compareSeriesEpisodes);
  return sorted.find((episode) => {
    const playedPercentage = episode.UserData?.PlayedPercentage ?? 0;
    return playedPercentage > 0 && !episode.UserData?.Played;
  }) ?? sorted.find((episode) => !episode.UserData?.Played) ?? sorted[0];
}

async function fetchSeriesPlayTarget(queryClient: QueryClient, seriesId: string) {
  const nextUpData = await queryClient.fetchQuery({
    queryKey: ['series-card-play-target', seriesId, 'nextup'],
    staleTime: 30000,
    queryFn: () =>
      api.get<QueryResult<BaseItem>>('/api/Shows/NextUp', {
        SeriesId: seriesId,
        Limit: 1,
        EnableResumable: 1,
        EnableRewatching: 1,
      }),
  });

  const nextUpTarget = nextUpData.Items[0];
  if (nextUpTarget) {
    return nextUpTarget;
  }

  const episodesData = await queryClient.fetchQuery({
    queryKey: ['series-card-play-target', seriesId, 'episodes'],
    staleTime: 30000,
    queryFn: () =>
      api.get<QueryResult<BaseItem>>(`/api/Shows/${seriesId}/Episodes`, {
        Limit: 24,
      }),
  });

  return resolveSeriesPlayTarget(episodesData.Items ?? []);
}

export function MediaCard({ item, size = 'md', showProgress = true, layout = 'rail' }: MediaCardProps) {
  const [hovered, setHovered] = useState(false);
  const [seriesPlayPending, setSeriesPlayPending] = useState(false);
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const isEpisode = item.Type === 'Episode';
  const isSeries = item.Type === 'Series';
  const width = layout === 'grid'
    ? 'w-full'
    : size === 'sm'
      ? 'w-32'
      : size === 'lg'
        ? 'w-72'
        : 'w-48';
  const progress = showProgress ? getProgressPercentage(item.UserData?.PlayedPercentage) : 0;
  const imageItemId = isEpisode && item.SeriesId ? item.SeriesId : item.Id;
  const imageTag = !isEpisode ? item.ImageTags?.Primary : undefined;
  const { title, subtitle } = buildTitleSubtitle(item);
  const detailsTarget = item.SeriesId ? `/details/${item.SeriesId}` : `/details/${item.Id}`;
  const playTarget = isEpisode || item.Type === 'Movie' || item.Type === 'Video'
      ? item
      : undefined;
  const playTargetPath = playTarget ? buildWatchPath(playTarget) : detailsTarget;
  const playTargetState = playTarget
    ? { autoplay: true, itemId: playTarget.Id }
    : undefined;

  const handleSeriesPlay = async () => {
    if (!isSeries || seriesPlayPending) {
      return;
    }

    setSeriesPlayPending(true);
    try {
      const target = await fetchSeriesPlayTarget(queryClient, item.Id);
      if (target) {
        navigate(buildWatchPath(target), {
          state: { autoplay: true, itemId: target.Id },
        });
        return;
      }

      navigate(detailsTarget);
    } catch {
      navigate(detailsTarget);
    } finally {
      setSeriesPlayPending(false);
    }
  };

  return (
    <div
      className={`group/media relative ${layout === 'grid' ? '' : 'flex-none'} ${width} overflow-visible`}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
    >
      <div className="overflow-hidden rounded-[1.15rem] border border-white/6 bg-netflix-card transition-all duration-300 group-hover/media:-translate-y-1 group-hover/media:border-white/14 group-hover/media:shadow-[0_22px_48px_rgba(0,0,0,0.42)]">
        {isSeries ? (
          <div className="relative aspect-[2/3] overflow-hidden bg-netflix-dark">
            {imageItemId ? (
              <img
                src={getImageUrl(imageItemId, 'Primary', imageTag, 80)}
                alt={title}
                loading="lazy"
                decoding="async"
                className="h-full w-full object-cover transition-transform duration-300 group-hover/media:scale-[1.02]"
              />
            ) : (
              <div className="flex h-full w-full items-center justify-center bg-netflix-dark p-4 text-center text-sm text-netflix-gray">
                <span>{title}</span>
              </div>
            )}

            <InternalPreviewVideo key={item.Id} item={item} active={hovered} delayMs={90} withSound />
            <div className="absolute inset-0 bg-gradient-to-t from-black/88 via-black/10 to-transparent" />
            <div className="absolute inset-0 flex items-center justify-center bg-black/0 transition-colors duration-300 group-hover/media:bg-black/18">
              <button
                type="button"
                data-no-player-toggle="true"
                onClick={handleSeriesPlay}
                disabled={seriesPlayPending}
                className={`flex h-14 w-14 items-center justify-center rounded-[1rem] border border-white/20 bg-black/45 text-white shadow-2xl backdrop-blur-sm transition-transform duration-300 group-hover/media:scale-[1.03] ${
                  seriesPlayPending ? 'cursor-wait opacity-70' : ''
                }`}
                aria-label={`Play ${title}`}
                aria-busy={seriesPlayPending}
              >
                <Play className="h-5 w-5 fill-current" />
              </button>
            </div>

            {item.UserData?.Played && (
              <PlayedIndicator
                className="absolute right-3 top-3 z-10 px-2 backdrop-blur-sm"
                iconClassName="h-3.5 w-3.5"
              />
            )}

            {progress > 0 && progress < 100 && (
              <div className="absolute bottom-0 left-0 right-0 h-1 bg-white/10">
                <div className="h-full bg-netflix-red transition-all" style={{ width: `${progress}%` }} />
              </div>
            )}
          </div>
        ) : (
          <Link
            to={playTargetPath}
            state={playTargetState}
            className="block"
          >
            <div className="relative aspect-[2/3] overflow-hidden bg-netflix-dark">
              {imageItemId ? (
                <img
                  src={getImageUrl(imageItemId, 'Primary', imageTag, 80)}
                  alt={title}
                  loading="lazy"
                  decoding="async"
                  className="h-full w-full object-cover transition-transform duration-300 group-hover/media:scale-[1.02]"
                />
              ) : (
                <div className="flex h-full w-full items-center justify-center bg-netflix-dark p-4 text-center text-sm text-netflix-gray">
                  <span>{title}</span>
                </div>
              )}

              <InternalPreviewVideo key={item.Id} item={item} active={hovered} delayMs={90} withSound />
              <div className="absolute inset-0 bg-gradient-to-t from-black/88 via-black/10 to-transparent" />
              <div className="absolute inset-0 flex items-center justify-center bg-black/0 transition-colors duration-300 group-hover/media:bg-black/18">
                <div className="flex h-14 w-14 items-center justify-center rounded-[1rem] border border-white/20 bg-black/45 text-white shadow-2xl backdrop-blur-sm transition-transform duration-300 group-hover/media:scale-[1.03]">
                  <Play className="h-5 w-5 fill-current" />
                </div>
              </div>

              {item.UserData?.Played && (
                <PlayedIndicator
                  className="absolute right-3 top-3 z-10 px-2 backdrop-blur-sm"
                  iconClassName="h-3.5 w-3.5"
                />
              )}

              {progress > 0 && progress < 100 && (
                <div className="absolute bottom-0 left-0 right-0 h-1 bg-white/10">
                  <div className="h-full bg-netflix-red transition-all" style={{ width: `${progress}%` }} />
                </div>
              )}
            </div>
          </Link>
        )}

        <Link
          to={detailsTarget}
          className="block border-t border-white/6 px-3 py-3 transition-colors hover:bg-white/[0.04]"
        >
          <p className="truncate text-sm font-semibold text-white">{title}</p>
          <p className="truncate text-xs text-white/48">{subtitle}</p>
        </Link>
      </div>
    </div>
  );
}
