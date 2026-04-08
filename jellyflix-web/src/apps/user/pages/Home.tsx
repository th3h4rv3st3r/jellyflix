import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { Clapperboard, Info, Play } from 'lucide-react';
import { MediaRow } from '../components/rows/MediaRow';
import { useNextUp, useResumeItems, useShowEpisodes, useUserItems, useWatchlistItems } from '@/lib/api/hooks';
import { useAuthSession } from '@/lib/auth/session';
import { getBackdropUrl } from '@/lib/utils/image';
import { buildWatchPath } from '@/lib/utils/player';
import type { BaseItem } from '@/lib/api/types';
import { TitleStateActions } from '../components/actions/TitleStateActions';
import { InternalPreviewVideo } from '../components/media/InternalPreviewVideo';
import { compareEpisodes } from '@/lib/utils/sort';

function itemRecencyScore(item: BaseItem) {
  if (item.DateCreated) {
    const parsed = Date.parse(item.DateCreated);
    if (!Number.isNaN(parsed)) {
      return parsed;
    }
  }

  if (item.PremiereDate) {
    const parsed = Date.parse(item.PremiereDate);
    if (!Number.isNaN(parsed)) {
      return parsed;
    }
  }

  if (item.ProductionYear) {
    return Date.UTC(item.ProductionYear, 0, 1);
  }

  return 0;
}

function buildHeroPool(latestMovies: BaseItem[] | undefined, latestSeries: BaseItem[] | undefined) {
  const combined = [...(latestMovies ?? []), ...(latestSeries ?? [])];
  const unique = combined.filter((item, index, array) => array.findIndex((entry) => entry.Id === item.Id) === index);

  unique.sort((left, right) => {
    const recencyDelta = itemRecencyScore(right) - itemRecencyScore(left);
    if (recencyDelta !== 0) {
      return recencyDelta;
    }
    return left.Name.localeCompare(right.Name, 'pt-BR', { sensitivity: 'base' });
  });

  return unique.slice(0, 8);
}

