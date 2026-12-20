import React, { useState, useRef, useEffect, useCallback } from 'react';
import { api } from '../lib/api';

const DRAG_THRESHOLD = 8;
const DOUBLE_TAP_MS = 280;
const DOUBLE_TAP_DIST = 28;
const MIN_SCALE = 1;
const MAX_SCALE = 10;

export default function MediaSlide({
  file,
  zoomLevel = 2.5,
  onScaleChange,
  onToggleHud,
  shortcutsDisabled = false,
}) {
  const [scale, setScale] = useState(1);
  const [pan, setPan] = useState({ x: 0, y: 0 });
  const [isDragging, setIsDragging] = useState(false);
  const [fullLoaded, setFullLoaded] = useState(false);

  const wrapRef = useRef(null);
  const imageRef = useRef(null);
  const thumbRef = useRef(null);
  const mediaRef = useRef(null);

  const scaleRef = useRef(1);
  const panRef = useRef({ x: 0, y: 0 });
  const pointersRef = useRef(new Map());
  const gestureRef = useRef({
    active: false,
    startX: 0,
    startY: 0,
    lastX: 0,
    lastY: 0,
    didDrag: false,
    wasPinch: false,
    pinch: null,
  });
  const lastTapRef = useRef({ time: 0, x: 0, y: 0 });
  const singleTapTimerRef = useRef(null);

  const isImage = file.type === 'image';
  const isZoomed = scale > 1.01;
  const streamUrl = api.streamUrl(file.id);
  const thumbUrl = api.thumbnailUrl(file.id);

  useEffect(() => {
    scaleRef.current = scale;
    panRef.current = pan;
  }, [scale, pan]);

  const clampPan = useCallback((x, y, targetScale) => {
    const wrap = wrapRef.current;
    const img = imageRef.current?.offsetWidth ? imageRef.current : thumbRef.current;
    if (!wrap || !img || targetScale <= 1.01) return { x: 0, y: 0 };

    const maxX = Math.max(0, (img.offsetWidth * targetScale - wrap.clientWidth) / 2);
    const maxY = Math.max(0, (img.offsetHeight * targetScale - wrap.clientHeight) / 2);

    return {
      x: Math.min(maxX, Math.max(-maxX, x)),
      y: Math.min(maxY, Math.max(-maxY, y)),
    };
  }, []);

  const applyTransform = useCallback(
    (nextScale, nextPan) => {
      const clampedScale = Math.min(MAX_SCALE, Math.max(MIN_SCALE, nextScale));
      const finalScale = clampedScale <= 1.02 ? 1 : clampedScale;
      const finalPan = finalScale === 1 ? { x: 0, y: 0 } : clampPan(nextPan.x, nextPan.y, finalScale);

      scaleRef.current = finalScale;
      panRef.current = finalPan;
      setScale(finalScale);
      setPan(finalPan);
      onScaleChange?.(finalScale);
    },
    [clampPan, onScaleChange]
  );

  const zoomAtPoint = useCallback(
    (nextScale, clientX, clientY) => {
      const wrap = wrapRef.current;
      const curScale = scaleRef.current;
      const curPan = panRef.current;

      if (!wrap || nextScale <= 1.02) {
        applyTransform(1, { x: 0, y: 0 });
        return;
      }

      const rect = wrap.getBoundingClientRect();
      const cx = clientX - (rect.left + rect.width / 2);
      const cy = clientY - (rect.top + rect.height / 2);

      const ix = (cx - curPan.x) / curScale;
      const iy = (cy - curPan.y) / curScale;

      applyTransform(nextScale, {
        x: cx - ix * nextScale,
        y: cy - iy * nextScale,
      });
    },
    [applyTransform]
  );

  const resetZoom = useCallback(() => {
    applyTransform(1, { x: 0, y: 0 });
  }, [applyTransform]);

  // Reset state when file changes
  useEffect(() => {
    clearTimeout(singleTapTimerRef.current);
    pointersRef.current.clear();
    setFullLoaded(false);
    setIsDragging(false);
    applyTransform(1, { x: 0, y: 0 });
  }, [file.id, applyTransform]);

  // Re-clamp pan when viewport resizes
  useEffect(() => {
    if (!isZoomed) return;
    const onResize = () => {
      applyTransform(scaleRef.current, panRef.current);
    };
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, [isZoomed, applyTransform]);

  // Clean up single-tap timer on unmount
  useEffect(() => () => clearTimeout(singleTapTimerRef.current), []);

  // Autoplay video/audio on mount
  useEffect(() => {
    const el = mediaRef.current;
    if (!el || isImage) return;
    el.play().catch(() => {});
    return () => {
      el.pause();
    };
  }, [file.id, isImage]);

  // Non-passive wheel listener for Ctrl+wheel / trackpad pinch zoom
  useEffect(() => {
    const wrap = wrapRef.current;
    if (!wrap || !isImage) return;

    const onWheel = (e) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      e.stopPropagation();

      const factor = Math.exp(-e.deltaY * 0.008);
      zoomAtPoint(scaleRef.current * factor, e.clientX, e.clientY);
    };

    wrap.addEventListener('wheel', onWheel, { passive: false });
    return () => wrap.removeEventListener('wheel', onWheel);
  }, [isImage, zoomAtPoint]);

  // Keyboard shortcuts for zoom (images) and playback (video/audio)
  useEffect(() => {
    if (shortcutsDisabled) return;

    const onKeyDown = (e) => {
      if (isImage) {
        if (e.key === 'z' || e.key === 'Z') {
          if (scaleRef.current > 1.01) {
            resetZoom();
          } else {
            applyTransform(zoomLevel, { x: 0, y: 0 });
          }
        } else if (e.key === '+' || e.key === '=') {
          e.preventDefault();
          applyTransform(scaleRef.current * 1.3, panRef.current);
        } else if (e.key === '-') {
          e.preventDefault();
          applyTransform(scaleRef.current / 1.3, panRef.current);
        } else if (e.key === '0') {
          e.preventDefault();
          resetZoom();
        }
      } else {
        const el = mediaRef.current;
        if (!el) return;
        if (e.key === ' ') {
          e.preventDefault();
          if (el.paused) el.play().catch(() => {});
          else el.pause();
        } else if (e.key === 'm' || e.key === 'M') {
          el.muted = !el.muted;
        }
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [shortcutsDisabled, isImage, zoomLevel, applyTransform, resetZoom]);

  const handlePointerDown = (e) => {
    if (!isImage) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;

    e.currentTarget.setPointerCapture(e.pointerId);
    pointersRef.current.set(e.pointerId, { x: e.clientX, y: e.clientY });

    const pointers = Array.from(pointersRef.current.values());
    const g = gestureRef.current;

    if (pointers.length === 1) {
      g.active = true;
      g.startX = e.clientX;
      g.startY = e.clientY;
      g.lastX = e.clientX;
      g.lastY = e.clientY;
      g.didDrag = false;
      g.wasPinch = false;
      g.pinch = null;
      if (scaleRef.current > 1.01) {
        setIsDragging(true);
      }
    } else if (pointers.length === 2) {
      clearTimeout(singleTapTimerRef.current);
      const [p1, p2] = pointers;
      g.active = true;
      g.didDrag = true;
      g.wasPinch = true;
      g.pinch = {
        dist: Math.max(1, Math.hypot(p2.x - p1.x, p2.y - p1.y)),
        midX: (p1.x + p2.x) / 2,
        midY: (p1.y + p2.y) / 2,
        startScale: scaleRef.current,
        startPan: { ...panRef.current },
      };
      setIsDragging(true);
    }
  };

  const handlePointerMove = (e) => {
    if (!pointersRef.current.has(e.pointerId)) return;
    pointersRef.current.set(e.pointerId, { x: e.clientX, y: e.clientY });

    const pointers = Array.from(pointersRef.current.values());
    const g = gestureRef.current;

    if (pointers.length === 2 && g.pinch) {
      const wrap = wrapRef.current;
      if (!wrap) return;

      const [p1, p2] = pointers;
      const newDist = Math.max(1, Math.hypot(p2.x - p1.x, p2.y - p1.y));
      const midX = (p1.x + p2.x) / 2;
      const midY = (p1.y + p2.y) / 2;

      const rect = wrap.getBoundingClientRect();
      const centerX = rect.left + rect.width / 2;
      const centerY = rect.top + rect.height / 2;

      const nextScale = Math.min(MAX_SCALE, Math.max(MIN_SCALE, g.pinch.startScale * (newDist / g.pinch.dist)));
      const ix = (g.pinch.midX - centerX - g.pinch.startPan.x) / g.pinch.startScale;
      const iy = (g.pinch.midY - centerY - g.pinch.startPan.y) / g.pinch.startScale;

      applyTransform(nextScale, {
        x: midX - centerX - ix * nextScale,
        y: midY - centerY - iy * nextScale,
      });
      return;
    }

    if (pointers.length === 1 && g.active && !g.wasPinch) {
      const totalDx = e.clientX - g.startX;
      const totalDy = e.clientY - g.startY;
      if (!g.didDrag && Math.hypot(totalDx, totalDy) > DRAG_THRESHOLD) {
        g.didDrag = true;
      }

      const stepX = e.clientX - g.lastX;
      const stepY = e.clientY - g.lastY;
      g.lastX = e.clientX;
      g.lastY = e.clientY;

      if (scaleRef.current > 1.01) {
        applyTransform(scaleRef.current, {
          x: panRef.current.x + stepX,
          y: panRef.current.y + stepY,
        });
      }
    }
  };

  const finishPointer = (e, cancelled = false) => {
    if (!pointersRef.current.has(e.pointerId)) return;
    pointersRef.current.delete(e.pointerId);

    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }

    const remaining = Array.from(pointersRef.current.values());
    const g = gestureRef.current;

    if (remaining.length === 1) {
      g.pinch = null;
      g.lastX = remaining[0].x;
      g.lastY = remaining[0].y;
      return;
    }

    if (remaining.length > 1) return;

    const wasClick = !cancelled && g.active && !g.didDrag && !g.wasPinch;
    g.active = false;
    g.pinch = null;
    setIsDragging(false);

    if (!wasClick || !isImage) return;

    if (e.pointerType === 'touch') {
      const now = Date.now();
      const prev = lastTapRef.current;
      const isDoubleTap =
        now - prev.time < DOUBLE_TAP_MS &&
        Math.hypot(e.clientX - prev.x, e.clientY - prev.y) < DOUBLE_TAP_DIST;

      if (isDoubleTap) {
        clearTimeout(singleTapTimerRef.current);
        lastTapRef.current = { time: 0, x: 0, y: 0 };
        if (scaleRef.current > 1.01) {
          resetZoom();
        } else {
          zoomAtPoint(zoomLevel, e.clientX, e.clientY);
        }
      } else {
        lastTapRef.current = { time: now, x: e.clientX, y: e.clientY };
        clearTimeout(singleTapTimerRef.current);
        singleTapTimerRef.current = setTimeout(() => {
          onToggleHud?.();
        }, DOUBLE_TAP_MS);
      }
    } else {
      if (scaleRef.current > 1.01) {
        resetZoom();
      } else {
        zoomAtPoint(zoomLevel, e.clientX, e.clientY);
      }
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
      ref={wrapRef}
      className={wrapClass}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={(e) => finishPointer(e, false)}
      onPointerCancel={(e) => finishPointer(e, true)}
    >
      {isImage ? (
        <>
          {!fullLoaded && (
            <img
              ref={thumbRef}
              src={thumbUrl}
              alt=""
              aria-hidden="true"
              className="viewer-image-thumb"
              draggable={false}
              style={{
                transform: `translate3d(${pan.x}px, ${pan.y}px, 0) scale(${scale})`,
              }}
            />
          )}
          <img
            ref={imageRef}
            src={streamUrl}
            alt={file.filename || file.path || ''}
            className={`viewer-image${fullLoaded ? ' is-loaded' : ''}`}
            decoding="async"
            draggable={false}
            onLoad={() => setFullLoaded(true)}
            onError={() => setFullLoaded(true)}
            style={{
              transform: `translate3d(${pan.x}px, ${pan.y}px, 0) scale(${scale})`,
            }}
          />
        </>
      ) : file.type === 'audio' ? (
        <div className="viewer-audio-stage" onClick={(e) => e.stopPropagation()}>
          <img
            src={thumbUrl}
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
