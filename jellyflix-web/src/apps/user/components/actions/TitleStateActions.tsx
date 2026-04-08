import { useRef, useState } from 'react';
import { Check, Plus } from 'lucide-react';
import { useToggleFavorite, useTogglePlayed } from '@/lib/api/hooks';
import { getProgressPercentage } from '@/lib/utils/format';
import type { BaseItem } from '@/lib/api/types';

interface TitleStateActionsProps {
  item: BaseItem;
  statusVisibility?: 'all' | 'progress-only' | 'none';
  hideFavoriteAction?: boolean;
  hidePlayedAction?: boolean;
  appearance?: 'default' | 'hero-secondary';
}

export function TitleStateActions({
  item,
  statusVisibility = 'all',
  hideFavoriteAction = false,
  hidePlayedAction = false,
  appearance = 'default',
}: TitleStateActionsProps) {
  const favoriteMutation = useToggleFavorite(item.Id, item);
  const playedMutation = useTogglePlayed(item.Id);
  const cachedFavorite = item.UserData?.IsFavorite ?? false;
  const cachedPlayed = item.UserData?.Played ?? false;

  // Optimistic local state — shows immediate feedback, clears after mutation settles
  const [pendingFavorite, setPendingFavorite] = useState<boolean | null>(null);
  const [pendingPlayed, setPendingPlayed] = useState<boolean | null>(null);

  const favoriteRequestTokenRef = useRef(0);
  const playedRequestTokenRef = useRef(0);

  const isFavorite = pendingFavorite !== null ? pendingFavorite : cachedFavorite;
  const isPlayed = pendingPlayed !== null ? pendingPlayed : cachedPlayed;

  const progress = getProgressPercentage(item.UserData?.PlayedPercentage);

  const statusPills: string[] = [];
  if (statusVisibility !== 'none' && progress > 0 && progress < 100) {
    statusPills.push(`Continuando em ${progress}%`);
  }
  if (statusVisibility === 'all' && isFavorite) {
    statusPills.push('Na sua lista');
  }

  const hasActions = !hideFavoriteAction || !hidePlayedAction;
  if (!hasActions && statusPills.length === 0) {
    return null;
  }

  const neutralActionClass = appearance === 'hero-secondary'
    ? 'border-white/18 bg-black/28 text-white backdrop-blur-md hover:bg-white/14'
    : 'border-white/20 bg-white/10 text-white hover:bg-white/18';
  const activeFavoriteClass = appearance === 'hero-secondary'
    ? 'border-white/22 bg-black/34 text-white backdrop-blur-md hover:bg-white/16'
    : 'border-white/15 bg-white text-black hover:bg-white/90';
  const activePlayedClass = appearance === 'hero-secondary'
    ? 'border-white/22 bg-black/34 text-white backdrop-blur-md hover:bg-white/16'
    : 'border-netflix-red/25 bg-netflix-red/18 text-white hover:bg-netflix-red/24';

  return (
    <div className="flex flex-col gap-3">
      {hasActions && (
        <div className="flex flex-wrap items-center gap-3">
          {!hideFavoriteAction && (
            <button
              type="button"
              aria-pressed={isFavorite}
              onClick={() => {
                const nextValue = !isFavorite;
                const requestToken = ++favoriteRequestTokenRef.current;
                setPendingFavorite(nextValue);
                favoriteMutation.mutate(nextValue, {
                  onSettled: () => {
                    if (favoriteRequestTokenRef.current !== requestToken) return;
                    setPendingFavorite(null);
                  },
                });
              }}
              disabled={favoriteMutation.isPending}
              className={`flex items-center gap-2 rounded-xl border px-5 py-3 text-sm font-medium transition-colors ${
                isFavorite ? activeFavoriteClass : neutralActionClass
              } ${favoriteMutation.isPending ? 'cursor-wait opacity-70' : ''}`}
            >
              {isFavorite ? <Check className="h-4 w-4" /> : <Plus className="h-4 w-4" />}
              {isFavorite ? 'In My List' : 'My List'}
            </button>
          )}

          {!hidePlayedAction && (
            <button
              type="button"
              aria-pressed={isPlayed}
              onClick={() => {
                const nextValue = !isPlayed;
                const requestToken = ++playedRequestTokenRef.current;
                setPendingPlayed(nextValue);
                playedMutation.mutate(nextValue, {
                  onSettled: () => {
                    if (playedRequestTokenRef.current !== requestToken) return;
                    setPendingPlayed(null);
                  },
                });
              }}
              disabled={playedMutation.isPending}
              className={`flex items-center gap-2 rounded-xl border px-5 py-3 text-sm font-medium transition-colors ${
                isPlayed ? activePlayedClass : neutralActionClass
              } ${playedMutation.isPending ? 'cursor-wait opacity-70' : ''}`}
            >
              <Check className={`h-4 w-4 ${isPlayed ? 'text-netflix-red' : ''}`} />
              {isPlayed ? 'Assistido' : 'Marcar como assistido'}
            </button>
          )}
        </div>
      )}

      {statusPills.length > 0 && (
        <div className="flex flex-wrap items-center gap-2">
          {statusPills.map((pill) => (
            <span
              key={pill}
              className="rounded-lg border border-white/10 bg-white/8 px-3 py-1 text-[11px] font-semibold uppercase tracking-[0.18em] text-white/68"
            >
              {pill}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
