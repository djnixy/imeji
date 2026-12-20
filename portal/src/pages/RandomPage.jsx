import React, { useState, useEffect, useCallback, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import Viewer from '../components/Viewer';
import { useSettings } from '../contexts/SettingsContext';
import { useToast } from '../contexts/ToastContext';
import { api } from '../lib/api';

export default function RandomPage({ shortcutsOpen = false }) {
  const navigate = useNavigate();
  const { settings } = useSettings();
  const { notify } = useToast();

  const [files, setFiles] = useState([]);
  const [activeIndex, setActiveIndex] = useState(0);
  const [isLoading, setIsLoading] = useState(true);
  const [hasInitialized, setHasInitialized] = useState(false);

  const fetchingRef = useRef(false);

  const fetchBatch = useCallback(
    async (count) => {
      if (fetchingRef.current) return;
      fetchingRef.current = true;
      setIsLoading(true);
      try {
        const data = await api.getRandomFiles(count);
        if (Array.isArray(data) && data.length > 0) {
          setFiles((prev) => [...prev, ...data]);
        }
      } catch (err) {
        notify(err.message || 'Failed to load random media', 'error');
      } finally {
        fetchingRef.current = false;
        setIsLoading(false);
        setHasInitialized(true);
      }
    },
    [notify]
  );

  useEffect(() => {
    fetchBatch(1 + settings.randomPreloadCount);
  }, [fetchBatch, settings.randomPreloadCount]);

  const handleLoadMore = useCallback(() => {
    fetchBatch(settings.randomPreloadCount);
  }, [fetchBatch, settings.randomPreloadCount]);

  const handleFilterTag = useCallback(
    (tag) => {
      navigate(`/?q=${encodeURIComponent(tag)}`);
    },
    [navigate]
  );

  const handleLike = useCallback(
    async (fileId) => {
      setFiles((prev) =>
        prev.map((f) => (f.id === fileId ? { ...f, liked: f.liked ? 0 : 1 } : f))
      );
      try {
        await api.toggleLike(fileId);
      } catch (err) {
        setFiles((prev) =>
          prev.map((f) => (f.id === fileId ? { ...f, liked: f.liked ? 0 : 1 } : f))
        );
        notify(err.message || 'Failed to update like', 'error');
      }
    },
    [notify]
  );

  const handleDelete = useCallback(
    async (fileId) => {
      const snapshot = files;
      const nextFiles = files.filter((f) => f.id !== fileId);
      setFiles(nextFiles);
      if (activeIndex >= nextFiles.length && nextFiles.length > 0) {
        setActiveIndex(nextFiles.length - 1);
      }

      try {
        await api.deleteFile(fileId);
        notify('Moved to recycle bin');
        if (nextFiles.length <= 2) {
          fetchBatch(settings.randomPreloadCount);
        }
      } catch (err) {
        setFiles(snapshot);
        notify(err.message || 'Failed to delete file', 'error');
      }
    },
    [files, activeIndex, fetchBatch, settings.randomPreloadCount, notify]
  );

  if (!hasInitialized && isLoading) {
    return (
      <div className="fullscreen-status">
        <div className="spinner spinner-light" />
      </div>
    );
  }

  if (files.length === 0) {
    return (
      <div className="fullscreen-status">
        <p>No media available.</p>
        <button type="button" className="btn btn-ghost" onClick={() => navigate('/')}>
          Back to gallery
        </button>
      </div>
    );
  }

  return (
    <Viewer
      files={files}
      activeIndex={activeIndex}
      onIndexChange={setActiveIndex}
      onClose={() => navigate('/')}
      onLike={handleLike}
      onDelete={handleDelete}
      onLoadMore={handleLoadMore}
      onFilterTag={handleFilterTag}
      zoomLevel={settings.zoomLevel}
      isLoadingMore={isLoading}
      shortcutsOpen={shortcutsOpen}
    />
  );
}
