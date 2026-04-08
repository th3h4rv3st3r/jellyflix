import type { MediaStream } from '@/lib/api/types';

export function formatClockTime(seconds: number) {
  if (!Number.isFinite(seconds) || seconds < 0) {
    return '00:00';
  }

  const totalSeconds = Math.floor(seconds);
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const secs = totalSeconds % 60;

  if (hours > 0) {
    return `${String(hours).padStart(2, '0')}:${String(minutes).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
  }

  return `${String(minutes).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

export function normalizeTrackLanguage(value: string | undefined) {
  const normalized = value?.trim().toLowerCase();
  if (!normalized || normalized === 'und') {
    return '';
  }

  switch (normalized) {
    case 'pob':
    case 'pb':
    case 'ptbr':
    case 'pt_br':
    case 'pt-br':
      return 'pt-br';
    case 'por':
      return 'pt';
    case 'eng':
      return 'en';
    case 'spa':
      return 'es';
    case 'fra':
    case 'fre':
      return 'fr';
    case 'deu':
    case 'ger':
      return 'de';
    case 'ita':
      return 'it';
    case 'jpn':
      return 'ja';
    default:
      return normalized;
  }
}

export function sanitizeTrackLabel(value: string | undefined) {
  if (!value) {
    return '';
  }

  const compact = value.replace(/\s+/g, ' ').trim();
  if (!compact) {
    return '';
  }

  if (/^(soundhandler|videohandler|subtitlehandler|audio|subtitle)$/i.test(compact)) {
    return '';
  }

  const withoutTechnicalTail = compact
    .replace(/\s+-\s+(aac|ac-?3|e-?ac-?3|dts|flac|opus|mp3|pcm|stereo|mono|5\.1|7\.1|2\.0).*$/i, '')
    .replace(/\s+\((default|forced)\)$/i, '')
    .trim();

  if (!withoutTechnicalTail) {
    return '';
  }

  if (/^(aac|ac-?3|e-?ac-?3|dts|flac|opus|mp3|pcm|stereo|mono|5\.1|7\.1|2\.0)$/i.test(withoutTechnicalTail)) {
    return '';
  }

  return withoutTechnicalTail;
}

export function resolveLanguageLabel(stream: MediaStream, kind: 'audio' | 'subtitle') {
  // Check language code first — it's the most reliable indicator
  const normalizedLanguage = normalizeTrackLanguage(stream.Language);

  // Build base label from language
  let baseLabel = '';
  if (normalizedLanguage === 'pt-br') {
    baseLabel = 'Portuguese (Brazil)';
  } else if (normalizedLanguage === 'pt') {
    baseLabel = 'Portuguese';
  } else if (normalizedLanguage === 'en') {
    baseLabel = 'English';
  } else if (normalizedLanguage === 'ja') {
    baseLabel = kind === 'audio' ? 'Japanese' : 'Japanese';
  } else if (normalizedLanguage === 'es') {
    baseLabel = 'Spanish';
  } else if (normalizedLanguage === 'fr') {
    baseLabel = 'French';
  } else if (normalizedLanguage === 'it') {
    baseLabel = 'Italian';
  } else if (normalizedLanguage === 'de') {
    baseLabel = 'German';
  } else if (normalizedLanguage) {
    baseLabel = normalizedLanguage.charAt(0).toUpperCase() + normalizedLanguage.slice(1);
  }

  // Try DisplayTitle for additional context
  if (!baseLabel && stream.DisplayTitle) {
    const displayTitle = stream.DisplayTitle.trim().toLowerCase();
    if (/portugu[eê]s|portuguese|brazil|brasil|pob|pt-br|pt_br|ptbr|dublad/i.test(displayTitle)) {
      baseLabel = 'Portuguese (Brazil)';
    } else if (/ingl[eê]s|english/i.test(displayTitle)) {
      baseLabel = 'English';
    } else if (/espanhol|spanish/i.test(displayTitle)) {
      baseLabel = 'Spanish';
    } else if (/japon[eê]s|japanese|original/i.test(displayTitle)) {
      baseLabel = 'Japanese';
    } else if (/fran[cç]ês|french/i.test(displayTitle)) {
      baseLabel = 'French';
    }
  }

  // Try Title field as fallback
  if (!baseLabel && stream.Title) {
    const sanitized = sanitizeTrackLabel(stream.Title);
    if (sanitized && sanitized.length > 1) {
      baseLabel = sanitized;
    }
  }

  // For subtitles with mov_text codec and no language info
  if (kind === 'subtitle' && stream.Codec === 'mov_text' && (!stream.Language || stream.Language === 'und') && !baseLabel) {
    return stream.IsForced ? 'Subtitle · Forced' : 'Subtitle';
  }

  // If still no label, use friendlier fallback names
  if (!baseLabel) {
    if (kind === 'audio') {
      baseLabel = stream.IsDefault ? 'Primary track' : 'Alternate track';
    } else {
      baseLabel = stream.IsExternal ? 'External subtitle' : 'Subtitle';
    }
  }

  // Add external/forced indicators for subtitles
  if (kind === 'subtitle') {
    if (stream.IsForced) {
      return `${baseLabel} · Forced`;
    }
    if (stream.IsExternal && !/external/i.test(baseLabel)) {
      return `${baseLabel} · External`;
    }
  }

  return baseLabel;
}

export function buildAudioLabel(stream: MediaStream) {
  return resolveLanguageLabel(stream, 'audio');
}

export function buildSubtitleLabel(stream: MediaStream) {
  return resolveLanguageLabel(stream, 'subtitle');
}

export function appendPlaybackSelectionToStreamUrl(streamUrl: string, audioStreamIndex: number | null, subtitleStreamIndex: number | null) {
  if (!streamUrl || (audioStreamIndex === null && subtitleStreamIndex === null)) {
    return streamUrl;
  }

  const normalizedUrl = new URL(streamUrl, window.location.origin);
  if (audioStreamIndex !== null) {
    normalizedUrl.searchParams.set('audioStreamIndex', String(audioStreamIndex));
  }
  if (subtitleStreamIndex !== null) {
    normalizedUrl.searchParams.set('subtitleStreamIndex', String(subtitleStreamIndex));
  }

  if (/^(?:https?:)?\/\//.test(streamUrl)) {
    return normalizedUrl.toString();
  }

  return `${normalizedUrl.pathname}${normalizedUrl.search}`;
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

export function segmentPreferenceKey(type: string) {
  switch (type.trim().toLowerCase()) {
    case 'intro':
      return 'autoSkipIntro';
    case 'preview':
      return 'autoSkipPreview';
    case 'outro':
      return 'autoSkipOutro';
    default:
      return '';
  }
}

export function segmentLabel(type: string) {
  switch (type.trim().toLowerCase()) {
    case 'intro':
      return 'Skip intro';
    case 'preview':
      return 'Skip recap';
    case 'outro':
      return 'Skip credits';
    default:
      return 'Skip segment';
  }
}
