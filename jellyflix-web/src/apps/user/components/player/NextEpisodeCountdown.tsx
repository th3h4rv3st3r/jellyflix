import { useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Play, X } from 'lucide-react';
import type { BaseItem } from '@/lib/api/types';
import { buildWatchPath } from '@/lib/utils/player';

interface NextEpisodeCountdownProps {
  nextItem?: BaseItem;
  onCancel: () => void;
}

export function NextEpisodeCountdown({ nextItem, onCancel }: NextEpisodeCountdownProps) {
  const navigate = useNavigate();
  const [countdown, setCountdown] = useState(5);
  const nextItemId = nextItem?.Id;
  const nextItemRef = useRef(nextItem);

  useEffect(() => {
    nextItemRef.current = nextItem;
  }, [nextItem]);

  const startNextEpisode = useCallback(() => {
    const pendingNextItem = nextItemRef.current;
    if (!pendingNextItem?.Id) {
      return;
    }

    navigate(buildWatchPath(pendingNextItem), {
      replace: true,
      state: { autoplay: true, itemId: pendingNextItem.Id },
    });
  }, [navigate]);

  useEffect(() => {
    if (!nextItemId) {
      return;
    }

    if (countdown <= 0) {
      startNextEpisode();
      return;
    }

    const timer = setTimeout(() => setCountdown((value) => value - 1), 1000);
    return () => clearTimeout(timer);
  }, [countdown, nextItemId, startNextEpisode]);
  if (!nextItemId) {
    return null;
  }

  return (
    <div
      className="absolute bottom-24 right-6 z-30 w-[min(92vw,360px)] rounded-2xl border border-white/10 bg-netflix-dark/88 p-5 shadow-2xl backdrop-blur-md animate-scale-in"
      onClick={(e) => e.stopPropagation()}
    >
      <div className="mb-4 flex items-start justify-between gap-4">
        <div>
          <p className="text-[11px] uppercase tracking-[0.18em] text-white/45">Next episode</p>
          <p className="mt-1 text-lg font-semibold text-white">{nextItem.SeriesName || nextItem.Name}</p>
          {nextItem.SeriesName && (
            <p className="mt-1 text-sm text-white/60">
              S{String(nextItem.ParentIndexNumber ?? 0).padStart(2, '0')}
              E{String(nextItem.IndexNumber ?? 0).padStart(2, '0')} · {nextItem.Name}
            </p>
          )}
        </div>
        <button
          type="button"
          onClick={onCancel}
          className="rounded-xl p-2 transition-colors hover:bg-white/10"
        >
          <X className="h-5 w-5" />
        </button>
      </div>

      <div className="mb-4 flex items-end justify-between gap-4">
        <div>
          <p className="text-xs text-white/55">Reprodução automática em</p>
          <p className="text-4xl font-bold text-netflix-red">{countdown}</p>
        </div>
        <button
          type="button"
          onClick={startNextEpisode}
          className="inline-flex items-center gap-2 rounded-xl bg-white px-4 py-2 text-sm font-semibold text-black transition-colors hover:bg-white/90"
        >
          <Play className="h-4 w-4 fill-current" />
          Assistir agora
        </button>
      </div>

      <div className="h-1 overflow-hidden rounded-full bg-white/10">
        <div
          className="h-full bg-netflix-red transition-[width] duration-1000 ease-linear"
          style={{ width: `${((5 - countdown) / 5) * 100}%` }}
        />
      </div>
    </div>
  );
}
