import { EpisodeBrowser } from '@/apps/user/components/media/EpisodeBrowser';

interface PlayerPanelsProps {
  showEpisodePanel: boolean;
  seriesContextId: string | undefined;
  seriesContextName: string | undefined;
  currentEpisodeId: string | undefined;
  onPanelClose: () => void;
}

export function PlayerPanels(props: PlayerPanelsProps) {
  const {
    showEpisodePanel,
    seriesContextId,
    seriesContextName,
    currentEpisodeId,
    onPanelClose,
  } = props;

  if (!showEpisodePanel || !seriesContextId) {
    return null;
  }

  return (
    <div
      data-player-panel-root="true"
      data-no-player-toggle="true"
      className="absolute right-4 top-20 z-30 h-[min(72vh,760px)] w-[min(94vw,460px)] overflow-hidden rounded-[2rem] border border-white/10 bg-netflix-dark/96 shadow-2xl backdrop-blur-md"
      onClick={(event) => event.stopPropagation()}
    >
      <EpisodeBrowser
        seriesId={seriesContextId}
        seriesName={seriesContextName}
        currentEpisodeId={currentEpisodeId}
        compact
        replaceNavigation
        onEpisodeSelect={onPanelClose}
      />
    </div>
  );
}
