import { useCallback, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import { LoaderCircle } from 'lucide-react';
import { NextEpisodeCountdown } from '@/apps/user/components/player/NextEpisodeCountdown';
import { buildAudioLabel, buildSubtitleLabel } from './utils';
import { usePlaybackEngine } from './usePlaybackEngine';
import { PlayerVideo } from './PlayerVideo';
import { PlayerControls } from './PlayerControls';
import { PlayerPanels } from './PlayerPanels';
import { PlayerSkip } from './PlayerSkip';

export function Player() {
  const navigate = useNavigate();
  const engine = usePlaybackEngine();

  const {
    item,
    itemId,
    posterUrl,
    streamUrl,
    isPlaying,
    isMuted,
    currentTime,
    duration,
    volumeLevel,
    playbackRateValue,
    controlsVisible,
    showAudioMenu,
    showSubtitleMenu,
    showSettings,
    showEpisodePanel,
    seriesContextId,
    seriesContextName,
    audioStreams,
    subtitleStreams,
    selectedAudioIndex,
    selectedSubtitleIndex,
    isBuffering,
    hasError,
    isCompatibilityBlocked,
    showNextCountdown,
    autoPlayNextEpisode,
    nextItem,
    activeSegment,
    canShowSkipButton,
    skipButtonLabel,
    videoRef,
    togglePlay,
    toggleMute,
    handleVolumeChange,
    handlePlaybackRateChange,
    handleSeek,
    seekBy,
    toggleFullscreen,
    handleAudioSelection,
    handleSubtitleSelection,
    handleSkipSegment,
    handleLoadedMetadata,
    handleMouseMove,
    handleRootPointerDownCapture,
    handleRootClick,
    setPlayingState,
    setNextCountdownItemId,
    setPanelState,
    setBufferingState,
    setErrorItemId,
    reportProgress,
    finalizePlayback,
    maybeBootstrapResume,
    sendPlaybackEvent,
    primarySource,
    playbackInfo,
    itemKey,
    autoSkippedSegmentsRef,
    stoppedPlaybackItemIdRef,
    startedPlaybackItemIdRef,
    shouldAttemptAutoplay,
    autoplayAttemptedItemIdRef,
    streamReloadRequestRef,
    requestPlay,
    setTimelineState,
    timelineAnimationFrameRef,
    lastKnownPositionByItemRef,
  } = engine;

  const timelineRef = useRef<HTMLDivElement>(null);

  const resolveTimelinePosition = useCallback((clientX: number) => {
    const tl = timelineRef.current;
    if (!tl || !duration) return null;
    const rect = tl.getBoundingClientRect();
    if (rect.width <= 0) return null;
    const ratio = Math.min(Math.max((clientX - rect.left) / rect.width, 0), 1);
    return { left: ratio * rect.width, time: ratio * duration };
  }, [duration]);

  const handleTimelineSeek = useCallback((e: React.MouseEvent<HTMLDivElement>) => {
    const video = videoRef.current;
    const pos = resolveTimelinePosition(e.clientX);
    if (!video || !pos) return;
    video.currentTime = pos.time;
    if (itemId) lastKnownPositionByItemRef.current[itemId] = pos.time;
    setTimelineState({ itemId: itemId ?? null, currentTime: pos.time, duration: video.duration || 0 });
  }, [itemId, lastKnownPositionByItemRef, resolveTimelinePosition, setTimelineState, videoRef]);

  const handleNavigateBack = useCallback(() => {
    setNextCountdownItemId(null);
    navigate('/', { replace: true });
  }, [navigate, setNextCountdownItemId]);

  const handlePanelToggle = useCallback((panel: 'audio' | 'subtitle' | 'settings' | 'episodes' | null) => {
    setPanelState({ itemId: itemId ?? null, panel });
  }, [itemId, setPanelState]);

  return (
    <div
      className={`relative flex h-screen w-full items-center justify-center overflow-hidden bg-black text-white ${
        isPlaying && !controlsVisible ? 'cursor-none' : 'cursor-default'
      }`}
      onMouseMove={handleMouseMove}
      onPointerDownCapture={handleRootPointerDownCapture}
      onClick={handleRootClick}
    >
      {!isPlaying && <div className="pointer-events-none absolute inset-0 bg-black/36" />}

      <PlayerVideo
        videoRef={videoRef}
        streamUrl={streamUrl}
        posterUrl={posterUrl}
        itemId={itemId}
        onTimeUpdate={(e) => {
          const video = e.currentTarget;
          if (timelineAnimationFrameRef.current !== null) cancelAnimationFrame(timelineAnimationFrameRef.current);
          timelineAnimationFrameRef.current = requestAnimationFrame(() => {
            if (itemId) lastKnownPositionByItemRef.current[itemId] = video.currentTime;
            setTimelineState({ itemId: itemId ?? null, currentTime: video.currentTime, duration: video.duration || 0 });
            maybeBootstrapResume(video.currentTime);
          });
        }}
        onEnded={() => {
          const v = videoRef.current;
          finalizePlayback(v?.duration || v?.currentTime || currentTime, { showNextCountdown: true });
        }}
        onLoadedMetadata={handleLoadedMetadata}
        onWaiting={() => setBufferingState({ itemId: itemId ?? null, value: true })}
        onCanPlay={() => {
          setBufferingState({ itemId: itemId ?? null, value: false });
          if (streamReloadRequestRef.current.itemId === itemId) {
            const sp = streamReloadRequestRef.current.shouldPlay;
            streamReloadRequestRef.current = { itemId: null, shouldPlay: false, position: 0 };
            if (sp) void requestPlay();
            return;
          }
          if (shouldAttemptAutoplay && autoplayAttemptedItemIdRef.current !== itemId) {
            autoplayAttemptedItemIdRef.current = itemId ?? null;
            void requestPlay();
          }
        }}
        onPlaying={() => {
          setPlayingState({ itemId: itemId ?? null, value: true });
          setNextCountdownItemId(null);
          setBufferingState({ itemId: itemId ?? null, value: false });
          if ((videoRef.current?.currentTime ?? 0) <= 1.5) {
            autoSkippedSegmentsRef.current[itemKey] = new Set<string>();
            stoppedPlaybackItemIdRef.current = null;
          }
          if (startedPlaybackItemIdRef.current !== itemId && itemId) {
            startedPlaybackItemIdRef.current = itemId;
            sendPlaybackEvent('/Sessions/Playing', {
              CanSeek: true, ItemId: itemId, MediaSourceId: primarySource?.Id,
              PlaySessionId: playbackInfo?.PlaySessionId,
              PositionTicks: Math.round((videoRef.current?.currentTime ?? 0) * 10_000_000),
              AudioStreamIndex: selectedAudioIndex ?? undefined,
              SubtitleStreamIndex: selectedSubtitleIndex ?? undefined,
              IsPaused: false, IsMuted: isMuted, PlayMethod: 'DirectPlay',
            });
          }
        }}
        onPause={() => {
          const v = videoRef.current;
          setPlayingState({ itemId: itemId ?? null, value: false });
          if (v) {
            if (itemId) lastKnownPositionByItemRef.current[itemId] = v.currentTime;
            reportProgress(v.currentTime, { isPlaying: false });
          }
        }}
        onError={() => {
          setErrorItemId(itemId ?? null);
          setBufferingState({ itemId: itemId ?? null, value: false });
        }}
      />

      <PlayerSkip
        activeSegment={activeSegment}
        canShowSkipButton={canShowSkipButton}
        skipButtonLabel={skipButtonLabel}
        currentTime={currentTime}
        onSkip={() => handleSkipSegment('manual')}
      />

      {showNextCountdown && autoPlayNextEpisode && nextItem && (
        <NextEpisodeCountdown key={nextItem?.Id ?? 'next-episode'} nextItem={nextItem} onCancel={() => setNextCountdownItemId(null)} />
      )}

      {!isCompatibilityBlocked && isBuffering && !hasError && (
        <div className="absolute inset-0 z-20 flex items-center justify-center bg-black/20">
          <LoaderCircle className="h-10 w-10 animate-spin text-white/85" />
        </div>
      )}

      {isCompatibilityBlocked && (
        <div className="absolute inset-0 z-20 flex items-center justify-center bg-black/76">
          <div className="max-w-lg rounded-3xl border border-white/10 bg-netflix-dark/92 p-8 text-center shadow-2xl">
            <p className="text-xl font-semibold">This item is not ready for web playback yet</p>
            <p className="mt-3 text-sm leading-6 text-white/60">
              The backend marked this file as not having a compatible direct-play stream yet. Once remux finishes into MP4 H.264/AAC, playback should open normally.
            </p>
          </div>
        </div>
      )}

      {hasError && !isCompatibilityBlocked && (
        <div className="absolute inset-0 z-20 flex items-center justify-center bg-black/70">
          <div className="rounded-3xl border border-white/10 bg-netflix-dark/90 p-8 text-center shadow-2xl">
            <p className="text-xl font-semibold">Unable to load the video</p>
            <p className="mt-2 text-sm text-white/60">Check the item and try again in a moment.</p>
          </div>
        </div>
      )}

      <PlayerControls
        item={item}
        isPlaying={isPlaying}
        isMuted={isMuted}
        currentTime={currentTime}
        duration={duration}
        volumeLevel={volumeLevel}
        playbackRateValue={playbackRateValue}
        controlsVisible={controlsVisible}
        showAudioMenu={showAudioMenu}
        showSubtitleMenu={showSubtitleMenu}
        showSettings={showSettings}
        showEpisodePanel={showEpisodePanel}
        seriesContextId={seriesContextId}
        audioStreams={audioStreams}
        subtitleStreams={subtitleStreams}
        selectedAudioIndex={selectedAudioIndex}
        selectedSubtitleIndex={selectedSubtitleIndex}
        onTogglePlay={togglePlay}
        onSeek={handleSeek}
        onSeekBy={seekBy}
        onToggleMute={toggleMute}
        onVolumeChange={handleVolumeChange}
        onPlaybackRateChange={handlePlaybackRateChange}
        onAudioSelection={handleAudioSelection}
        onSubtitleSelection={handleSubtitleSelection}
        onToggleFullscreen={toggleFullscreen}
        onPanelToggle={handlePanelToggle}
        onNavigateBack={handleNavigateBack}
        buildAudioLabel={buildAudioLabel}
        buildSubtitleLabel={buildSubtitleLabel}
        isBuffering={isBuffering}
        isCompatibilityBlocked={isCompatibilityBlocked}
        timelineRef={timelineRef}
        onTimelineSeek={handleTimelineSeek}
        onMouseMove={handleMouseMove}
      />

      <PlayerPanels
        showEpisodePanel={showEpisodePanel}
        seriesContextId={seriesContextId}
        seriesContextName={seriesContextName}
        currentEpisodeId={item?.Id}
        onPanelClose={() => setPanelState({ itemId: itemId ?? null, panel: null })}
      />
    </div>
  );
}
