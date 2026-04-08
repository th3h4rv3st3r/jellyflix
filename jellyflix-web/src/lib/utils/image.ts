const API_BASE = import.meta.env.VITE_API_BASE || '';

export function getImageUrl(itemId: string, imageType: string, tag?: string, quality = 80): string {
  const params = new URLSearchParams({
    quality: quality.toString(),
  });
  if (tag) params.set('tag', tag);
  return `${API_BASE}/api/Items/${itemId}/Images/${imageType}?${params}`;
}

export function getBackdropUrl(itemId: string, tag?: string, quality = 100, maxWidth = 3840): string {
  const params = new URLSearchParams({
    quality: quality.toString(),
    maxWidth: maxWidth.toString(),
  });
  if (tag) params.set('tag', tag);
  return `${API_BASE}/api/Items/${itemId}/Images/Backdrop?${params}`;
}

export function getPrimaryUrl(itemId: string, tag?: string, width = 900): string {
  const params = new URLSearchParams({
    width: width.toString(),
  });
  if (tag) params.set('tag', tag);
  return `${API_BASE}/api/Items/${itemId}/Images/Primary?${params}`;
}

export function getThumbUrl(itemId: string, tag?: string, width = 1280): string {
  const params = new URLSearchParams({
    width: width.toString(),
  });
  if (tag) params.set('tag', tag);
  return `${API_BASE}/api/Items/${itemId}/Images/Thumb?${params}`;
}

export function getLogoUrl(itemId: string, tag?: string): string {
  const params = new URLSearchParams();
  if (tag) params.set('tag', tag);
  return `${API_BASE}/api/Items/${itemId}/Images/Logo?${params}`;
}

export function getUserImageUrl(userId: string, tag?: string, width = 256): string {
  const params = new URLSearchParams({
    width: width.toString(),
  });
  if (tag) params.set('tag', tag);
  return `${API_BASE}/api/Users/${userId}/Images/Primary?${params}`;
}
