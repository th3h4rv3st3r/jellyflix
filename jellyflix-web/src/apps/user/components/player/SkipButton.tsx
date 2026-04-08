import { useCallback, useEffect, useRef, useState } from 'react';
import { SkipForward } from 'lucide-react';

interface SkipButtonProps {
  label?: string;
  onSkip: () => void;
  segmentEnd?: number;
  currentTime?: number;
}

export function SkipButton({ label = 'Skip Intro', onSkip, segmentEnd, currentTime }: SkipButtonProps) {
  const [visible, setVisible] = useState(false);
  const [progress, setProgress] = useState(0);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    setVisible(true);
    return () => {
      if (timerRef.current !== null) {
        clearTimeout(timerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (segmentEnd === undefined || currentTime === undefined || segmentEnd <= 0) {
      return;
    }

    const remaining = segmentEnd - currentTime;
    const total = segmentEnd;
    setProgress(Math.max(0, Math.min(1, remaining / total)));

    if (remaining <= 0) {
      setVisible(false);
    }
  }, [currentTime, segmentEnd]);

  const handleSkip = useCallback(() => {
    setVisible(false);
    onSkip();
  }, [onSkip]);

  return (
    <div
      className={`absolute bottom-24 right-6 z-40 sm:bottom-32 sm:right-8 transition-all duration-300 ${
        visible ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-4 pointer-events-none'
      }`}
    >
      <button
        onClick={handleSkip}
        className="relative flex h-12 min-w-[10rem] items-center justify-center gap-2 rounded-sm border border-white/30 bg-white/20 px-6 text-sm font-medium text-white shadow-[0_4px_30px_rgba(0,0,0,0.5)] backdrop-blur-md transition-all hover:bg-white/30 active:scale-[0.97]"
      >
        {progress > 0 && progress < 1 && (
          <div
            className="absolute inset-0 overflow-hidden rounded-sm"
            style={{ zIndex: -1 }}
          >
            <div
              className="h-full bg-white/10 transition-[width] duration-100 ease-linear"
              style={{ width: `${(1 - progress) * 100}%` }}
            />
          </div>
        )}
        <SkipForward className="h-4 w-4 flex-none" />
        <span className="uppercase tracking-wider">{label}</span>
      </button>
    </div>
  );
}
