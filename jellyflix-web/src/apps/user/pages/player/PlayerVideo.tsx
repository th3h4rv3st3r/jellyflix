interface PlayerVideoProps {
  videoRef: React.RefObject<HTMLVideoElement | null>;
  streamUrl: string;
  posterUrl: string | undefined;
  itemId: string | undefined;
  onTimeUpdate: (e: React.SyntheticEvent<HTMLVideoElement>) => void;
  onEnded: () => void;
  onLoadedMetadata: () => void;
  onWaiting: () => void;
  onCanPlay: () => void;
  onPlaying: () => void;
  onPause: () => void;
  onError: () => void;
}

export function PlayerVideo(props: PlayerVideoProps) {
  const {
    videoRef,
    streamUrl,
    posterUrl,
    itemId,
    onTimeUpdate,
    onEnded,
    onLoadedMetadata,
    onWaiting,
    onCanPlay,
    onPlaying,
    onPause,
    onError,
  } = props;

  return (
    <video
      key={streamUrl || itemId}
      ref={videoRef}
      src={streamUrl || undefined}
      poster={posterUrl}
      className="h-full w-full bg-black object-contain"
      playsInline
      preload="metadata"
      onTimeUpdate={onTimeUpdate}
      onEnded={onEnded}
      onLoadedMetadata={onLoadedMetadata}
      onWaiting={onWaiting}
      onCanPlay={onCanPlay}
      onPlaying={onPlaying}
      onPause={onPause}
      onError={onError}
    />
  );
}
