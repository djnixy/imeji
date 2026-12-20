const parsePositiveInt = (value, fallback) => {
  const parsed = Number.parseInt(value, 10);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback;
};

const parseZoom = (value, fallback) => {
  const parsed = Number.parseFloat(value);
  return Number.isFinite(parsed) && parsed >= 1.1 && parsed <= 10 ? parsed : fallback;
};

export const VALID_DENSITIES = ['compact', 'default', 'large'];

export function getRuntimeDefaults() {
  const env = typeof window !== 'undefined' && window.env ? window.env : {};
  return {
    galleryBatchSize: parsePositiveInt(env.GALLERY_BATCH_SIZE, 20),
    randomPreloadCount: parsePositiveInt(env.RANDOM_PRELOAD_COUNT, 3),
    zoomLevel: parseZoom(env.ZOOM_LEVEL, 2.5),
    gridDensity: 'default',
  };
}
