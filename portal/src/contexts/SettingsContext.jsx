import React, { createContext, useContext, useState, useCallback, useMemo } from 'react';
import { getRuntimeDefaults, VALID_DENSITIES } from '../lib/config';

const STORAGE_KEY = 'imeji-settings';

function sanitizeSettings(raw, defaults) {
  const zoomRaw = raw?.zoomLevel ?? raw?.zoom_level;
  const batchRaw = raw?.galleryBatchSize;
  const preloadRaw = raw?.randomPreloadCount;
  const densityRaw = raw?.gridDensity;

  const zoomLevel = Number.parseFloat(zoomRaw);
  const galleryBatchSize = Number.parseInt(batchRaw, 10);
  const randomPreloadCount = Number.parseInt(preloadRaw, 10);
  const gridDensity = VALID_DENSITIES.includes(densityRaw) ? densityRaw : defaults.gridDensity;

  return {
    zoomLevel: Number.isFinite(zoomLevel) && zoomLevel >= 1.1 && zoomLevel <= 10 ? zoomLevel : defaults.zoomLevel,
    galleryBatchSize:
      Number.isFinite(galleryBatchSize) && galleryBatchSize >= 5 && galleryBatchSize <= 200
        ? galleryBatchSize
        : defaults.galleryBatchSize,
    randomPreloadCount:
      Number.isFinite(randomPreloadCount) && randomPreloadCount >= 1 && randomPreloadCount <= 20
        ? randomPreloadCount
        : defaults.randomPreloadCount,
    gridDensity,
  };
}

function loadSettings(defaults) {
  try {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (!stored) return defaults;
    return sanitizeSettings(JSON.parse(stored), defaults);
  } catch {
    return defaults;
  }
}

const SettingsContext = createContext(null);

export function SettingsProvider({ children }) {
  const defaults = useMemo(() => getRuntimeDefaults(), []);
  const [settings, setSettings] = useState(() => loadSettings(defaults));

  const saveSettings = useCallback(
    (partial) => {
      setSettings((prev) => {
        const next = sanitizeSettings({ ...prev, ...partial }, defaults);
        try {
          localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
        } catch {
          // Ignore storage quota errors
        }
        return next;
      });
    },
    [defaults]
  );

  const resetSettings = useCallback(() => {
    try {
      localStorage.removeItem(STORAGE_KEY);
    } catch {
      // Ignore storage errors
    }
    setSettings(defaults);
  }, [defaults]);

  const value = useMemo(
    () => ({ settings, defaults, saveSettings, resetSettings }),
    [settings, defaults, saveSettings, resetSettings]
  );

  return <SettingsContext.Provider value={value}>{children}</SettingsContext.Provider>;
}

export function useSettings() {
  const ctx = useContext(SettingsContext);
  if (!ctx) {
    throw new Error('useSettings must be used within a SettingsProvider');
  }
  return ctx;
}
