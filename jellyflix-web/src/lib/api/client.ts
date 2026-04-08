import { clearStoredAuthSession, readAuthSession } from '@/lib/auth/session';
import { AUTH_SESSION_EVENT } from '@/lib/auth/session';

const API_BASE = import.meta.env.VITE_API_BASE || '';

// In-memory token cache — avoids 4 localStorage reads per request.
let cachedToken: string | null | undefined = undefined;

function getAuthToken(): string | null {
  if (cachedToken === undefined) {
    const session = readAuthSession();
    cachedToken = session.token;
  }
  return cachedToken ?? null;
}

export function invalidateTokenCache() {
  cachedToken = undefined;
}

// Invalidate cache on auth session changes (login/logout).
if (typeof window !== 'undefined') {
  window.addEventListener(AUTH_SESSION_EVENT, invalidateTokenCache);
  window.addEventListener('storage', invalidateTokenCache);
}

interface FetchOptions extends Omit<RequestInit, 'body'> {
  body?: BodyInit | object | null;
  params?: Record<string, string | number | boolean | undefined>;
  parseAs?: 'json' | 'text' | 'none';
}

async function apiFetch<T>(path: string, options: FetchOptions = {}): Promise<T> {
  const { params, headers: customHeaders, body, parseAs = 'json', ...rest } = options;

  const url = new URL(`${API_BASE}${path}`, window.location.origin);
  if (params) {
    Object.entries(params).forEach(([key, value]) => {
      if (value !== undefined) url.searchParams.set(key, String(value));
    });
  }

  const token = getAuthToken();
  const normalizedHeaders: Record<string, string> = {};
  if (customHeaders) {
    if (customHeaders instanceof Headers) {
      customHeaders.forEach((value, key) => {
        normalizedHeaders[key] = value;
      });
    } else if (Array.isArray(customHeaders)) {
      customHeaders.forEach(([key, value]) => {
        normalizedHeaders[key] = String(value);
      });
    } else {
      Object.assign(normalizedHeaders, customHeaders);
    }
  }

  const isFormDataBody = body instanceof FormData;
  const hasExplicitBody = body !== undefined && body !== null;
  const resolvedBody = hasExplicitBody
    ? isFormDataBody || typeof body === 'string' || body instanceof URLSearchParams || body instanceof Blob
      ? body
      : JSON.stringify(body)
    : undefined;

  const headers: Record<string, string> = {
    ...(token && { Authorization: `MediaBrowser Token="${token}"` }),
    ...normalizedHeaders,
  };
  if (!isFormDataBody && hasExplicitBody && !('Content-Type' in headers) && !('content-type' in headers)) {
    headers['Content-Type'] = 'application/json';
  }

  const response = await fetch(url.toString(), {
    ...rest,
    credentials: 'same-origin',
    headers,
    body: resolvedBody,
  });

  if (!response.ok) {
    if (response.status === 401 && !path.includes('/Users/AuthenticateByName')) {
      clearStoredAuthSession();
    }
    const error = await response.json().catch(() => ({ Message: response.statusText }));
    throw new Error(error.Message || `API error: ${response.status}`);
  }

  if (parseAs === 'none' || response.status === 204) {
    return undefined as T;
  }

  if (parseAs === 'text') {
    return response.text() as Promise<T>;
  }

  const contentType = response.headers.get('content-type') || '';
  if (!contentType.includes('application/json')) {
    return undefined as T;
  }

  return response.json() as Promise<T>;
}

export const api = {
  get: <T>(path: string, params?: FetchOptions['params'], options?: Omit<FetchOptions, 'method' | 'params'>) =>
    apiFetch<T>(path, { ...options, params }),

  post: <T>(path: string, body?: BodyInit | object | null, options?: Omit<FetchOptions, 'method' | 'body'>) =>
    apiFetch<T>(path, { ...options, method: 'POST', body }),

  delete: <T>(path: string, options?: Omit<FetchOptions, 'method'>) =>
    apiFetch<T>(path, { ...options, method: 'DELETE' }),
};

export type { FetchOptions };
