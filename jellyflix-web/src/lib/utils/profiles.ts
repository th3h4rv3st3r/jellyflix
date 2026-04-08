export interface SavedProfile {
  id: string;
  name: string;
  imageTag?: string;
  lastUsedAt?: string;
}

const SAVED_PROFILES_KEY = 'jellyflix_saved_profiles';
const LEGACY_SAVED_PROFILES_KEY = 'jellyfin_saved_profiles';
const LEGACY_SAVED_PROFILE_KEY = 'jellyfin_saved_profile';
const USER_ID_KEY = 'jellyflix_user_id';
const LEGACY_USER_ID_KEY = 'jellyfin_user_id';
const USER_NAME_KEY = 'jellyflix_user_name';
const LEGACY_USER_NAME_KEY = 'jellyfin_user_name';
const USER_IMAGE_TAG_KEY = 'jellyflix_user_image_tag';
const LEGACY_USER_IMAGE_TAG_KEY = 'jellyfin_user_image_tag';

function readStorageValue(primaryKey: string, legacyKey?: string) {
  return localStorage.getItem(primaryKey) ?? (legacyKey ? localStorage.getItem(legacyKey) : null);
}

function isSavedProfile(value: unknown): value is SavedProfile {
  return typeof value === 'object'
    && value !== null
    && typeof (value as SavedProfile).id === 'string'
    && typeof (value as SavedProfile).name === 'string';
}

function normalizeSavedProfile(profile: SavedProfile): SavedProfile {
  return {
    id: profile.id.trim(),
    name: profile.name.trim(),
    imageTag: profile.imageTag?.trim() || undefined,
    lastUsedAt: profile.lastUsedAt?.trim() || undefined,
  };
}

function saveProfiles(profiles: SavedProfile[]) {
  if (profiles.length === 0) {
    localStorage.removeItem(SAVED_PROFILES_KEY);
    localStorage.removeItem(LEGACY_SAVED_PROFILES_KEY);
    localStorage.removeItem(LEGACY_SAVED_PROFILE_KEY);
    return;
  }

  localStorage.setItem(SAVED_PROFILES_KEY, JSON.stringify(profiles));
  localStorage.removeItem(LEGACY_SAVED_PROFILES_KEY);
  localStorage.setItem(LEGACY_SAVED_PROFILE_KEY, JSON.stringify(profiles[0]));
}

function loadLegacyProfile(): SavedProfile[] {
  const raw = localStorage.getItem(LEGACY_SAVED_PROFILE_KEY);
  if (raw) {
    try {
      const parsed = JSON.parse(raw) as SavedProfile;
      if (isSavedProfile(parsed)) {
        return [normalizeSavedProfile(parsed)];
      }
    } catch {
      localStorage.removeItem(LEGACY_SAVED_PROFILE_KEY);
    }
  }

  const id = readStorageValue(USER_ID_KEY, LEGACY_USER_ID_KEY);
  const name = readStorageValue(USER_NAME_KEY, LEGACY_USER_NAME_KEY);
  const imageTag = readStorageValue(USER_IMAGE_TAG_KEY, LEGACY_USER_IMAGE_TAG_KEY) || undefined;
  if (!id || !name) {
    return [];
  }

  return [{
    id: id.trim(),
    name: name.trim(),
    imageTag: imageTag?.trim() || undefined,
  }];
}

export function loadSavedProfiles(): SavedProfile[] {
  const raw = readStorageValue(SAVED_PROFILES_KEY, LEGACY_SAVED_PROFILES_KEY);
  if (raw) {
    try {
      const parsed = JSON.parse(raw) as unknown;
      if (Array.isArray(parsed)) {
        const profiles = parsed
          .filter(isSavedProfile)
          .map(normalizeSavedProfile)
          .filter((profile) => profile.id !== '' && profile.name !== '');
        saveProfiles(profiles);
        return profiles;
      }
    } catch {
      localStorage.removeItem(SAVED_PROFILES_KEY);
    }
  }

  const migratedProfiles = loadLegacyProfile();
  saveProfiles(migratedProfiles);
  return migratedProfiles;
}

export function upsertSavedProfile(profile: SavedProfile) {
  const normalizedProfile = normalizeSavedProfile({
    ...profile,
    lastUsedAt: new Date().toISOString(),
  });
  if (!normalizedProfile.id || !normalizedProfile.name) {
    return;
  }

  const existing = loadSavedProfiles().filter((entry) => entry.id !== normalizedProfile.id);
  saveProfiles([normalizedProfile, ...existing]);
}

export function removeSavedProfile(profileId: string) {
  const normalizedId = profileId.trim();
  if (!normalizedId) {
    return;
  }

  const nextProfiles = loadSavedProfiles().filter((profile) => profile.id !== normalizedId);
  saveProfiles(nextProfiles);
}
