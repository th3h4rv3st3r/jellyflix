import { useEffect, useMemo, useRef, useState } from 'react';
import { useMediaSegments, usePlaybackInfo, useShowEpisodes } from '@/lib/api/hooks';
import type { BaseItem, MediaSegment } from '@/lib/api/types';
import { compareEpisodes } from '@/lib/utils/sort';

const previewAudioStorageKey = 'jellyflix_preview_audio_enabled';

function readPreviewAudioPreference() {
  if (typeof window === 'undefined') {
    return false;
  }
  return window.localStorage.getItem(previewAudioStorageKey) === 'true';
}

let previewAudioUnlocked = readPreviewAudioPreference();

export function isPreviewAudioEnabled() {
  return previewAudioUnlocked;
}

export function enablePreviewAudio() {
  previewAudioUnlocked = true;
  if (typeof window !== 'undefined') {
    window.localStorage.setItem(previewAudioStorageKey, 'true');
    window.dispatchEvent(new Event('jellyflix-preview-audio-unlocked'));
  }
}

interface InternalPreviewVideoProps {
  item: BaseItem;
  active: boolean;
  className?: string;
  delayMs?: number;
  withSound?: boolean;
}

function selectSeriesPreviewEpisode(episodes: BaseItem[]) {
  const sorted = [...episodes].sort(compareEpisodes);
  return sorted.find((episode) => {
    const playedPercentage = episode.UserData?.PlayedPercentage ?? 0;
    return playedPercentage > 0 && !episode.UserData?.Played;
  }) ?? sorted.find((episode) => !episode.UserData?.Played) ?? sorted[0];
}

function ticksToSeconds(ticks?: number) {
  if (!ticks) {
    return 0;
  }
  return ticks / 10_000_000;
}

function findPreviewSegment(segments: MediaSegment[]) {
  return segments.find((segment) => segment.Type.toLowerCase() === 'preview')
    ?? segments.find((segment) => segment.Type.toLowerCase() === 'intro');
}

function resolvePreviewWindow(duration: number, segments: MediaSegment[]) {
  const previewSegment = findPreviewSegment(segments);
  if (previewSegment) {
    const start = previewSegment.Type.toLowerCase() === 'preview'
      ? ticksToSeconds(previewSegment.StartTicks)
      : ticksToSeconds(previewSegment.EndTicks);
    if (start > 0 && start < duration) {
      return { start, end: Math.min(duration, start + 18) };
    }
  }

  return {
    start: 0,
    end: duration > 0 ? Math.min(duration, 18) : null,
  };
}

