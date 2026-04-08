import type { BaseItem } from '@/lib/api/types';

export function buildWatchPath(item: Pick<BaseItem, 'Id'>): string {
  return `/player/${item.Id}`;
}
