export function formatRuntime(ticks?: number): string {
  if (!ticks || ticks <= 0) return '';
  const minutes = Math.floor(ticks / 10_000_000 / 60);
  const hours = Math.floor(minutes / 60);
  const mins = minutes % 60;
  return hours > 0 ? `${hours}h ${mins}m` : `${mins}m`;
}

export function formatFileSize(bytes: number): string {
  if (bytes === 0) return '0 B';
  const k = 1024;
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.floor(Math.log(bytes) / Math.log(k));
  return `${(bytes / k ** i).toFixed(1)} ${sizes[i]}`;
}

export function formatYear(date?: string): string {
  if (!date) return '';
  return new Date(date).getFullYear().toString();
}

export function formatRating(rating?: number): string {
  if (!rating) return '';
  return rating.toFixed(1);
}

export function formatProgress(ticks: number, totalTicks: number): number {
  if (!totalTicks || totalTicks <= 0) return 0;
  return Math.min(100, Math.round((ticks / totalTicks) * 100));
}

export function getProgressPercentage(playedPercentage?: number): number {
  if (!playedPercentage) return 0;
  return Math.round(playedPercentage);
}
