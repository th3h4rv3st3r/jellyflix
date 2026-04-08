import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api/client';
import type { BaseItem } from '@/lib/api/types';

export function usePrefetchItem(itemId: string | null, enabled = true) {
  const queryClient = useQueryClient();

  useEffect(() => {
    if (!enabled || !itemId) return;

    queryClient.prefetchQuery({
      queryKey: ['item', itemId],
      queryFn: () => api.get<BaseItem>(`/api/Items/${itemId}`),
      staleTime: 1000 * 60 * 5,
    });
  }, [itemId, enabled, queryClient]);
}
