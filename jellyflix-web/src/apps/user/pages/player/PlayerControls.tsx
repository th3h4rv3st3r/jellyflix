import {
  ArrowLeft,
  Captions,
  Languages,
  List,
  Maximize,
  Pause,
  Play,
  RotateCcw,
  RotateCw,
  Settings,
  Volume2,
  VolumeX,
} from 'lucide-react';
import type { MediaStream } from '@/lib/api/types';
import { formatClockTime } from './utils';

interface PlayerControlsProps {
  item: {
    Name?: string;
    SeriesName?: string;
    ParentIndexNumber?: number;
    IndexNumber?: number;
  } | undefined;
  isPlaying: boolean;
  isMuted: boolean;
  currentTime: number;
  duration: number;
  volumeLevel: number;
  playbackRateValue: number;
  controlsVisible: boolean;
  showAudioMenu: boolean;
  showSubtitleMenu: boolean;
  showSettings: boolean;
  showEpisodePanel: boolean;
  seriesContextId: string | undefined;
  audioStreams: MediaStream[];
  subtitleStreams: MediaStream[];
  selectedAudioIndex: number | null;
  selectedSubtitleIndex: number | null;
  onTogglePlay: () => void;
  onSeek: (e: React.ChangeEvent<HTMLInputElement>) => void;
  onSeekBy: (seconds: number) => void;
  onToggleMute: () => void;
  onVolumeChange: (value: number) => void;
  onPlaybackRateChange: (value: number) => void;
  onAudioSelection: (streamIndex: number) => void;
  onSubtitleSelection: (streamIndex: number | null) => void;
  onToggleFullscreen: () => void;
  onPanelToggle: (panel: 'audio' | 'subtitle' | 'settings' | 'episodes' | null) => void;
  onNavigateBack: () => void;
  buildAudioLabel: (stream: MediaStream) => string;
  buildSubtitleLabel: (stream: MediaStream) => string;
  isBuffering: boolean;
  isCompatibilityBlocked: boolean;
  timelineRef: React.RefObject<HTMLDivElement | null>;
  onTimelineSeek: (event: React.MouseEvent<HTMLDivElement>) => void;
  onMouseMove: () => void;
}

