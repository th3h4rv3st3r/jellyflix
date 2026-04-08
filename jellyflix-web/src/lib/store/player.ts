import { create } from 'zustand';

interface PlayerState {
  currentItem: string | null;
  isPlaying: boolean;
  position: number;
  duration: number;
  volume: number;
  isMuted: boolean;
  playbackRate: number;
  setItem: (id: string) => void;
  setPlaying: (playing: boolean) => void;
  setPosition: (pos: number) => void;
  setDuration: (dur: number) => void;
  setVolume: (vol: number) => void;
  toggleMute: () => void;
  setPlaybackRate: (rate: number) => void;
  reset: () => void;
}

export const usePlayerStore = create<PlayerState>((set) => ({
  currentItem: null,
  isPlaying: false,
  position: 0,
  duration: 0,
  volume: 1,
  isMuted: false,
  playbackRate: 1,

  setItem: (id) => set({ currentItem: id }),
  setPlaying: (playing) => set({ isPlaying: playing }),
  setPosition: (pos) => set({ position: pos }),
  setDuration: (dur) => set({ duration: dur }),
  setVolume: (vol) => set({ volume: vol }),
  toggleMute: () => set((s) => ({ isMuted: !s.isMuted })),
  setPlaybackRate: (rate) => set({ playbackRate: rate }),
  reset: () => set({
    currentItem: null,
    isPlaying: false,
    position: 0,
    duration: 0,
    isMuted: false,
    playbackRate: 1,
  }),
}));