export function InternalPreviewVideo({
  item,
  active,
  className = '',
  delayMs = 260,
  withSound = false,
}: InternalPreviewVideoProps) {
  const videoRef = useRef<HTMLVideoElement>(null);
  const hoverTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const previewWindowRef = useRef<{ start: number; end: number | null }>({ start: 0, end: null });
  const [shouldLoad, setShouldLoad] = useState(false);
  const [isReady, setIsReady] = useState(false);
  const [hasError, setHasError] = useState(false);
  const [audioUnlocked, setAudioUnlocked] = useState(previewAudioUnlocked);

  const previewSeriesId = item.Type === 'Series' && active ? item.Id : undefined;
  const { data: seriesEpisodes } = useShowEpisodes(previewSeriesId, 24);

  const previewTarget = useMemo(() => {
    if (item.Type !== 'Series') {
      return item;
    }
    return selectSeriesPreviewEpisode(seriesEpisodes?.Items ?? []);
  }, [item, seriesEpisodes?.Items]);

  const targetId = active ? previewTarget?.Id ?? '' : '';
  const { data: playbackInfo } = usePlaybackInfo(targetId);
  const { data: segmentsData } = useMediaSegments(targetId);

  const streamPath = playbackInfo?.MediaSources?.[0]?.Path;
  const container = playbackInfo?.MediaSources?.[0]?.Container?.toLowerCase() ?? '';
  const apiBase = import.meta.env.VITE_API_BASE || '';
  const fallbackStreamBase = apiBase || '/api';

  const streamUrl = useMemo(() => {
    if (!streamPath) {
      return '';
    }
    if (container && container !== 'mp4' && container !== 'm4v') {
      return '';
    }
    if (/^(?:https?:)?\/\//.test(streamPath)) {
      return streamPath;
    }
    return `${fallbackStreamBase}${streamPath.startsWith('/') ? streamPath : `/${streamPath}`}`;
  }, [container, fallbackStreamBase, streamPath]);

  useEffect(() => {
    if (!withSound || typeof window === 'undefined') {
      return undefined;
    }

    const unlock = () => {
      enablePreviewAudio();
      setAudioUnlocked(true);
    };
    const sync = () => setAudioUnlocked(previewAudioUnlocked);

    window.addEventListener('pointerdown', unlock, { once: true });
    window.addEventListener('keydown', unlock, { once: true });
    window.addEventListener('jellyflix-preview-audio-unlocked', sync);
    return () => {
      window.removeEventListener('pointerdown', unlock);
      window.removeEventListener('keydown', unlock);
      window.removeEventListener('jellyflix-preview-audio-unlocked', sync);
    };
  }, [withSound]);

  useEffect(() => {
    if (hoverTimerRef.current !== null) {
      clearTimeout(hoverTimerRef.current);
      hoverTimerRef.current = null;
    }

    if (!active) {
      const video = videoRef.current;
      if (video) {
        video.pause();
        video.removeAttribute('src');
        video.load();
      }
      setShouldLoad(false);
      setIsReady(false);
      setHasError(false);
      previewWindowRef.current = { start: 0, end: null };
      return;
    }

    hoverTimerRef.current = setTimeout(() => {
      setShouldLoad(true);
      setIsReady(false);
      setHasError(false);
    }, delayMs);

    return () => {
      if (hoverTimerRef.current !== null) {
        clearTimeout(hoverTimerRef.current);
        hoverTimerRef.current = null;
      }
    };
  }, [active, delayMs, item.Id]);

  useEffect(() => {
    if (!shouldLoad || !streamUrl) {
      return;
    }

    const video = videoRef.current;
    if (!video) {
      return;
    }

    const playSafely = async () => {
      video.muted = !(withSound && audioUnlocked);
      try {
        await video.play();
      } catch {
        video.muted = true;
        void video.play().catch(() => undefined);
      }
    };

    void playSafely();
  }, [audioUnlocked, shouldLoad, streamUrl, withSound]);

  if (!shouldLoad || !streamUrl || hasError) {
    return null;
  }

  return (
    <video
      key={streamUrl || targetId || item.Id}
      ref={videoRef}
      src={streamUrl}
      autoPlay
      loop
      muted={!(withSound && audioUnlocked)}
      playsInline
      disablePictureInPicture
      preload="auto"
      onLoadedMetadata={(event) => {
        const video = event.currentTarget;
        const duration = video.duration || 0;
        const segments = segmentsData?.Items ?? [];
        const previewWindow = resolvePreviewWindow(duration, segments);
        previewWindowRef.current = previewWindow;
        setHasError(false);
        setIsReady(false);

        if (previewWindow.start > 0) {
          video.currentTime = previewWindow.start;
        }
      }}
      onLoadedData={(event) => {
        const video = event.currentTarget;
        setIsReady(true);
        video.muted = !(withSound && audioUnlocked);
        void video.play().catch(() => {
          video.muted = true;
          void video.play().catch(() => undefined);
        });
      }}
      onCanPlay={(event) => {
        const video = event.currentTarget;
        setIsReady(true);
        video.muted = !(withSound && audioUnlocked);
        if (video.paused) {
          void video.play().catch(() => {
            video.muted = true;
            void video.play().catch(() => undefined);
          });
        }
      }}
      onPlaying={() => {
        setIsReady(true);
        setHasError(false);
      }}
      onTimeUpdate={(event) => {
        const video = event.currentTarget;
        const previewWindow = previewWindowRef.current;
        if (previewWindow.end !== null && video.currentTime >= previewWindow.end) {
          video.currentTime = previewWindow.start;
        }
      }}
      onError={() => {
        setHasError(true);
        setIsReady(false);
      }}
      className={`absolute inset-0 h-full w-full object-cover transition-opacity duration-200 ${isReady ? 'opacity-100' : 'opacity-0'} ${className}`}
    />
  );
}
