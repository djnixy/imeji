import React, { useState, useRef, useEffect } from 'react';
import { api } from '../lib/api';

const DRAG_THRESHOLD = 8;

export default function MediaSlide({ file, zoomLevel = 2.5, onZoomChange }) {
  const [isZoomed, setIsZoomed] = useState(false);
  const [isDragging, setIsDragging] = useState(false);
  const [pan, setPan] = useState({ x: 0, y: 0 });

  const mediaRef = useRef(null);
  const pointerState = useRef({
    active: false,
    pointerId: null,
    startX: 0,
    startY: 0,
    originX: 0,
    originY: 0,
    didDrag: false,
  });

  const isImage = file.type === 'image';
  const streamUrl = api.streamUrl(file.id);

  // Reset zoom/pan when file changes
  useEffect(() => {
    setIsZoomed(false);
    setIsDragging(false);
    setPan({ x: 0, y: 0 });
    onZoomChange?.(false);
  }, [file.id, onZoomChange]);

  // Autoplay video/audio on mount
  useEffect(() => {
    const el = mediaRef.current;
    if (!el || isImage) return;
    el.play().catch(() => {});
    return () => {
      el.pause();
    };
  }, [file.id, isImage]);

  // Keyboard zoom toggle ('z')
  useEffect(() => {
    if (!isImage) return;
    const onKeyDown = (e) => {
      if (e.key === 'z' || e.key === 'Z') {
        setIsZoomed((prev) => {
          const next = !prev;
          if (!next) setPan({ x: 0, y: 0 });
          onZoomChange?.(next);
          return next;
        });
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [isImage, onZoomChange]);

  const handlePointerDown = (e) => {
    if (!isImage) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;

    e.currentTarget.setPointerCapture(e.pointerId);
    pointerState.current = {
      active: true,
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      originX: pan.x,
      originY: pan.y,
      didDrag: false,
    };

    if (isZoomed) {
      setIsDragging(true);
    }
  };

  const handlePointerMove = (e) => {
    const state = pointerState.current;
    if (!state.active || state.pointerId !== e.pointerId) return;

    const dx = e.clientX - state.startX;
    const dy = e.clientY - state.startY;

    if (!state.didDrag && Math.hypot(dx, dy) > DRAG_THRESHOLD) {
      state.didDrag = true;
    }

    if (isZoomed) {
      setPan({ x: state.originX + dx, y: state.originY + dy });
    }
  };

  const finishPointer = (e, cancelled = false) => {
    const state = pointerState.current;
    if (!state.active || state.pointerId !== e.pointerId) return;

    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }

    const wasClick = !cancelled && !state.didDrag;
    pointerState.current.active = false;
    setIsDragging(false);

    if (wasClick && isImage) {
      setIsZoomed((prev) => {
        const next = !prev;
        if (!next) setPan({ x: 0, y: 0 });
        onZoomChange?.(next);
        return next;
      });
    }
  };

  const wrapClass = [
    'viewer-media-wrap',
    !isImage ? 'is-non-zoomable' : '',
    isZoomed ? 'is-zoomed' : '',
    isDragging ? 'is-dragging' : '',
  ]
    .filter(Boolean)
    .join(' ');

  return (
    <div
      className={wrapClass}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={(e) => finishPointer(e, false)}
      onPointerCancel={(e) => finishPointer(e, true)}
    >
      {isImage ? (
        <img
          src={streamUrl}
          alt={file.filename || file.path || ''}
          className="viewer-image"
          decoding="async"
          draggable={false}
          style={{
            transform: `translate3d(${pan.x}px, ${pan.y}px, 0) scale(${isZoomed ? zoomLevel : 1})`,
          }}
        />
      ) : file.type === 'audio' ? (
        <div className="viewer-audio-stage" onClick={(e) => e.stopPropagation()}>
          <img
            src={api.thumbnailUrl(file.id)}
            alt={file.filename || 'Audio cover'}
            className="viewer-audio-cover"
          />
          <p className="viewer-audio-title">{file.filename || file.path}</p>
          <audio
            ref={mediaRef}
            src={streamUrl}
            controls
            className="viewer-audio-player"
          />
        </div>
      ) : (
        <video
          ref={mediaRef}
          src={streamUrl}
          controls
          loop
          playsInline
          className="viewer-video"
          onClick={(e) => e.stopPropagation()}
        />
      )}
    </div>
  );
}