export function PlayerControls(props: PlayerControlsProps) {
  const {
    item,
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
    audioStreams,
    subtitleStreams,
    selectedAudioIndex,
    selectedSubtitleIndex,
    onTogglePlay,
    onSeek,
    onSeekBy,
    onToggleMute,
    onVolumeChange,
    onPlaybackRateChange,
    onAudioSelection,
    onSubtitleSelection,
    onToggleFullscreen,
    onPanelToggle,
    onNavigateBack,
    buildAudioLabel,
    buildSubtitleLabel,
    isBuffering,
    isCompatibilityBlocked,
    timelineRef,
    onTimelineSeek,
    onMouseMove,
  } = props;

  return (
    <div
      className={`absolute inset-0 transition-opacity duration-200 ${
        controlsVisible ? 'opacity-100' : 'pointer-events-none opacity-0'
      }`}
      onMouseMove={onMouseMove}
    >
      {controlsVisible && <div className="pointer-events-none absolute inset-x-0 top-0 h-24 bg-gradient-to-b from-black/72 via-black/28 to-transparent" />}

      <button
        className="absolute left-4 top-4 z-30 rounded-xl p-2 transition-colors hover:bg-white/10"
        onClick={(e) => {
          e.stopPropagation();
          onNavigateBack();
        }}
      >
        <ArrowLeft className="w-6 h-6" />
      </button>

      {item && (
        <div className="absolute left-16 right-6 top-4 z-20 flex items-start justify-between gap-6">
          <div>
            <p className="text-[11px] uppercase tracking-[0.24em] text-white/40">Direct Play</p>
            <h2 className="mt-1 text-lg font-semibold md:text-2xl">{item.Name}</h2>
            {item.SeriesName && (
              <p className="mt-2 text-xs text-white/62 md:text-sm">
                {item.SeriesName}
                {' · '}
                S{String(item.ParentIndexNumber ?? 1).padStart(2, '0')}
                E{String(item.IndexNumber ?? 1).padStart(2, '0')}
              </p>
            )}
          </div>
        </div>
      )}

      <div className="absolute inset-x-0 bottom-0 px-4 pb-5 pt-14 md:px-8">
        {controlsVisible && <div className="pointer-events-none absolute inset-x-0 bottom-0 h-40 bg-gradient-to-t from-black/82 via-black/32 to-transparent" />}
        <div className="relative">
        <div className="mb-2 flex justify-end pr-1 text-xs font-medium text-white/76">
          {formatClockTime(currentTime)} / {formatClockTime(duration)}
        </div>
        <div
          ref={timelineRef}
          className="relative mb-5"
          onClick={onTimelineSeek}
        >
          <div className="pointer-events-none absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 overflow-hidden rounded-full bg-white/12">
            <div
              className="h-full rounded-full bg-white/92"
              style={{ width: `${duration > 0 ? (currentTime / duration) * 100 : 0}%` }}
            />
          </div>

          <input
            type="range"
            min={0}
            max={duration || 0}
            value={currentTime}
            onChange={onSeek}
            className="player-timeline relative z-10 h-5 w-full cursor-pointer"
            onClick={(e) => e.stopPropagation()}
          />
        </div>

        <div className="flex items-center justify-between gap-4">
          <div className="flex items-center gap-2 md:gap-3">
            <button
              type="button"
              data-no-player-toggle="true"
              className="rounded-[1rem] border border-white/10 bg-black/36 p-3 text-white transition-colors hover:bg-black/56"
              onClick={(e) => {
                e.stopPropagation();
                onTogglePlay();
              }}
            >
              {isPlaying ? <Pause className="h-5 w-5 fill-current" /> : <Play className="h-5 w-5 fill-current" />}
            </button>
            <button
              type="button"
              data-no-player-toggle="true"
              className="rounded-[1rem] p-3 text-white/84 transition-colors hover:bg-black/38"
              onClick={(e) => {
                e.stopPropagation();
                onSeekBy(-10);
              }}
            >
              <RotateCcw className="h-5 w-5" />
            </button>
            <button
              type="button"
              data-no-player-toggle="true"
              className="rounded-[1rem] p-3 text-white/84 transition-colors hover:bg-black/38"
              onClick={(e) => {
                e.stopPropagation();
                onSeekBy(10);
              }}
            >
              <RotateCw className="h-5 w-5" />
            </button>
            <button
              type="button"
              data-no-player-toggle="true"
              className="rounded-[1rem] p-3 text-white transition-colors hover:bg-black/38"
              onClick={(e) => {
                e.stopPropagation();
                onToggleMute();
              }}
            >
              {isMuted ? <VolumeX className="h-5 w-5" /> : <Volume2 className="h-5 w-5" />}
            </button>
            <input
              type="range"
              min={0}
              max={1}
              step={0.05}
              value={isMuted ? 0 : volumeLevel}
              onChange={(e) => onVolumeChange(Number(e.target.value))}
              onClick={(e) => e.stopPropagation()}
              className="player-volume-slider w-24"
              style={{
                background: `linear-gradient(90deg, rgba(255,255,255,0.96) 0%, rgba(255,255,255,0.96) ${(isMuted ? 0 : volumeLevel) * 100}%, rgba(255,255,255,0.16) ${(isMuted ? 0 : volumeLevel) * 100}%, rgba(255,255,255,0.16) 100%)`,
              }}
            />
          </div>

          <div className="flex items-center gap-2 md:gap-3">
            {audioStreams.length > 0 && (
              <div className="relative">
                <button
                  type="button"
                  data-player-panel-trigger="true"
                  data-no-player-toggle="true"
                  className={`rounded-[1rem] p-3 transition-colors ${showAudioMenu ? 'bg-black/52 text-white' : 'text-white/80 hover:bg-black/38'}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    onPanelToggle(showAudioMenu ? null : 'audio');
                  }}
                >
                  <Languages className="h-5 w-5" />
                </button>

                {showAudioMenu && (
                  <div
                    data-player-panel-root="true"
                    data-no-player-toggle="true"
                    className="panel-scrollbar absolute bottom-14 right-0 w-80 rounded-2xl border border-white/10 bg-[#101113]/96 p-2 shadow-2xl"
                    onClick={(e) => e.stopPropagation()}
                  >
                    <p className="px-3 py-2 text-[11px] uppercase tracking-[0.2em] text-white/40">Áudio</p>
                    <div className="max-h-72 overflow-y-auto pr-1">
                      {audioStreams.map((stream, index) => {
                        const streamIndex = stream.Index ?? index;
                        const active = selectedAudioIndex === streamIndex;
                        return (
                          <button
                            key={`audio-${streamIndex}`}
                            type="button"
                            onClick={() => {
                              onAudioSelection(streamIndex);
                              onPanelToggle(null);
                            }}
                            className={`flex w-full items-center justify-between rounded-xl px-3 py-2 text-sm transition-colors ${
                              active ? 'bg-white/10 text-white' : 'text-white/65 hover:bg-white/8'
                            }`}
                          >
                            <span className="truncate pr-4 text-left">
                              {buildAudioLabel(stream)}
                            </span>
                            {active && <span className="text-white/72">ativo</span>}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                )}
              </div>
            )}

            {subtitleStreams.length > 0 && (
              <div className="relative">
                <button
                  type="button"
                  data-player-panel-trigger="true"
                  data-no-player-toggle="true"
                  className={`rounded-[1rem] p-3 transition-colors ${showSubtitleMenu ? 'bg-black/52 text-white' : 'text-white/80 hover:bg-black/38'}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    onPanelToggle(showSubtitleMenu ? null : 'subtitle');
                  }}
                >
                  <Captions className="h-5 w-5" />
                </button>

                {showSubtitleMenu && (
                  <div
                    data-player-panel-root="true"
                    data-no-player-toggle="true"
                    className="panel-scrollbar absolute bottom-14 right-0 w-80 rounded-2xl border border-white/10 bg-[#101113]/96 p-2 shadow-2xl"
                    onClick={(e) => e.stopPropagation()}
                  >
                    <p className="px-3 py-2 text-[11px] uppercase tracking-[0.2em] text-white/40">Subtitles</p>
                    <div className="max-h-72 overflow-y-auto pr-1">
                      <button
                        type="button"
                        onClick={() => {
                          onSubtitleSelection(null);
                          onPanelToggle(null);
                        }}
                        className={`flex w-full items-center justify-between rounded-xl px-3 py-2 text-sm transition-colors ${
                          selectedSubtitleIndex === null ? 'bg-white/10 text-white' : 'text-white/65 hover:bg-white/8'
                        }`}
                      >
                        <span>Desativadas</span>
                        {selectedSubtitleIndex === null && <span className="text-white/72">ativo</span>}
                      </button>
                      {subtitleStreams.map((stream, index) => {
                        const streamIndex = stream.Index ?? index;
                        const active = selectedSubtitleIndex === streamIndex;
                        return (
                          <button
                            key={`subtitle-${streamIndex}`}
                            type="button"
                            onClick={() => {
                              onSubtitleSelection(streamIndex);
                              onPanelToggle(null);
                            }}
                            className={`flex w-full items-center justify-between rounded-xl px-3 py-2 text-sm transition-colors ${
                              active ? 'bg-white/10 text-white' : 'text-white/65 hover:bg-white/8'
                            }`}
                          >
                            <span className="truncate pr-4 text-left">
                              {buildSubtitleLabel(stream)}
                            </span>
                            {active && <span className="text-white/72">ativo</span>}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                )}
              </div>
            )}

            <div className="relative">
              <button
                type="button"
                data-player-panel-trigger="true"
                data-no-player-toggle="true"
                className={`rounded-[1rem] p-3 transition-colors ${showSettings ? 'bg-black/52 text-white' : 'text-white/80 hover:bg-black/38'}`}
                onClick={(e) => {
                  e.stopPropagation();
                  onPanelToggle(showSettings ? null : 'settings');
                }}
              >
                <Settings className="h-5 w-5" />
              </button>

              {showSettings && (
                <div
                  data-player-panel-root="true"
                  data-no-player-toggle="true"
                  className="absolute bottom-14 right-0 w-72 rounded-2xl border border-white/10 bg-[#101113]/96 p-2 shadow-2xl"
                  onClick={(e) => e.stopPropagation()}
                >
                  <p className="px-3 py-2 text-[11px] uppercase tracking-[0.2em] text-white/40">Velocidade</p>
                  {[0.75, 1, 1.25, 1.5, 2].map((value) => (
                    <button
                      key={value}
                      type="button"
                      onClick={() => onPlaybackRateChange(value)}
                      className={`flex w-full items-center justify-between rounded-xl px-3 py-2 text-sm transition-colors ${
                        playbackRateValue === value ? 'bg-white/10 text-white' : 'text-white/65 hover:bg-white/8'
                      }`}
                    >
                      <span>{value}x</span>
                      {playbackRateValue === value && <span className="text-white/72">ativo</span>}
                    </button>
                  ))}
                </div>
              )}
            </div>

            {seriesContextId && (
              <button
                type="button"
                data-player-panel-trigger="true"
                data-no-player-toggle="true"
                className={`rounded-[1rem] p-3 transition-colors ${showEpisodePanel ? 'bg-black/52 text-white' : 'text-white/80 hover:bg-black/38'}`}
                onClick={(e) => {
                  e.stopPropagation();
                  onPanelToggle(showEpisodePanel ? null : 'episodes');
                }}
              >
                <List className="h-5 w-5" />
              </button>
            )}

            <button
              type="button"
              data-no-player-toggle="true"
              className="rounded-[1rem] p-3 text-white/80 transition-colors hover:bg-black/38 hover:text-white"
              onClick={(e) => {
                e.stopPropagation();
                onToggleFullscreen();
              }}
            >
              <Maximize className="h-5 w-5" />
            </button>
          </div>
        </div>
      </div>
    </div>

      {!isPlaying && !isBuffering && !isCompatibilityBlocked && (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            onTogglePlay();
          }}
          data-no-player-toggle="true"
          className="absolute left-1/2 top-1/2 z-20 flex h-24 w-24 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-[1.75rem] border border-white/14 bg-black/42 text-white shadow-2xl transition-transform hover:scale-[1.03] hover:bg-black/58"
        >
          <Play className="h-9 w-9 fill-current" />
        </button>
      )}
    </div>
  );
}
