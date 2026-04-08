import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate, useParams } from 'react-router-dom';
import {
  PLAYER_DISPLAY_PREFERENCES_ID,
  useDisplayPreferences,
  useItem,
  useMediaSegments,
  useNextUp,
  usePlaybackInfo,
  useShowEpisodes,
  useUpdatePlaybackProgress,
  useUser,
} from '@/lib/api/hooks';
import { readAuthSession, useAuthSession } from '@/lib/auth/session';
import type { BaseItem } from '@/lib/api/types';
import { getBackdropUrl } from '@/lib/utils/image';
import { buildWatchPath } from '@/lib/utils/player';
import { compareEpisodes } from '@/lib/utils/sort';
import { appendPlaybackSelectionToStreamUrl, parseBooleanPref, segmentLabel, segmentPreferenceKey } from './utils';

interface PlayerLocationState {
  autoplay?: boolean;
  itemId?: string;
}

type PanelKind = 'settings' | 'audio' | 'subtitle' | 'episodes' | null;

type SubtitleOverrideValue = number | 'off';

interface AudioTrackListLike {
  length: number;
  [index: number]: {
    enabled: boolean;
  };
}

function isPlayableItem(item: BaseItem | null | undefined) {
  return item?.Type === 'Episode' || item?.Type === 'Movie' || item?.Type === 'Video';
}

function selectPlayableEpisode(episodes: BaseItem[]) {
  const sortedEpisodes = [...episodes].sort(compareEpisodes);
  return sortedEpisodes.find((episode) => {
    const playedPercentage = episode.UserData?.PlayedPercentage ?? 0;
    return playedPercentage > 0 && !episode.UserData?.Played;
  }) ?? sortedEpisodes.find((episode) => !episode.UserData?.Played) ?? sortedEpisodes[0] ?? null;
}

