import React, { useState, useEffect, useCallback } from 'react';
import { useSearchParams, useNavigate, Link } from 'react-router-dom';
import Viewer from '../components/Viewer';
import { RefreshIcon } from '../components/Icons';
import { useSettings } from '../contexts/SettingsContext';
import { useToast } from '../contexts/ToastContext';
import { api } from '../lib/api';

export default function RandomResultPage() {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const { settings } = useSettings();
  const { notify } = useToast();

  const query = searchParams.get('q') || '';

  const [media, setMedia] = useState(null);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState('');
  const [rollTick, setRollTick] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setIsLoading(true);
    setError('');

    api
      .getRandomSingle(query, controller.signal)
      .then((data) => {
        if (!Array.isArray(data) || data.length === 0) {
          throw new Error('No media found matching that query.');
        }
        setMedia(data[0]);
      })
      .catch((err) => {
        if (err.name === 'AbortError') return;
        setMedia(null);
        setError(err.message || 'No media found matching that query.');
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setIsLoading(false);
        }
      });

    return () => controller.abort();
  }, [query, rollTick]);

  const rollAnother = useCallback(() => {
    setRollTick((t) => t + 1);
  }, []);

  // Shortcut 'r' to roll another random match
  useEffect(() => {
    const onKeyDown = (e) => {
      if (e.key === 'r' || e.key === 'R') {
        rollAnother();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [rollAnother]);

  const handleLike = useCallback(
    async (fileId) => {
      setMedia((prev) => (prev && prev.id === fileId ? { ...prev, liked: prev.liked ? 0 : 1 } : prev));
      try {
        await api.toggleLike(fileId);
      } catch (err) {
        setMedia((prev) => (prev && prev.id === fileId ? { ...prev, liked: prev.liked ? 0 : 1 } : prev));
        notify(err.message || 'Failed to update like', 'error');
      }
    },
    [notify]
  );

  const handleDelete = useCallback(
    async (fileId) => {
      try {
        await api.deleteFile(fileId);
        notify('Moved to recycle bin');
        rollAnother();
      } catch (err) {
        notify(err.message || 'Failed to delete file', 'error');
      }
    },
    [notify, rollAnother]
  );

  if (isLoading && !media) {
    return (
      <div className="fullscreen-status">
        <div className="spinner spinner-light" />
      </div>
    );
  }

  if (error || !media) {
    return (
      <div className="fullscreen-status">
        <p>{error || 'No media found.'}</p>
        <Link to="/search" className="btn btn-ghost">
          Try another search
        </Link>
      </div>
    );
  }

  return (
    <Viewer
      files={[media]}
      activeIndex={0}
      onIndexChange={() => {}}
      onClose={() => navigate('/search')}
      onLike={handleLike}
      onDelete={handleDelete}
      zoomLevel={settings.zoomLevel}
      isLoadingMore={isLoading}
      extraAction={
        <button
          type="button"
          className="viewer-btn"
          onClick={rollAnother}
          title="Another random match (r)"
          aria-label="Roll another match"
        >
          <RefreshIcon size={16} />
        </button>
      }
    />
  );
}
