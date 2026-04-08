import { SkipButton } from '@/apps/user/components/player/SkipButton';

interface PlayerSkipProps {
  activeSegment: {
    Type: string;
    EndTicks: number;
    Id: string;
  } | undefined;
  canShowSkipButton: boolean;
  skipButtonLabel: string;
  currentTime: number;
  onSkip: () => void;
}

export function PlayerSkip(props: PlayerSkipProps) {
  const { activeSegment, canShowSkipButton, skipButtonLabel, currentTime, onSkip } = props;

  if (!activeSegment || !canShowSkipButton) {
    return null;
  }

  return (
    <SkipButton
      label={skipButtonLabel}
      onSkip={onSkip}
      segmentEnd={activeSegment.EndTicks / 10_000_000}
      currentTime={currentTime}
    />
  );
}
