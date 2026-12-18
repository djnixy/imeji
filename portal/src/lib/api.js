async function requestJson(url, options = {}) {
  const response = await fetch(url, options);
  let data = null;

  try {
    data = await response.json();
  } catch {
    data = null;
  }

  if (!response.ok) {
    const message = data?.error || data?.message || `Request failed (${response.status})`;
    throw new Error(message);
  }

  return data;
}

export const api = {
  getScanStatus(signal) {
    return requestJson('/api/scan/status', { signal });
  },

  getGroups(signal) {
    return requestJson('/api/gallery/groups', { signal });
  },

  getSubgroups(group, signal) {
    const params = new URLSearchParams({ group });
    return requestJson(`/api/gallery/subgroups?${params.toString()}`, { signal });
  },

  getGallery({ sort, q, page, limit, group, subgroup }, signal) {
    const params = new URLSearchParams({
      sort,
      q,
      page: String(page),
      limit: String(limit),
      group,
      subgroup,
    });
    return requestJson(`/api/gallery?${params.toString()}`, { signal });
  },

  getRandomFiles(count, signal) {
    const params = new URLSearchParams({ count: String(count) });
    return requestJson(`/api/files/random?${params.toString()}`, { signal });
  },

  getRandomSingle(q, signal) {
    const params = new URLSearchParams({ q });
    return requestJson(`/api/random-single?${params.toString()}`, { signal });
  },

  async toggleLike(fileId) {
    const response = await fetch(`/api/toggle_like/${fileId}`, { method: 'POST' });
    if (!response.ok) {
      throw new Error(`Failed to update like (${response.status})`);
    }
  },

  deleteFile(fileId) {
    return requestJson(`/api/delete/${fileId}`, { method: 'POST' });
  },

  cleanupCache() {
    return requestJson('/api/cache/cleanup', { method: 'POST' });
  },

  thumbnailUrl(fileId) {
    return `/api/thumbnails/${fileId}`;
  },

  streamUrl(fileId) {
    return `/api/stream/${fileId}`;
  },
};
