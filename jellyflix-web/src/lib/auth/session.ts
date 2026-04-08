import { useEffect, useState } from 'react';

export const AUTH_SESSION_EVENT = 'jellyflix-auth-changed';
const ACCESS_TOKEN_KEY = 'jellyflix_token';
const LEGACY_ACCESS_TOKEN_KEY = 'jellyfin_token';
const USER_ID_KEY = 'jellyflix_user_id';
const LEGACY_USER_ID_KEY = 'jellyfin_user_id';
const USER_NAME_KEY = 'jellyflix_user_name';
const LEGACY_USER_NAME_KEY = 'jellyfin_user_name';
const USER_IMAGE_TAG_KEY = 'jellyflix_user_image_tag';
const LEGACY_USER_IMAGE_TAG_KEY = 'jellyfin_user_image_tag';
const IS_ADMIN_KEY = 'jellyflix_is_admin';
const LEGACY_IS_ADMIN_KEY = 'jellyfin_is_admin';

function readStorageValue(primaryKey: string, legacyKey?: string) {
  return localStorage.getItem(primaryKey) ?? (legacyKey ? localStorage.getItem(legacyKey) : null);
}

function writeStorageValue(primaryKey: string, legacyKey: string | undefined, value: string) {
  localStorage.setItem(primaryKey, value);
  if (legacyKey) {
    localStorage.removeItem(legacyKey);
  }
}

function removeStorageValue(primaryKey: string, legacyKey?: string) {
  localStorage.removeItem(primaryKey);
  if (legacyKey) {
    localStorage.removeItem(legacyKey);
  }
}

export interface AuthSessionSnapshot {
  token: string | null;
  userId: string | null;
  userName: string | null;
  userImageTag: string | null;
  isAdmin: boolean;
}

export function readAuthSession(): AuthSessionSnapshot {
  if (typeof window === 'undefined') {
    return {
      token: null,
      userId: null,
      userName: null,
      userImageTag: null,
      isAdmin: false,
    };
  }

  return {
    token: readStorageValue(ACCESS_TOKEN_KEY, LEGACY_ACCESS_TOKEN_KEY),
    userId: readStorageValue(USER_ID_KEY, LEGACY_USER_ID_KEY),
    userName: readStorageValue(USER_NAME_KEY, LEGACY_USER_NAME_KEY),
    userImageTag: readStorageValue(USER_IMAGE_TAG_KEY, LEGACY_USER_IMAGE_TAG_KEY),
    isAdmin: readStorageValue(IS_ADMIN_KEY, LEGACY_IS_ADMIN_KEY) === '1',
  };
}

export function broadcastAuthSessionChange() {
  if (typeof window === 'undefined') {
    return;
  }

  window.dispatchEvent(new Event(AUTH_SESSION_EVENT));
}

export function setStoredAccessToken(token: string) {
  if (typeof window === 'undefined') {
    return;
  }

  writeStorageValue(ACCESS_TOKEN_KEY, LEGACY_ACCESS_TOKEN_KEY, token);
  broadcastAuthSessionChange();
}

export function persistStoredUser(user: Pick<AuthSessionSnapshot, 'userId' | 'userName' | 'userImageTag' | 'isAdmin'>) {
  if (typeof window === 'undefined') {
    return;
  }

  if (user.userId) {
    writeStorageValue(USER_ID_KEY, LEGACY_USER_ID_KEY, user.userId);
  } else {
    removeStorageValue(USER_ID_KEY, LEGACY_USER_ID_KEY);
  }

  if (user.userName) {
    writeStorageValue(USER_NAME_KEY, LEGACY_USER_NAME_KEY, user.userName);
  } else {
    removeStorageValue(USER_NAME_KEY, LEGACY_USER_NAME_KEY);
  }

  if (user.userImageTag) {
    writeStorageValue(USER_IMAGE_TAG_KEY, LEGACY_USER_IMAGE_TAG_KEY, user.userImageTag);
  } else {
    removeStorageValue(USER_IMAGE_TAG_KEY, LEGACY_USER_IMAGE_TAG_KEY);
  }

  writeStorageValue(IS_ADMIN_KEY, LEGACY_IS_ADMIN_KEY, user.isAdmin ? '1' : '0');
  broadcastAuthSessionChange();
}

export function clearStoredAuthSession() {
  if (typeof window === 'undefined') {
    return;
  }

  removeStorageValue(ACCESS_TOKEN_KEY, LEGACY_ACCESS_TOKEN_KEY);
  removeStorageValue(USER_ID_KEY, LEGACY_USER_ID_KEY);
  removeStorageValue(USER_NAME_KEY, LEGACY_USER_NAME_KEY);
  removeStorageValue(USER_IMAGE_TAG_KEY, LEGACY_USER_IMAGE_TAG_KEY);
  removeStorageValue(IS_ADMIN_KEY, LEGACY_IS_ADMIN_KEY);
  broadcastAuthSessionChange();
}

export function useAuthSession() {
  const [session, setSession] = useState<AuthSessionSnapshot>(() => readAuthSession());

  useEffect(() => {
    const syncSession = () => {
      setSession(readAuthSession());
    };

    syncSession();
    window.addEventListener('storage', syncSession);
    window.addEventListener(AUTH_SESSION_EVENT, syncSession);
    return () => {
      window.removeEventListener('storage', syncSession);
      window.removeEventListener(AUTH_SESSION_EVENT, syncSession);
    };
  }, []);

  return session;
}
