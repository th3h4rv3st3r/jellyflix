import { useEffect, useRef, useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import { useNextUp } from '@/lib/api/hooks';
import { usePlayerStore } from '@/lib/store/player';
import { buildWatchPath } from '@/lib/utils/player';

export function useAutoPlay(seriesId?: string, enabled = true) {
  const navigate = useNavigate();
  const isPlaying = usePlayerStore((state) => state.isPlaying);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const { data: nextUpData } = useNextUp({
    SeriesId: seriesId,
    Limit: 1,
  });

  const nextItem = nextUpData?.Items?.[0];
  const nextItemId = nextItem?.Id;
  const nextItemRef = useRef(nextItem);
  const isPlayingRef = useRef(isPlaying);

  useEffect(() => {
    nextItemRef.current = nextItem;
  }, [nextItem]);

  useEffect(() => {
    isPlayingRef.current = isPlaying;
  }, [isPlaying]);

  const cancelCountdown = useCallback(() => {
    if (timerRef.current !== null) {
      clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  useEffect(() => {
    if (!enabled || !seriesId || !nextItemId || isPlaying) return;

    timerRef.current = setTimeout(() => {
      const pendingNextItem = nextItemRef.current;
      if (!pendingNextItem?.Id || isPlayingRef.current) {
        return;
      }

      navigate(buildWatchPath(pendingNextItem), {
        replace: true,
        state: { autoplay: true, itemId: pendingNextItem.Id },
      });
    }, 10000);

    return cancelCountdown;
  }, [enabled, seriesId, nextItemId, isPlaying, cancelCountdown, navigate]);

  return { nextItemId, cancelCountdown };
}
