export function parseExifData(rawExif) {
  if (!rawExif) return null;

  let parsed = rawExif;
  if (typeof rawExif === 'string') {
    const trimmed = rawExif.trim();
    if (!trimmed || trimmed === '{}') return null;
    try {
      parsed = JSON.parse(trimmed);
    } catch {
      return null;
    }
  }

  if (typeof parsed !== 'object' || Array.isArray(parsed) || parsed === null) {
    return null;
  }

  const entries = Object.entries(parsed).filter(
    ([key, value]) => key !== 'error' && value !== null && value !== undefined && String(value).trim() !== ''
  );

  return entries.length > 0 ? entries : null;
}

export function isTagField(key, value) {
  return (key === 'UserComment' || key === 'parameters') && typeof value === 'string';
}

export function splitExifTags(value) {
  return value
    .split(',')
    .map((tag) => tag.trim())
    .filter(Boolean);
}