export function Home() {
  const session = useAuthSession();
  const [hoveringHero, setHoveringHero] = useState(false);
  const [heroPreviewEnabled, setHeroPreviewEnabled] = useState(true);
  const { data: resumeData } = useResumeItems({ Limit: 12 });
  const { data: watchlistData } = useWatchlistItems(12);
  const { data: latestMoviesData } = useUserItems(session.userId ?? null, {
    StartIndex: 0,
    Limit: 20,
    Recursive: 'true',
    SortOrder: 'Descending',
    SortBy: 'DateCreated',
    IncludeItemTypes: 'Movie',
    EnableUserData: 'true',
  });
  const { data: latestSeriesData } = useUserItems(session.userId ?? null, {
    StartIndex: 0,
    Limit: 20,
    Recursive: 'true',
    SortOrder: 'Descending',
    SortBy: 'DateCreated',
    IncludeItemTypes: 'Series',
    EnableUserData: 'true',
  });
  const latestMovies = latestMoviesData?.Items ?? [];
  const latestSeries = latestSeriesData?.Items ?? [];

  const heroPool = useMemo(() => buildHeroPool(latestMovies, latestSeries), [latestMovies, latestSeries]);
  const heroSignature = useMemo(() => heroPool.map((item) => item.Id).join('|'), [heroPool]);
  const [heroIndex, setHeroIndex] = useState(0);

  useEffect(() => {
    if (heroPool.length === 0 || !heroSignature || typeof window === 'undefined') {
      setHeroIndex(0);
      return;
    }

    const storedSignature = sessionStorage.getItem('jellyflix_hero_signature');
    const storedCursor = Number.parseInt(sessionStorage.getItem('jellyflix_hero_cursor') ?? '0', 10);
    const nextCursor = Number.isFinite(storedCursor) ? storedCursor : 0;
    const normalizedCursor = storedSignature === heroSignature ? nextCursor : 0;

    sessionStorage.setItem('jellyflix_hero_signature', heroSignature);
    sessionStorage.setItem('jellyflix_hero_cursor', String((normalizedCursor + 1) % Math.max(heroPool.length, 1)));
    setHeroIndex(normalizedCursor % heroPool.length);
  }, [heroPool.length, heroSignature]);

  useEffect(() => {
    if (heroPool.length <= 1 || hoveringHero) {
      return undefined;
    }

    const interval = window.setInterval(() => {
      setHeroIndex((current) => (current + 1) % heroPool.length);
    }, 12000);

    return () => window.clearInterval(interval);
  }, [heroPool.length, hoveringHero]);

  const featuredItem = heroPool[heroIndex] ?? heroPool[0];
  const featuredSeriesId = featuredItem?.Type === 'Series' ? featuredItem.Id : undefined;
  const { data: featuredSeriesNextUp } = useNextUp(
    featuredSeriesId ? { SeriesId: featuredSeriesId, Limit: 1, EnableResumable: 1, EnableRewatching: 1 } : undefined,
    Boolean(featuredSeriesId),
  );
  const { data: featuredSeriesEpisodes } = useShowEpisodes(featuredSeriesId, 24);
  const featuredSeriesFallbackEpisode = useMemo(
    () => [...(featuredSeriesEpisodes?.Items ?? [])].sort(compareEpisodes)[0],
    [featuredSeriesEpisodes?.Items],
  );
  const featuredPlayTarget = featuredItem?.Type === 'Series'
    ? featuredSeriesNextUp?.Items?.[0] ?? featuredSeriesFallbackEpisode
    : featuredItem;
  const featuredPlayPath = featuredPlayTarget ? buildWatchPath(featuredPlayTarget) : featuredItem ? `/details/${featuredItem.Id}` : '/';
  const featuredPlayLabel = featuredItem?.Type === 'Series'
    ? featuredPlayTarget ? 'Play Series' : 'More Info'
    : 'Play';
  const heroPreviewActive = Boolean(featuredItem) && heroPreviewEnabled && hoveringHero;
  const heroSecondaryActionClass = 'flex items-center gap-2 rounded-xl border border-white/18 bg-black/28 px-6 py-2.5 font-semibold text-white backdrop-blur-md transition-colors hover:bg-white/14';

  return (
    <div className="animate-fade-in">
      {featuredItem && (
        <section
          className="relative flex h-[70vh] items-end pb-16 md:h-[85vh] md:pb-24"
          onMouseEnter={() => setHoveringHero(true)}
          onMouseLeave={() => setHoveringHero(false)}
        >
          <div className="absolute inset-0">
            {featuredItem.BackdropImageTags?.[0] ? (
              <img
                src={getBackdropUrl(featuredItem.Id, featuredItem.BackdropImageTags[0], 80, 1920)}
                alt=""
                className="h-full w-full object-cover"
              />
            ) : (
              <div className="h-full w-full bg-netflix-dark" />
            )}
            <InternalPreviewVideo key={featuredItem.Id} item={featuredItem} active={heroPreviewActive} delayMs={220} withSound />
            <div className="absolute inset-0 hero-gradient" />
            <div className="absolute inset-0 netflix-gradient" />
          </div>

          <div className="relative z-10 max-w-2xl px-4 md:px-12">
            <h1 className="mb-4 text-4xl font-bold text-shadow md:text-6xl">
              {featuredItem.Name}
            </h1>
            <p className="mb-6 line-clamp-3 text-sm text-white/80 md:text-base">
              {featuredItem.Overview}
            </p>
            <div className="flex flex-wrap items-center gap-3">
              <Link
                to={featuredPlayPath}
                state={featuredPlayTarget ? { autoplay: true, itemId: featuredPlayTarget.Id } : undefined}
                className="flex items-center gap-2 rounded-xl bg-white px-6 py-2.5 font-semibold text-black transition-colors hover:bg-white/90"
              >
                <Play className="h-5 w-5 fill-current" />
                {featuredPlayLabel}
              </Link>
              <Link to={`/details/${featuredItem.Id}`} className={heroSecondaryActionClass}>
                <Info className="h-5 w-5" />
                More Info
              </Link>
              <button
                type="button"
                onClick={() => setHeroPreviewEnabled((value) => !value)}
                className={heroSecondaryActionClass}
              >
                <Clapperboard className="h-5 w-5" />
                {heroPreviewEnabled ? 'Hide Preview' : 'Enable Preview'}
              </button>
            </div>

            <div className="mt-4">
              <TitleStateActions
                key={featuredItem.Id}
                item={featuredItem}
                statusVisibility="none"
                appearance="hero-secondary"
              />
            </div>
          </div>
        </section>
      )}

      <div className="relative z-10 -mt-8">
        {resumeData?.Items && resumeData.Items.length > 0 && (
          <MediaRow title="Continue Watching" items={resumeData.Items} size="md" showProgress />
        )}

        {watchlistData?.Items && watchlistData.Items.length > 0 && (
          <MediaRow title="My List" items={watchlistData.Items} size="md" showProgress={false} actionLabel="Open List" actionTo="/watchlist" />
        )}

        {latestSeries && latestSeries.length > 0 && (
          <MediaRow
            title="Series"
            items={latestSeries}
            size="md"
            showProgress={false}
            actionLabel="View All"
            actionTo="/search?mode=browse&type=Series&title=Series"
          />
        )}

        {latestMovies && latestMovies.length > 0 && (
          <MediaRow
            title="Movies"
            items={latestMovies}
            size="md"
            showProgress={false}
            actionLabel="View All"
            actionTo="/search?mode=browse&type=Movie&title=Movies"
          />
        )}
      </div>
    </div>
  );
}
