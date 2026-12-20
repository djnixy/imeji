import React, { useState, useEffect } from 'react';
import ConfirmDialog from '../components/ConfirmDialog';
import { KeyboardIcon } from '../components/Icons';
import { useSettings } from '../contexts/SettingsContext';
import { useToast } from '../contexts/ToastContext';
import { api } from '../lib/api';

export default function SettingsPage({ onOpenShortcuts }) {
  const { settings, defaults, saveSettings, resetSettings } = useSettings();
  const { notify } = useToast();

  const [form, setForm] = useState(settings);
  const [isCleaning, setIsCleaning] = useState(false);
  const [confirmCleanupOpen, setConfirmCleanupOpen] = useState(false);

  useEffect(() => {
    setForm(settings);
  }, [settings]);

  const handleField = (key, value) => {
    setForm((prev) => ({ ...prev, [key]: value }));
  };

  const handleSubmit = (e) => {
    e.preventDefault();
    saveSettings(form);
    notify('Settings saved');
  };

  const handleReset = () => {
    resetSettings();
    notify('Restored defaults');
  };

  const executeCleanup = async () => {
    setConfirmCleanupOpen(false);
    setIsCleaning(true);
    try {
      const data = await api.cleanupCache();
      notify(data?.message || 'Cache cleared and library re-scan started');
    } catch (err) {
      notify(err.message || 'Cache cleanup failed', 'error');
    } finally {
      setIsCleaning(false);
    }
  };

  return (
    <div className="page-narrow">
      <h1 className="page-heading">Settings</h1>
      <p className="page-subtitle">
        Preferences are stored locally in this browser and override container defaults.
      </p>

      <form className="settings-group" onSubmit={handleSubmit}>
        <h2 className="settings-group-title">Viewer &amp; Gallery</h2>

        <div className="setting-row">
          <label htmlFor="density-select" className="setting-label">
            <span>Grid density</span>
            <small>Controls column sizing in the borderless masonry grid</small>
          </label>
          <select
            id="density-select"
            className="setting-select"
            value={form.gridDensity}
            onChange={(e) => handleField('gridDensity', e.target.value)}
          >
            <option value="compact">Compact</option>
            <option value="default">Default</option>
            <option value="large">Large</option>
          </select>
        </div>

        <div className="setting-row">
          <label htmlFor="zoom-input" className="setting-label">
            <span>Click-zoom scale</span>
            <small>Default {defaults.zoomLevel}× (range 1.1 – 10)</small>
          </label>
          <input
            id="zoom-input"
            type="number"
            className="setting-input"
            min="1.1"
            max="10"
            step="0.1"
            value={form.zoomLevel}
            onChange={(e) => handleField('zoomLevel', e.target.value)}
          />
        </div>

        <div className="setting-row">
          <label htmlFor="batch-input" className="setting-label">
            <span>Gallery batch size</span>
            <small>Items fetched per page (default {defaults.galleryBatchSize})</small>
          </label>
          <input
            id="batch-input"
            type="number"
            className="setting-input"
            min="5"
            max="200"
            step="5"
            value={form.galleryBatchSize}
            onChange={(e) => handleField('galleryBatchSize', e.target.value)}
          />
        </div>

        <div className="setting-row">
          <label htmlFor="preload-input" className="setting-label">
            <span>Random preload count</span>
            <small>Items queued ahead in Random scroller (default {defaults.randomPreloadCount})</small>
          </label>
          <input
            id="preload-input"
            type="number"
            className="setting-input"
            min="1"
            max="20"
            step="1"
            value={form.randomPreloadCount}
            onChange={(e) => handleField('randomPreloadCount', e.target.value)}
          />
        </div>

        <div className="settings-actions">
          <button type="submit" className="btn btn-primary">
            Save
          </button>
          <button type="button" className="btn btn-ghost" onClick={handleReset}>
            Reset defaults
          </button>
        </div>
      </form>

      <section className="settings-group">
        <h2 className="settings-group-title">Shortcuts</h2>
        <p className="settings-note">
          Press <kbd>?</kbd> anywhere to open the keyboard shortcut reference.
        </p>
        <button type="button" className="btn btn-ghost" onClick={onOpenShortcuts}>
          <KeyboardIcon size={15} />
          <span>View shortcuts</span>
        </button>
      </section>

      <section className="settings-group">
        <h2 className="settings-group-title">System Cache</h2>
        <p className="settings-note">
          Deletes cached thumbnails and resets the index database. A full library scan will begin automatically.
        </p>
        <button
          type="button"
          className="btn btn-ghost"
          onClick={() => setConfirmCleanupOpen(true)}
          disabled={isCleaning}
        >
          {isCleaning ? 'Clearing cache…' : 'Clear cache & re-scan'}
        </button>
      </section>

      <ConfirmDialog
        open={confirmCleanupOpen}
        title="Clear all caches and re-scan?"
        message="This deletes cached thumbnails and resets the index database. Large libraries may take several minutes to re-index."
        confirmLabel="Clear & re-scan"
        destructive
        onConfirm={executeCleanup}
        onCancel={() => setConfirmCleanupOpen(false)}
      />
    </div>
  );
}
