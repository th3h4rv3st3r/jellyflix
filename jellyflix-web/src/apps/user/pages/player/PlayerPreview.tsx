import { useEffect, useRef } from 'react';
import { formatClockTime } from './utils';

interface PlayerPreviewProps {
  previewVideoRef: React.RefObject<HTMLVideoElement | null>;
  previewCanvasRef: React.RefObject<HTMLCanvasElement | null>;
  streamUrl: string;
  showPreview: boolean;
  previewTime: number;
  previewLeft: number;
  previewFrame: string | null;
  itemId: string | undefined;
  onPreviewFrameCapture: (previewVideo: HTMLVideoElement, previewCanvas: HTMLCanvasElement) => void;
}

export function PlayerPreview(props: PlayerPreviewProps) {
  const {
    previewVideoRef,
    previewCanvasRef,
    streamUrl,
    showPreview,
    previewTime,
    previewLeft,
    previewFrame,
    itemId,
    onPreviewFrameCapture,
  } = props;

  const previewSeekTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (previewSeekTimerRef.current !== null) {
        clearTimeout(previewSeekTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    const previewVideo = previewVideoRef.current;
    const previewCanvas = previewCanvasRef.current;
    if (!previewVideo || !previewCanvas || !streamUrl) {
      return;
    }

    if (previewSeekTimerRef.current !== null) {
      clearTimeout(previewSeekTimerRef.current);
      previewSeekTimerRef.current = null;
    }

    if (!showPreview) {
      return;
    }

    previewSeekTimerRef.current = setTimeout(() => {
      if (previewVideo.readyState < HTMLMediaElement.HAVE_CURRENT_DATA) {
        previewSeekTimerRef.current = setTimeout(() => {
          if (previewVideo.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) {
            previewVideo.currentTime = previewTime;
          }
        }, 200);
        return;
      }

      if (Math.abs(previewVideo.currentTime - previewTime) < 0.3) {
        onPreviewFrameCapture(previewVideo, previewCanvas);
        return;
      }

      previewVideo.currentTime = previewTime;
    }, 100);

    const handlePreviewSeeked = () => {
      onPreviewFrameCapture(previewVideo, previewCanvas);
    };

    previewVideo.addEventListener('seeked', handlePreviewSeeked);
    return () => {
      previewVideo.removeEventListener('seeked', handlePreviewSeeked);
      if (previewSeekTimerRef.current !== null) {
        clearTimeout(previewSeekTimerRef.current);
        previewSeekTimerRef.current = null;
      }
    };
  }, [onPreviewFrameCapture, itemId, previewTime, showPreview, streamUrl]);

  if (!streamUrl) {
    return null;
  }

  return (
    <>
      <video ref={previewVideoRef} src={streamUrl} muted preload="auto" className="hidden" crossOrigin="anonymous" />
      <canvas ref={previewCanvasRef} className="hidden" />
      {showPreview && (
        <div
          className="pointer-events-none absolute bottom-32 z-20 w-40 -translate-x-1/2 overflow-hidden rounded-2xl border border-white/10 bg-netflix-dark/95 shadow-2xl"
          style={{ left: previewLeft }}
        >
          <div className="aspect-video w-full bg-black">
            {previewFrame ? (
              <img src={previewFrame} alt="" className="h-full w-full object-cover" />
            ) : (
              <div className="flex h-full w-full items-center justify-center text-xs text-white/45">
                Carregando frame...
              </div>
            )}
          </div>
          <div className="px-3 py-2 text-center text-xs font-semibold text-white/78">
            {formatClockTime(previewTime)}
          </div>
        </div>
      )}
    </>
  );
}
