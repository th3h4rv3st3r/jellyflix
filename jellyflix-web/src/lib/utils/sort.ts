import type { BaseItem } from '@/lib/api/types';

export function compareEpisodes(left: BaseItem, right: BaseItem) {
  const leftSeason = left.ParentIndexNumber ?? Number.MAX_SAFE_INTEGER;
  const rightSeason = right.ParentIndexNumber ?? Number.MAX_SAFE_INTEGER;
  if (leftSeason !== rightSeason) {
    return leftSeason - rightSeason;
  }

  const leftEpisode = left.IndexNumber ?? Number.MAX_SAFE_INTEGER;
  const rightEpisode = right.IndexNumber ?? Number.MAX_SAFE_INTEGER;
  if (leftEpisode !== rightEpisode) {
    return leftEpisode - rightEpisode;
  }

  return left.Name.localeCompare(right.Name, 'pt-BR', { sensitivity: 'base' });
}

export function parseBooleanPref(value: string | undefined, fallback: boolean) {
  if (value === undefined) {
    return fallback;
  }

  switch (value.trim().toLowerCase()) {
    case '1':
    case 'true':
    case 'yes':
      return true;
    case '0':
    case 'false':
    case 'no':
      return false;
    default:
      return fallback;
  }
}
