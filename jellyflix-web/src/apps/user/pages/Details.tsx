import { useState } from 'react';
import { useParams, Link } from 'react-router-dom';
import { Clapperboard, Play, Star } from 'lucide-react';
import { useItem, useNextUp, useShowEpisodes, useSimilarItems } from '@/lib/api/hooks';
import type { BaseItem } from '@/lib/api/types';
import { MediaRow } from '../components/rows/MediaRow';
import { formatRuntime, formatRating, formatYear, getProgressPercentage } from '@/lib/utils/format';
import { getBackdropUrl } from '@/lib/utils/image';
import { buildWatchPath } from '@/lib/utils/player';
import { TitleStateActions } from '../components/actions/TitleStateActions';
import { EpisodeBrowser } from '../components/media/EpisodeBrowser';
import { InternalPreviewVideo } from '../components/media/InternalPreviewVideo';
import { compareEpisodes } from '@/lib/utils/sort';

function toItemArray(items: BaseItem[] | null | undefined) {
  return Array.isArray(items) ? items : [];
}

function toStringArray(values: string[] | null | undefined) {
  return Array.isArray(values) ? values : [];
}

export function Details() {
  const { id } = useParams<{ id: string }>();
  const safeId = id ?? '';
  const { data: item, isLoading } = useItem(safeId);
  const { data: similarData } = useSimilarItems(safeId);
  const [hoveringHero, setHoveringHero] = useState(false);
  const [heroPreviewEnabled, setHeroPreviewEnabled] = useState(true);
  const isSeries = item?.Type === 'Series';
  const { data: nextUpData } = useNextUp(
    isSeries ? { SeriesId: item.Id, Limit: 1, EnableResumable: 1, EnableRewatching: 1 } : undefined,
    isSeries,
  );
  const { data: seriesEpisodes } = useShowEpisodes(isSeries ? item?.Id : undefined, 60);

  if (isLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center">
        <div className="w-8 h-8 border-2 border-netflix-red border-t-transparent rounded-full animate-spin" />
      </div>
    );
  }

  if (!item) {
    return (
      <div className="min-h-screen flex items-center justify-center">
        <p className="text-netflix-gray">Item não encontrado</p>
      </div>
    );
  }

  const backdropUrl = item.BackdropImageTags?.[0]
    ? getBackdropUrl(String(item.Id), item.BackdropImageTags[0], 80, 1920)
    : null;
  const seriesEpisodeItems = toItemArray(seriesEpisodes?.Items);
  const nextUpItems = toItemArray(nextUpData?.Items);
  const similarItems = toItemArray(similarData?.Items);
  const genres = toStringArray(item.Genres);
  const sortedSeriesEpisodes = isSeries ? [...seriesEpisodeItems].sort(compareEpisodes) : [];
  const resumedEpisode = isSeries
    ? sortedSeriesEpisodes.find((episode) => {
        const playedPercentage = episode.UserData?.PlayedPercentage ?? 0;
        return playedPercentage > 0 && !episode.UserData?.Played;
      })
    : undefined;
  const fallbackEpisode = isSeries ? sortedSeriesEpisodes[0] : undefined;
  const playTarget = isSeries ? resumedEpisode ?? nextUpItems[0] ?? fallbackEpisode : item;
  const progress = getProgressPercentage(item.UserData?.PlayedPercentage);
  const playLabel = isSeries
    ? (progress > 0 ? 'Continuar série' : 'Assistir série')
    : item.UserData?.Played
      ? 'Reproduzir novamente'
      : progress > 0
        ? 'Continuar'
        : 'Assistir';
  const hasPlayableTarget = Boolean(playTarget);
  const heroPreviewActive = hoveringHero && heroPreviewEnabled;

  return (
    <div className="animate-fade-in">
      {/* Hero */}
      <section
        className="relative h-[60vh] md:h-[75vh]"
        onMouseEnter={() => setHoveringHero(true)}
        onMouseLeave={() => setHoveringHero(false)}
      >
        {backdropUrl ? (
          <img src={backdropUrl} alt="" className="w-full h-full object-cover" />
        ) : (
          <div className="w-full h-full bg-netflix-dark" />
        )}
        <InternalPreviewVideo key={item.Id} item={item} active={heroPreviewActive} delayMs={220} />
        <div className="absolute inset-0 hero-gradient" />
        <div className="absolute inset-0 netflix-gradient" />

        <div className="absolute bottom-0 left-0 right-0 p-4 md:p-12">
          <div className="max-w-3xl">
            <h1 className="text-3xl md:text-5xl font-bold mb-4 text-shadow">
              {item.Name}
            </h1>

            <div className="flex items-center gap-4 mb-4 text-sm text-white/70">
              {item.CommunityRating && (
                <span className="flex items-center gap-1">
                  <Star className="w-4 h-4 text-yellow-500" />
                  {formatRating(item.CommunityRating)}
                </span>
              )}
              {item.ProductionYear && <span>{formatYear(String(item.ProductionYear))}</span>}
              {item.RunTimeTicks && <span>{formatRuntime(item.RunTimeTicks)}</span>}
              {genres.slice(0, 3).map((g) => (
                <span key={g}>{g}</span>
              ))}
            </div>

            <p className="text-white/80 mb-6 max-w-xl line-clamp-3">{item.Overview}</p>

            <div className="flex flex-wrap items-center gap-3">
              {hasPlayableTarget ? (
                <Link
                  to={playTarget ? buildWatchPath(playTarget) : '#'}
                  state={playTarget ? { autoplay: true, itemId: playTarget.Id } : undefined}
                  className="flex items-center gap-2 rounded-xl bg-white px-8 py-3 font-semibold text-black transition-colors hover:bg-white/90"
                >
                  <Play className="w-5 h-5 fill-current" />
                  {playLabel}
                </Link>
              ) : (
                <button
                  type="button"
                  disabled
                  className="flex items-center gap-2 rounded-xl bg-white/25 px-8 py-3 font-semibold text-white/70"
                >
                  <Play className="w-5 h-5 fill-current" />
                  Série sem episódio disponível
                </button>
              )}
              <button
                type="button"
                onClick={() => setHeroPreviewEnabled((value) => !value)}
                className="flex items-center gap-2 rounded-xl border border-white/20 bg-white/10 px-5 py-3 font-medium text-white transition-colors hover:bg-white/20"
              >
                <Clapperboard className="h-5 w-5" />
                {heroPreviewEnabled ? 'Ocultar prévia' : 'Ativar prévia'}
              </button>
            </div>

            <div className="mt-4">
              <TitleStateActions
                key={item.Id}
                item={item}
                statusVisibility="progress-only"
                hidePlayedAction={isSeries}
              />
            </div>
          </div>
        </div>
      </section>

      {isSeries && (
        <EpisodeBrowser
          seriesId={item.Id}
          seriesName={item.Name}
          currentEpisodeId={playTarget?.Type === 'Episode' ? playTarget.Id : undefined}
        />
      )}

      {/* Similar */}
      {similarItems.length > 0 && (
        <MediaRow title="Títulos Semelhantes" items={similarItems} />
      )}
    </div>
  );
}
