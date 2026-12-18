import React, { useState, useEffect, useRef, useCallback } from 'react';
import MediaSlide from './MediaSlide';
import ExifPanel from './ExifPanel';
import ConfirmDialog from './ConfirmDialog';
import {
  InfoIcon,
  HeartIcon,
  TrashIcon,
  CloseIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
} from './Icons';
import { api } from '../lib/api';

const HUD_TIMEOUT_MS = 2800;
const WHEEL_COOLDOWN_MS = 320;
const SWIPE_THRESHOLD_PX = 48;

export default function Viewer({
  files,
  activeIndex,
  onIndexChange,
  onClose,
  onLike,
  onDelete,
  onLoadMore,
  zoomLevel = 2.5,
  isLoadingMore = false,
  extraAction = null,
}) {
  const [showExif, setShowExif] = useState(false);
  const [hudVisible, setHudVisible] = useState(true);
  const [isZoomed, setIsZoomed] = useState(false);
  const [pendingDeleteId, setPendingDeleteId] = useState(null);

  const hudTimerRef = useRef(null);
  const wheelLockedRef = useRef(false);
  const touchStartRef = useRef({ x: 0, y: 0 });

  const total = files.length;
  const safeIndex = total > 0 ? Math.min(Math.max(activeIndex, 0), total - 1) : 0;
  const currentFile = files[safeIndex] || null;
  const canPrev = safeIndex > 0;
  const canNext = safeIndex < total - 1;

  const goPrev = useCallback(() => {
    if (safeIndex > 0) onIndexChange(safeIndex - 1);
  }, [safeIndex, onIndexChange]);

  const goNext = useCallback(() => {
    if (safeIndex < total - 1) onIndexChange(safeIndex + 1);
  }, [safeIndex, total, onIndexChange]);

  const revealHud = useCallback(() => {
    setHudVisible(true);
    clearTimeout(hudTimerRef.current);
    if (!showExif) {
      hudTimerRef.current = setTimeout(() => setHudVisible(false), HUD_TIMEOUT_MS);
    }
  }, [showExif]);

  // Lock background scroll while viewer is open
  useEffect(() => {
    document.body.classList.add('no-scroll');
    return () => document.body.classList.remove('no-scroll');
  }, []);

  // Auto-hide HUD timer
  useEffect(() => {
    revealHud();
    return () => clearTimeout(hudTimerRef.current);
  }, [revealHud, safeIndex]);

  // Close EXIF when navigating to non-image
  useEffect(() => {
    if (currentFile && currentFile.type !== 'image') {
      setShowExif(false);
    }
  }, [currentFile]);

  // Preload adjacent images
  useEffect(() => {
    const candidates = [safeIndex - 1, safeIndex + 1, safeIndex + 2];
    candidates.forEach((idx) => {
      const item = files[idx];
      if (item && item.type === 'image') {
        const img = new Image();
        img.src = api.streamUrl(item.id);
      }
    });
  }, [safeIndex, files]);

  // Request additional items near end
  useEffect(() => {
    if (onLoadMore && total > 0 && safeIndex >= total - 4) {
      onLoadMore();
    }
  }, [safeIndex, total, onLoadMore]);

  // Keyboard navigation & shortcuts
  useEffect(() => {
    if (pendingDeleteId !== null) return;

    const onKeyDown = (e) => {
      if (e.key === 'Escape') {
        if (showExif) {
          setShowExif(false);
        } else {
          onClose();
        }
        return;
      }

      if (e.key === 'ArrowRight' || e.key === 'ArrowDown') {
        e.preventDefault();
        goNext();
      } else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') {
        e.preventDefault();
        goPrev();
      } else if ((e.key === 'i' || e.key === 'I') && currentFile?.type === 'image') {
        setShowExif((prev) => !prev);
      } else if ((e.key === 'l' || e.key === 'L') && currentFile && onLike) {
        onLike(currentFile.id);
      } else if ((e.key === 'd' || e.key === 'D') && currentFile && onDelete) {
        setPendingDeleteId(currentFile.id);
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [pendingDeleteId, showExif, onClose, goNext, goPrev, currentFile, onLike, onDelete]);

  const handleWheel = (e) => {
    if (isZoomed || showExif || wheelLockedRef.current) return;
    if (Math.abs(e.deltaY) < 18) return;

    wheelLockedRef.current = true;
    if (e.deltaY > 0) goNext();
    else goPrev();

    setTimeout(() => {
      wheelLockedRef.current = false;
    }, WHEEL_COOLDOWN_MS);
  };

  const handleTouchStart = (e) => {
    revealHud();
    if (isZoomed || e.touches.length !== 1) return;
    touchStartRef.current = {
      x: e.touches[0].clientX,
      y: e.touches[0].clientY,
    };
  };

  const handleTouchEnd = (e) => {
    if (isZoomed || e.changedTouches.length !== 1) return;
    const dx = touchStartRef.current.x - e.changedTouches[0].clientX;
    const dy = touchStartRef.current.y - e.changedTouches[0].clientY;

    if (Math.abs(dy) >= Math.abs(dx) && Math.abs(dy) > SWIPE_THRESHOLD_PX) {
      if (dy > 0) goNext();
      else goPrev();
    } else if (Math.abs(dx) > Math.abs(dy) && Math.abs(dx) > SWIPE_THRESHOLD_PX) {
      if (dx > 0) goNext();
      else goPrev();
    }
  };

  const confirmDelete = () => {
    if (pendingDeleteId !== null && onDelete) {
      onDelete(pendingDeleteId);
    }
    setPendingDeleteId(null);
  };

  if (!currentFile) return null;

  return (
    <div
      className="viewer-root"
      role="dialog"
      aria-modal="true"
      aria-label="Media viewer"
      onMouseMove={revealHud}
      onWheel={handleWheel}
      onTouchStart={handleTouchStart}
      onTouchEnd={handleTouchEnd}
    >
      <div className="viewer-stage">
        <MediaSlide
          key={`${currentFile.id}-${safeIndex}`}
          file={currentFile}
          zoomLevel={zoomLevel}
          onZoomChange={setIsZoomed}
        />
      </div>

      {/* Top HUD Bar */}
      <div className={`viewer-topbar viewer-hud${!hudVisible && !showExif ? ' is-hidden' : ''}`}>
        <div className="viewer-meta">
          {total > 1 && (
            <span className="viewer-counter">
              {safeIndex + 1} / {total}
            </span>
          )}
          <span className="viewer-filename">{currentFile.filename || currentFile.path}</span>
        </div>

        <div className="viewer-actions">
          {extraAction}

          {currentFile.type === 'image' && (
            <button
              type="button"
              className={`viewer-btn${showExif ? ' is-active' : ''}`}
              onClick={() => setShowExif((prev) => !prev)}
              title="Metadata (i)"
              aria-label="Toggle metadata"
            >
              <InfoIcon size={17} />
            </button>
          )}

          {onLike && (
            <button
              type="button"
              className={`viewer-btn${currentFile.liked ? ' is-liked' : ''}`}
              onClick={() => onLike(currentFile.id)}
              title={currentFile.liked ? 'Unlike (l)' : 'Like (l)'}
              aria-label={currentFile.liked ? 'Unlike' : 'Like'}
            >
              <HeartIcon liked={Boolean(currentFile.liked)} size={17} />
            </button>
          )}

          {onDelete && (
            <button
              type="button"
              className="viewer-btn is-danger"
              onClick={() => setPendingDeleteId(currentFile.id)}
              title="Delete (d)"
              aria-label="Delete"
            >
              <TrashIcon size={17} />
            </button>
          )}

          <button
            type="button"
            className="viewer-btn"
            onClick={onClose}
            title="Close (Esc)"
            aria-label="Close viewer"
          >
            <CloseIcon size={18} />
          </button>
        </div>
      </div>

      {/* Prev / Next Controls */}
      {total > 1 && (
        <>
          <button
            type="button"
            className={`viewer-nav-btn prev viewer-hud${!hudVisible ? ' is-hidden' : ''}`}
            onClick={goPrev}
            disabled={!canPrev}
            aria-label="Previous media"
          >
            <ChevronLeftIcon size={22} />
          </button>
          <button
            type="button"
            className={`viewer-nav-btn next viewer-hud${!hudVisible ? ' is-hidden' : ''}`}
            onClick={goNext}
            disabled={!canNext}
            aria-label="Next media"
          >
            <ChevronRightIcon size={22} />
          </button>
        </>
      )}

      {isLoadingMore && (
        <div className="viewer-bottom-spinner" aria-label="Loading more">
          <div className="spinner spinner-light" />
        </div>
      )}

      {showExif && currentFile.type === 'image' && (
        <ExifPanel exif={currentFile.exif} onClose={() => setShowExif(false)} />
      )}

      <ConfirmDialog
        open={pendingDeleteId !== null}
        title="Move to recycle bin?"
        message="This file will be moved out of your active library into the recycle bin."
        confirmLabel="Delete"
        destructive
        onConfirm={confirmDelete}
        onCancel={() => setPendingDeleteId(null)}
      />
    </div>
  );
}