export function usePlaybackEngine() {
  const { id: routeId } = useParams<{ id?: string }>();
  const location = useLocation();
  const navigate = useNavigate();
  const routeState = (location.state as PlayerLocationState | null) ?? null;
  const itemId = routeId || routeState?.itemId || undefined;
  const { userId: currentUserId } = useAuthSession();
  const effectiveUserId = currentUserId ?? undefined;
  const videoRef = useRef<HTMLVideoElement>(null);
  const previewVideoRef = useRef<HTMLVideoElement>(null);
  const previewCanvasRef = useRef<HTMLCanvasElement>(null);
  const timelineRef = useRef<HTMLDivElement>(null);
  const controlsTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const previewSeekTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const timelineAnimationFrameRef = useRef<number | null>(null);
  const itemIdRef = useRef<string | null>(null);
  const resumeBootstrapReportedRef = useRef<Record<string, boolean>>({});
  const lastKnownPositionByItemRef = useRef<Record<string, number>>({});
  const playbackSnapshotRef = useRef<{
    isMuted: boolean;
    isPlaying: boolean;
    audioStreamIndex: number | null;
    subtitleStreamIndex: number | null;
  }>({
    isMuted: false,
    isPlaying: false,
    audioStreamIndex: null,
    subtitleStreamIndex: null,
  });
  const restoredPositionItemIdRef = useRef<string | null>(null);
  const autoplayAttemptedItemIdRef = useRef<string | null>(null);
  const startedPlaybackItemIdRef = useRef<string | null>(null);
  const stoppedPlaybackItemIdRef = useRef<string | null>(null);
  const stopPayloadByItemRef = useRef<Record<string, { mediaSourceId?: string; playSessionId?: string }>>({});
  const autoSkippedSegmentsRef = useRef<Record<string, Set<string>>>({});
  const streamReloadRequestRef = useRef<{ itemId: string | null; shouldPlay: boolean; position: number }>({
    itemId: null,
    shouldPlay: false,
    position: 0,
  });

  const { data: item } = useItem(itemId || '');
  const { data: currentUser } = useUser(effectiveUserId);
  const { data: playerDisplayPreferences } = useDisplayPreferences(PLAYER_DISPLAY_PREFERENCES_ID, effectiveUserId);
  const seriesPlaybackContextId = item?.Type === 'Series' ? item.Id : item?.SeriesId;
  const shouldLoadSeriesEpisodes = item?.Type === 'Series' || item?.Type === 'Season';
  const { data: nextUpData } = useNextUp(
    seriesPlaybackContextId ? { SeriesId: seriesPlaybackContextId, Limit: 2, EnableResumable: 1, EnableRewatching: 1 } : undefined,
    Boolean(seriesPlaybackContextId),
  );
  const { data: seriesEpisodesData } = useShowEpisodes(shouldLoadSeriesEpisodes ? seriesPlaybackContextId : undefined, 200);
  const shouldFetchPlaybackInfo = Boolean(itemId) && isPlayableItem(item);
  const playbackInfoQuery = usePlaybackInfo(shouldFetchPlaybackInfo ? itemId || '' : '');
  const playbackInfo = playbackInfoQuery.data;
  const { data: segmentsData } = useMediaSegments(shouldFetchPlaybackInfo ? itemId || '' : '');
  const updateProgress = useUpdatePlaybackProgress();

  const [playingState, setPlayingState] = useState<{ itemId: string | null; value: boolean }>({ itemId: null, value: false });
  const [isMuted, setIsMuted] = useState(false);
  const [showControls, setShowControls] = useState(true);
  const [timelineState, setTimelineState] = useState<{ itemId: string | null; currentTime: number; duration: number }>({
    itemId: null,
    currentTime: 0,
    duration: 0,
  });
  const [volumeLevel, setVolumeLevel] = useState(1);
  const [playbackRateValue, setPlaybackRateValue] = useState(1);
  const [panelState, setPanelState] = useState<{ itemId: string | null; panel: PanelKind }>({ itemId: null, panel: null });
  const [bufferingState, setBufferingState] = useState<{ itemId: string | null; value: boolean }>({ itemId: null, value: true });
  const [errorItemId, setErrorItemId] = useState<string | null>(null);
  const [nextCountdownItemId, setNextCountdownItemId] = useState<string | null>(null);
  const [audioSelectionOverrides, setAudioSelectionOverrides] = useState<Record<string, number | null>>({});
  const [subtitleSelectionOverrides, setSubtitleSelectionOverrides] = useState<Record<string, SubtitleOverrideValue>>({});
  const [previewState, setPreviewState] = useState<{
    itemId: string | null;
    visible: boolean;
    time: number;
    left: number;
    frame: string | null;
  }>({
    itemId: null,
    visible: false,
    time: 0,
    left: 0,
    frame: null,
  });

  const apiBase = import.meta.env.VITE_API_BASE || '';
  const fallbackStreamBase = apiBase || '/api';
  const itemKey = itemId || '__player__';
  const playbackSource = playbackInfo?.MediaSources?.[0];
  const shouldAttemptAutoplay = Boolean(routeState?.autoplay);
  const hasPlaybackInfo = Boolean(playbackInfo);
  const isCompatibilityBlocked = hasPlaybackInfo && !playbackSource;
  const streamPath = playbackSource?.Path;
  const baseStreamUrl = streamPath
    ? `${apiBase}${streamPath}`
    : playbackInfoQuery.isError && item && itemId
      ? `${fallbackStreamBase}/Videos/${itemId}/stream`
      : '';
  const nextItem = useMemo(
    () => nextUpData?.Items?.find((candidate) => candidate.Id !== itemId),
    [itemId, nextUpData?.Items],
  );
  const redirectPlaybackTarget = useMemo(() => {
    if (!item || isPlayableItem(item)) {
      return null;
    }

    const seriesEpisodes = Array.isArray(seriesEpisodesData?.Items) ? seriesEpisodesData.Items : [];
    if (item.Type === 'Series') {
      return nextUpData?.Items?.[0] ?? selectPlayableEpisode(seriesEpisodes);
    }

    if (item.Type === 'Season') {
      const seasonEpisodes = typeof item.IndexNumber === 'number'
        ? seriesEpisodes.filter((episode) => episode.ParentIndexNumber === item.IndexNumber)
        : [];
      const nextUpSeasonEpisode = typeof item.IndexNumber === 'number'
        ? nextUpData?.Items?.find((candidate) => candidate.ParentIndexNumber === item.IndexNumber)
        : undefined;
      return nextUpSeasonEpisode ?? selectPlayableEpisode(seasonEpisodes.length > 0 ? seasonEpisodes : seriesEpisodes);
    }

    return null;
  }, [item, nextUpData?.Items, seriesEpisodesData?.Items]);
  const nextItemId = nextItem?.Id ?? null;
  const posterUrl = useMemo(() => {
    if (!item) {
      return undefined;
    }

    const backdropTag = item.BackdropImageTags?.[0] || item.ParentBackdropImageTags?.[0];
    if (!backdropTag) {
      return undefined;
    }

    return getBackdropUrl(item.SeriesId || item.Id, backdropTag, 85, 1920);
  }, [item]);
  const primarySource = playbackSource || item?.MediaSources?.[0];
  const audioStreams = useMemo(
    () => primarySource?.MediaStreams?.filter((stream) => stream.Type === 'Audio') ?? [],
    [primarySource?.MediaStreams],
  );
  const subtitleStreams = useMemo(
    () => primarySource?.MediaStreams?.filter((stream) => stream.Type === 'Subtitle') ?? [],
    [primarySource?.MediaStreams],
  );
  const defaultAudioStreamIndex = useMemo(() => {
    const preferredLanguages = ['pt-br', 'pt', 'por', 'pt_br'];
    const preferred = audioStreams.find((stream) => {
      const language = (stream.Language || '').toLowerCase();
      return preferredLanguages.includes(language);
    });
    return preferred?.Index ?? playbackSource?.DefaultAudioStreamIndex ?? audioStreams[0]?.Index ?? null;
  }, [audioStreams, playbackSource?.DefaultAudioStreamIndex]);
  const customPlayerPrefs = useMemo(
    () => playerDisplayPreferences?.CustomPrefs ?? {},
    [playerDisplayPreferences?.CustomPrefs],
  );
  const showSkipOverlay = parseBooleanPref(customPlayerPrefs.showSkipOverlay, true);
  const autoPlayNextEpisode = currentUser?.Configuration.EnableNextEpisodeAutoPlay ?? true;
  const seriesContextId = item?.SeriesId || (item?.Type === 'Series' ? item.Id : undefined);
  const seriesContextName = item?.SeriesName || (item?.Type === 'Series' ? item.Name : undefined);
  const openPanel = panelState.itemId === itemId ? panelState.panel : null;
  const showSettings = openPanel === 'settings';
  const showAudioMenu = openPanel === 'audio';
  const showSubtitleMenu = openPanel === 'subtitle';
  const showEpisodePanel = openPanel === 'episodes';
  const isPlaying = playingState.itemId === itemId ? playingState.value : false;
  const currentTime = timelineState.itemId === itemId ? timelineState.currentTime : 0;
  const duration = timelineState.itemId === itemId ? timelineState.duration : 0;
  const isBuffering = bufferingState.itemId === itemId ? bufferingState.value : true;
  const hasError = errorItemId === itemId;
  const showNextCountdown = nextCountdownItemId === itemId;
  const selectedAudioIndex = audioSelectionOverrides[itemKey] ?? defaultAudioStreamIndex;
  const subtitleOverride = subtitleSelectionOverrides[itemKey];
  const selectedSubtitleIndex = subtitleOverride === undefined
    ? (playbackSource?.DefaultSubtitleStreamIndex ?? null)
    : subtitleOverride === 'off'
      ? null
      : subtitleOverride;
  const selectedAudioStreamOverride = selectedAudioIndex !== null && selectedAudioIndex !== defaultAudioStreamIndex
    ? selectedAudioIndex
    : null;
  const selectedSubtitleStreamOverride = selectedSubtitleIndex !== (playbackSource?.DefaultSubtitleStreamIndex ?? null)
    ? selectedSubtitleIndex
    : null;
  const streamUrl = appendPlaybackSelectionToStreamUrl(baseStreamUrl, selectedAudioStreamOverride, selectedSubtitleStreamOverride);
  const showPreview = previewState.itemId === itemId ? previewState.visible : false;
  const previewTime = previewState.itemId === itemId ? previewState.time : 0;
  const previewLeft = previewState.itemId === itemId ? previewState.left : 0;
  const previewFrame = previewState.itemId === itemId ? previewState.frame : null;
  const controlsVisible = showControls || openPanel !== null;

  const navigateToPlaybackItem = useCallback((target: Pick<BaseItem, 'Id' | 'Name' | 'SeriesName' | 'ParentIndexNumber' | 'IndexNumber'>) => {
    setNextCountdownItemId(null);
    navigate(buildWatchPath(target), {
      replace: true,
      state: { autoplay: true, itemId: target.Id },
    });
  }, [navigate]);

  const isPanelOrTriggerTarget = useCallback((target: HTMLElement | null) => {
    if (!target) {
      return false;
    }
    return Boolean(target.closest('[data-player-panel-root="true"], [data-player-panel-trigger="true"]'));
  }, []);

  const isPlayerInteractiveTarget = useCallback((target: HTMLElement | null) => {
    if (!target) {
      return false;
    }
    return Boolean(target.closest('a, button, input, label, [role="button"], [data-no-player-toggle="true"]'));
  }, []);

  useEffect(() => {
    itemIdRef.current = itemId ?? null;
  }, [itemId]);

  useEffect(() => {
    playbackSnapshotRef.current = {
      isMuted,
      isPlaying,
      audioStreamIndex: selectedAudioIndex,
      subtitleStreamIndex: selectedSubtitleIndex,
    };
  }, [isMuted, isPlaying, selectedAudioIndex, selectedSubtitleIndex]);

  useEffect(() => {
    if (!itemId) {
      return;
    }

    stopPayloadByItemRef.current[itemId] = {
      mediaSourceId: primarySource?.Id,
      playSessionId: playbackInfo?.PlaySessionId,
    };
  }, [itemId, playbackInfo?.PlaySessionId, primarySource?.Id]);

  useEffect(() => {
    autoSkippedSegmentsRef.current[itemKey] = new Set<string>();
    resumeBootstrapReportedRef.current[itemKey] = false;
    stoppedPlaybackItemIdRef.current = null;
  }, [itemKey]);

  useEffect(() => {
    return () => {
      if (previewSeekTimerRef.current !== null) {
        clearTimeout(previewSeekTimerRef.current);
      }
      if (timelineAnimationFrameRef.current !== null) {
        cancelAnimationFrame(timelineAnimationFrameRef.current);
      }
    };
  }, []);

  const capturePreviewFrame = useCallback((previewVideo: HTMLVideoElement, previewCanvas: HTMLCanvasElement) => {
    const context = previewCanvas.getContext('2d');
    if (!context) {
      return;
    }

    previewCanvas.width = 240;
    previewCanvas.height = 135;
    context.drawImage(previewVideo, 0, 0, previewCanvas.width, previewCanvas.height);
    setPreviewState((current) => (
      current.itemId === itemId
        ? { ...current, frame: previewCanvas.toDataURL('image/jpeg', 0.72) }
        : current
    ));
  }, [itemId]);

  const sendPlaybackEvent = useCallback((path: string, payload: Record<string, unknown>, keepalive = false) => {
    const token = readAuthSession().token;
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
    };
    if (token) {
      headers.Authorization = `MediaBrowser Token="${token}"`;
    }

    void fetch(`${apiBase}/api${path}`, {
      method: 'POST',
      keepalive,
      credentials: 'same-origin',
      headers,
      body: JSON.stringify(payload),
    }).catch((error) => {
      if (import.meta.env.DEV) {
        console.warn('sendPlaybackEvent failed', path, error);
      }
    });
  }, [apiBase]);

  const emitStoppedPlayback = useCallback((
    payload: { itemId: string | null; mediaSourceId?: string; playSessionId?: string },
    positionSeconds: number,
    keepalive = false,
  ) => {
    const targetItemId = payload.itemId?.trim();
    if (!targetItemId || stoppedPlaybackItemIdRef.current === targetItemId) {
      return;
    }

    stoppedPlaybackItemIdRef.current = targetItemId;
    sendPlaybackEvent(
      '/Sessions/Playing/Stopped',
      {
        ItemId: targetItemId,
        MediaSourceId: payload.mediaSourceId,
        PlaySessionId: payload.playSessionId,
        PositionTicks: Math.round(positionSeconds * 10_000_000),
        Failed: false,
      },
      keepalive,
    );
  }, [sendPlaybackEvent]);

  const applyTrackSelections = useCallback(() => {
    const video = videoRef.current as (HTMLVideoElement & { audioTracks?: AudioTrackListLike }) | null;
    if (!video || video.readyState < HTMLMediaElement.HAVE_METADATA) {
      return;
    }

    if (video.audioTracks && selectedAudioIndex !== null) {
      const audioTrackPosition = Math.max(0, audioStreams.findIndex((stream) => stream.Index === selectedAudioIndex));
      for (let index = 0; index < video.audioTracks.length; index += 1) {
        video.audioTracks[index].enabled = index === audioTrackPosition;
      }
    }

    if (video.textTracks) {
      if (selectedSubtitleIndex === null) {
        for (let index = 0; index < video.textTracks.length; index += 1) {
          video.textTracks[index].mode = 'disabled';
        }
        return;
      }

      const subtitlePosition = Math.max(0, subtitleStreams.findIndex((stream) => stream.Index === selectedSubtitleIndex));
      for (let index = 0; index < video.textTracks.length; index += 1) {
        video.textTracks[index].mode = index === subtitlePosition ? 'showing' : 'disabled';
      }
    }
  }, [audioStreams, selectedAudioIndex, selectedSubtitleIndex, subtitleStreams]);

  useEffect(() => {
    if (!itemId || !redirectPlaybackTarget || redirectPlaybackTarget.Id === itemId) {
      return;
    }

    navigate(buildWatchPath(redirectPlaybackTarget), {
      replace: true,
      state: { autoplay: shouldAttemptAutoplay, itemId: redirectPlaybackTarget.Id },
    });
  }, [itemId, navigate, redirectPlaybackTarget, shouldAttemptAutoplay]);

  useEffect(() => {
    if (!item || !itemId) {
      return;
    }

    if (routeId === itemId) {
      return;
    }

    navigate(buildWatchPath(item), {
      replace: true,
      state: { autoplay: shouldAttemptAutoplay, itemId },
    });
  }, [item, itemId, navigate, routeId, shouldAttemptAutoplay]);

  useEffect(() => {
    applyTrackSelections();
  }, [applyTrackSelections]);

  useEffect(() => {
    return () => {
      if (controlsTimer.current !== null) {
        clearTimeout(controlsTimer.current);
      }
    };
  }, []);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      const video = videoRef.current;
      if (!video || event.target instanceof HTMLInputElement) {
        return;
      }

      switch (event.key.toLowerCase()) {
        case ' ':
        case 'k':
          event.preventDefault();
          if (video.paused) {
            void video.play();
          } else {
            video.pause();
          }
          break;
        case 'arrowleft':
          event.preventDefault();
          video.currentTime = Math.max(0, video.currentTime - 10);
          if (itemIdRef.current) {
            lastKnownPositionByItemRef.current[itemIdRef.current] = video.currentTime;
          }
          setTimelineState({
            itemId: itemIdRef.current,
            currentTime: video.currentTime,
            duration: video.duration || 0,
          });
          break;
        case 'arrowright':
          event.preventDefault();
          video.currentTime = Math.min(video.duration || Number.MAX_SAFE_INTEGER, video.currentTime + 10);
          if (itemIdRef.current) {
            lastKnownPositionByItemRef.current[itemIdRef.current] = video.currentTime;
          }
          setTimelineState({
            itemId: itemIdRef.current,
            currentTime: video.currentTime,
            duration: video.duration || 0,
          });
          break;
        case 'arrowup':
          event.preventDefault();
          video.volume = Math.min(1, (video.muted ? 0 : video.volume) + 0.05);
          video.muted = video.volume === 0;
          setVolumeLevel(video.volume);
          setIsMuted(video.muted);
          break;
        case 'arrowdown':
          event.preventDefault();
          video.volume = Math.max(0, (video.muted ? 0 : video.volume) - 0.05);
          video.muted = video.volume === 0;
          setVolumeLevel(video.volume);
          setIsMuted(video.muted);
          break;
        case 'm':
          event.preventDefault();
          video.muted = !video.muted;
          setIsMuted(video.muted);
          break;
        case 'f':
          event.preventDefault();
          if (document.fullscreenElement) {
            void document.exitFullscreen();
          } else {
            void video.parentElement?.requestFullscreen();
          }
          break;
        default:
          break;
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, []);

  const reportProgress = useCallback((
    positionSeconds: number,
    overrides?: Partial<{
      isMuted: boolean;
      isPlaying: boolean;
      audioStreamIndex: number | null;
      subtitleStreamIndex: number | null;
    }>,
  ) => {
    if (!itemId) {
      return;
    }

    const snapshot = {
      ...playbackSnapshotRef.current,
      ...overrides,
    };
    updateProgress.mutate({
      itemId,
      positionTicks: Math.round(positionSeconds * 10_000_000),
      audioStreamIndex: snapshot.audioStreamIndex ?? undefined,
      subtitleStreamIndex: snapshot.subtitleStreamIndex ?? undefined,
      isPaused: !snapshot.isPlaying,
      isMuted: snapshot.isMuted,
    });
  }, [itemId, updateProgress]);

  const finalizePlayback = useCallback((
    positionSeconds: number,
    options?: {
      navigateToNext?: boolean;
      showNextCountdown?: boolean;
    },
  ) => {
    const safePosition = Number.isFinite(positionSeconds) && positionSeconds >= 0 ? positionSeconds : 0;

    if (itemId) {
      lastKnownPositionByItemRef.current[itemId] = safePosition;
    }

    reportProgress(safePosition, { isPlaying: false });
    const snapshot = stopPayloadByItemRef.current[itemKey] ?? {};
    emitStoppedPlayback(
      {
        itemId: itemId ?? null,
        mediaSourceId: snapshot.mediaSourceId,
        playSessionId: snapshot.playSessionId,
      },
      safePosition,
    );

    startedPlaybackItemIdRef.current = null;
    autoSkippedSegmentsRef.current[itemKey] = new Set<string>();
    resumeBootstrapReportedRef.current[itemKey] = false;
    setPlayingState({ itemId: itemId ?? null, value: false });
    setBufferingState({ itemId: itemId ?? null, value: false });

    if (options?.navigateToNext && nextItem) {
      navigateToPlaybackItem(nextItem);
      return;
    }

    setNextCountdownItemId(options?.showNextCountdown && autoPlayNextEpisode && nextItemId ? (itemId ?? null) : null);
  }, [autoPlayNextEpisode, emitStoppedPlayback, itemId, itemKey, navigateToPlaybackItem, nextItem, nextItemId, reportProgress]);

  const maybeBootstrapResume = useCallback((positionSeconds: number) => {
    if (!itemId) {
      return;
    }

    if (positionSeconds < 5 || resumeBootstrapReportedRef.current[itemKey]) {
      return;
    }

    resumeBootstrapReportedRef.current[itemKey] = true;
    reportProgress(positionSeconds);
  }, [itemId, itemKey, reportProgress]);

  useEffect(() => {
    if (!isPlaying || !itemId) {
      return;
    }

    const interval = setInterval(() => {
      const video = videoRef.current;
      if (!video) {
        return;
      }
      reportProgress(video.currentTime);
    }, 10000);

    return () => clearInterval(interval);
  }, [itemId, isPlaying, reportProgress]);

  useEffect(() => {
    const trackedItemId = itemId;
    const lastKnownPositions = lastKnownPositionByItemRef.current;
    const stopPayloads = stopPayloadByItemRef.current;
    return () => {
      if (!trackedItemId) {
        return;
      }

      const snapshot = stopPayloads[trackedItemId] ?? {};
      emitStoppedPlayback(
        {
          itemId: trackedItemId,
          mediaSourceId: snapshot.mediaSourceId,
          playSessionId: snapshot.playSessionId,
        },
        lastKnownPositions[trackedItemId] ?? 0,
        true,
      );
      delete stopPayloads[trackedItemId];
    };
  }, [emitStoppedPlayback, itemId]);

  const handleLoadedMetadata = () => {
    const video = videoRef.current;
    if (!video || !itemId) {
      return;
    }

    let nextCurrentTime = 0;
    const pendingReload = streamReloadRequestRef.current.itemId === itemId
      ? streamReloadRequestRef.current
      : null;
    const lastKnownPosition = lastKnownPositionByItemRef.current[itemId] ?? 0;
    const resumePosition = item?.UserData?.PlaybackPositionTicks
      ? item.UserData.PlaybackPositionTicks / 10_000_000
      : 0;
    const preferredPosition = pendingReload?.position
      ?? lastKnownPosition
      ?? (restoredPositionItemIdRef.current !== itemId ? resumePosition : 0);
    if (preferredPosition > 0 && preferredPosition < video.duration - 5) {
      video.currentTime = preferredPosition;
      nextCurrentTime = preferredPosition;
    }
    restoredPositionItemIdRef.current = itemId;
    lastKnownPositionByItemRef.current[itemId] = nextCurrentTime || video.currentTime || 0;

    setTimelineState({
      itemId,
      currentTime: nextCurrentTime || video.currentTime || 0,
      duration: video.duration || 0,
    });
    setErrorItemId((current) => (current === itemId ? null : current));

    applyTrackSelections();
  };

  const requestPlay = async () => {
    const video = videoRef.current;
    if (!video) {
      return;
    }

    try {
      if (itemId) {
        setBufferingState({ itemId, value: video.readyState < HTMLMediaElement.HAVE_FUTURE_DATA });
      }
      await video.play();
    } catch {
      setShowControls(true);
    }
  };

  const togglePlay = () => {
    const video = videoRef.current;
    if (!video) {
      return;
    }

    if (video.paused) {
      void requestPlay();
      return;
    }

    video.pause();
  };

  const toggleMute = () => {
    const video = videoRef.current;
    if (!video) {
      return;
    }

    video.muted = !video.muted;
    setIsMuted(video.muted);
  };

  const handleVolumeChange = (value: number) => {
    const video = videoRef.current;
    if (!video) {
      return;
    }

    video.volume = value;
    video.muted = value === 0;
    setVolumeLevel(value);
    setIsMuted(video.muted);
  };

  const handlePlaybackRateChange = (value: number) => {
    const video = videoRef.current;
    if (!video) {
      return;
    }

    video.playbackRate = value;
    setPlaybackRateValue(value);
    setPanelState({ itemId: itemId ?? null, panel: null });
  };

  const handleMouseMove = () => {
    setShowControls(true);
    if (controlsTimer.current !== null) {
      clearTimeout(controlsTimer.current);
    }
    controlsTimer.current = setTimeout(() => {
      if (isPlaying && openPanel === null) {
        setShowControls(false);
      }
    }, 3000);
  };

  const handleSeek = (e: React.ChangeEvent<HTMLInputElement>) => {
    const video = videoRef.current;
    if (!video) {
      return;
    }

    const nextTime = Number.parseFloat(e.target.value);
    video.currentTime = nextTime;
    if (itemId) {
      lastKnownPositionByItemRef.current[itemId] = nextTime;
    }
    setTimelineState({
      itemId: itemId ?? null,
      currentTime: nextTime,
      duration: video.duration || 0,
    });
  };

  const seekBy = (seconds: number) => {
    const video = videoRef.current;
    if (!video) {
      return;
    }

    const nextTime = Math.min(Math.max(0, video.currentTime + seconds), video.duration || video.currentTime + seconds);
    video.currentTime = nextTime;
    if (itemId) {
      lastKnownPositionByItemRef.current[itemId] = nextTime;
    }
    setTimelineState({
      itemId: itemId ?? null,
      currentTime: nextTime,
      duration: video.duration || 0,
    });
  };

  const prepareStreamReload = (position: number, shouldResumePlayback: boolean) => {
    const video = videoRef.current;
    if (itemId) {
      lastKnownPositionByItemRef.current[itemId] = position;
    }
    if (video) {
      video.pause();
    }
    setPlayingState({ itemId: itemId ?? null, value: false });
    startedPlaybackItemIdRef.current = null;
    streamReloadRequestRef.current = {
      itemId: itemId ?? null,
      shouldPlay: shouldResumePlayback,
      position,
    };
    setPanelState({ itemId: itemId ?? null, panel: null });
    setErrorItemId(null);
    setBufferingState({ itemId: itemId ?? null, value: true });
  };

  const handleAudioSelection = (streamIndex: number) => {
    if (selectedAudioIndex === streamIndex) {
      return;
    }

    const currentPosition = videoRef.current?.currentTime ?? currentTime;
    prepareStreamReload(currentPosition, isPlaying);
    setAudioSelectionOverrides((current) => ({ ...current, [itemKey]: streamIndex }));
    reportProgress(currentPosition, { audioStreamIndex: streamIndex });
  };

  const handleSubtitleSelection = (streamIndex: number | null) => {
    if (selectedSubtitleIndex === streamIndex) {
      return;
    }

    const currentPosition = videoRef.current?.currentTime ?? currentTime;
    prepareStreamReload(currentPosition, isPlaying);
    setSubtitleSelectionOverrides((current) => ({
      ...current,
      [itemKey]: streamIndex === null ? 'off' : streamIndex,
    }));
    reportProgress(currentPosition, { subtitleStreamIndex: streamIndex });
  };

  const toggleFullscreen = () => {
    const container = videoRef.current?.parentElement;
    if (!container) {
      return;
    }

    if (document.fullscreenElement) {
      void document.exitFullscreen();
    } else {
      void container.requestFullscreen();
    }
  };

  const activeSegment = useMemo(
    () =>
      segmentsData?.Items?.find(
        (segment) =>
          currentTime >= segment.StartTicks / 10_000_000 &&
          currentTime < segment.EndTicks / 10_000_000,
      ),
    [currentTime, segmentsData?.Items],
  );
  const shouldAutoSkipActiveSegment = useMemo(
    () => Boolean(
      activeSegment && parseBooleanPref(customPlayerPrefs[segmentPreferenceKey(activeSegment.Type)], false),
    ),
    [activeSegment, customPlayerPrefs],
  );
  const activeSegmentType = activeSegment?.Type.trim().toLowerCase() ?? '';
  const shouldShowFallbackEpisodeSkip = !activeSegment
    && Boolean(nextItemId)
    && !showNextCountdown
    && showSkipOverlay
    && duration > 0
    && currentTime >= Math.max(duration - 45, duration * 0.92);
  const skipButtonLabel = (activeSegmentType === 'outro' && nextItemId) || shouldShowFallbackEpisodeSkip
    ? 'Next episode'
    : activeSegment
      ? segmentLabel(activeSegment.Type)
      : 'Skip segment';
  const canShowSkipButton = useMemo(() => {
    if (shouldShowFallbackEpisodeSkip) {
      return true;
    }
    if (!activeSegment || !showSkipOverlay || shouldAutoSkipActiveSegment || showNextCountdown) {
      return false;
    }

    const segmentEndTime = activeSegment.EndTicks / 10_000_000;
    const remainingSegment = segmentEndTime - currentTime;
    const remainingPlayback = duration > 0 ? duration - currentTime : remainingSegment;

    return remainingSegment > 1.25 && remainingPlayback > 1.25;
  }, [activeSegment, currentTime, duration, shouldAutoSkipActiveSegment, shouldShowFallbackEpisodeSkip, showNextCountdown, showSkipOverlay]);

  const handleSkipSegment = useCallback((mode: 'manual' | 'auto') => {
    const video = videoRef.current;
    if (!video) {
      return;
    }

    if (!activeSegment && shouldShowFallbackEpisodeSkip && nextItemId) {
      finalizePlayback(video.duration || video.currentTime || currentTime, {
        navigateToNext: true,
        showNextCountdown: false,
      });
      return;
    }

    if (!activeSegment) {
      return;
    }

    const segmentType = activeSegment.Type.trim().toLowerCase();
    const segmentEndTime = activeSegment.EndTicks / 10_000_000;
    const nextTime = Math.max(
      video.currentTime,
      Math.min(video.duration > 0 ? Math.max(video.duration - 0.05, 0) : segmentEndTime, segmentEndTime),
    );

    if (segmentType === 'outro' && nextItemId && (mode === 'manual' || autoPlayNextEpisode)) {
      finalizePlayback(video.duration || video.currentTime || currentTime, {
        navigateToNext: true,
        showNextCountdown: false,
      });
      return;
    }

    video.currentTime = nextTime;
    if (itemId) {
      lastKnownPositionByItemRef.current[itemId] = nextTime;
    }
    setTimelineState({
      itemId: itemId ?? null,
      currentTime: nextTime,
      duration: video.duration || duration || nextTime,
    });
    reportProgress(nextTime);
  }, [activeSegment, autoPlayNextEpisode, currentTime, duration, finalizePlayback, itemId, nextItemId, reportProgress, shouldShowFallbackEpisodeSkip]);

  useEffect(() => {
    if (!activeSegment || !shouldAutoSkipActiveSegment) {
      return;
    }

    const video = videoRef.current;
    const skippedSegments = autoSkippedSegmentsRef.current[itemKey] ?? (autoSkippedSegmentsRef.current[itemKey] = new Set<string>());
    if (!video || skippedSegments.has(activeSegment.Id)) {
      return;
    }

    skippedSegments.add(activeSegment.Id);
    const frameId = requestAnimationFrame(() => {
      handleSkipSegment('auto');
    });

    return () => cancelAnimationFrame(frameId);
  }, [activeSegment, handleSkipSegment, itemKey, shouldAutoSkipActiveSegment]);

  const handleRootPointerDownCapture = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!openPanel) {
      return;
    }

    const target = event.target as HTMLElement | null;
    if (!target) {
      return;
    }

    if (!isPanelOrTriggerTarget(target)) {
      setPanelState({ itemId: itemId ?? null, panel: null });
    }
  };

  const handleRootClick = (event: React.MouseEvent<HTMLDivElement>) => {
    const target = event.target as HTMLElement | null;
    if (!target) {
      return;
    }

    if (isPlayerInteractiveTarget(target)) {
      return;
    }

    if (isPanelOrTriggerTarget(target)) {
      return;
    }

    togglePlay();
  };

  return {
    videoRef,
    previewVideoRef,
    previewCanvasRef,
    timelineRef,
    previewSeekTimerRef,
    item,
    itemId,
    playbackInfo,
    primarySource,
    audioStreams,
    subtitleStreams,
    defaultAudioStreamIndex,
    nextItem,
    nextItemId,
    posterUrl,
    isPlaying,
    isMuted,
    showControls,
    currentTime,
    duration,
    volumeLevel,
    playbackRateValue,
    openPanel,
    showSettings,
    showAudioMenu,
    showSubtitleMenu,
    showEpisodePanel,
    isBuffering,
    hasError,
    showNextCountdown,
    selectedAudioIndex,
    selectedSubtitleIndex,
    streamUrl,
    showPreview,
    previewTime,
    previewLeft,
    previewFrame,
    controlsVisible,
    isCompatibilityBlocked,
    seriesContextId,
    seriesContextName,
    activeSegment,
    canShowSkipButton,
    skipButtonLabel,
    playingState,
    setPlayingState,
    setIsMuted,
    setShowControls,
    timelineState,
    setTimelineState,
    setVolumeLevel,
    setPlaybackRateValue,
    panelState,
    setPanelState,
    bufferingState,
    setBufferingState,
    setErrorItemId,
    setNextCountdownItemId,
    audioSelectionOverrides,
    setAudioSelectionOverrides,
    subtitleSelectionOverrides,
    setSubtitleSelectionOverrides,
    previewState,
    setPreviewState,
    navigateToPlaybackItem,
    isPanelOrTriggerTarget,
    isPlayerInteractiveTarget,
    sendPlaybackEvent,
    emitStoppedPlayback,
    applyTrackSelections,
    reportProgress,
    finalizePlayback,
    maybeBootstrapResume,
    handleLoadedMetadata,
    requestPlay,
    togglePlay,
    toggleMute,
    handleVolumeChange,
    handlePlaybackRateChange,
    handleMouseMove,
    handleSeek,
    seekBy,
    handleAudioSelection,
    handleSubtitleSelection,
    toggleFullscreen,
    handleSkipSegment,
    handleRootPointerDownCapture,
    handleRootClick,
    navigate,
    itemKey,
    autoSkippedSegmentsRef,
    stoppedPlaybackItemIdRef,
    startedPlaybackItemIdRef,
    shouldAttemptAutoplay,
    autoplayAttemptedItemIdRef,
    streamReloadRequestRef,
    autoPlayNextEpisode,
    timelineAnimationFrameRef,
    lastKnownPositionByItemRef,
    capturePreviewFrame,
  };
}
