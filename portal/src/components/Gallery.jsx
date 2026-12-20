import React, { useState, useEffect, useMemo, useRef } from 'react';
import LazyImage from './LazyImage';
import { PlayIcon, AudioIcon, HeartIcon } from './Icons';
import { api } from '../lib/api';

const TARGET_COL_WIDTH = {
  compact: 210,
  default: 285,
  large: 400,
};

function getColumnCount(containerWidth, density) {
  const target = TARGET_COL_WIDTH[density] || TARGET_COL_WIDTH.default;
  const minCols = density === 'large' && containerWidth < 520 ? 1 : 2;
  return Math.max(minCols, Math.round(containerWidth / target));
}

function computeMasonryLayout(files, containerWidth, density) {
  if (!files.length || containerWidth <= 0) {
    return { items: [], totalHeight: 0 };
  }

  const cols = getColumnCount(containerWidth, density);
  const colWidth = containerWidth / cols;
  const colHeights = new Array(cols).fill(0);
  const items = new Array(files.length);

  for (let i = 0; i < files.length; i += 1) {
    const file = files[i];
    let col = 0;
    for (let c = 1; c < cols; c += 1) {
      if (colHeights[c] < colHeights[col]) col = c;
    }

    const hasDims = file.width > 0 && file.height > 0;
    const rawRatio = hasDims ? file.height / file.width : 1;
    const clampedRatio = Math.min(3.5, Math.max(0.28, rawRatio));

    const left = Math.round(col * colWidth);
    const nextLeft = Math.round((col + 1) * colWidth);
    const width = Math.max(1, nextLeft - left);
    const top = Math.round(colHeights[col]);
    const height = Math.max(48, Math.round(colWidth * clampedRatio));

    colHeights[col] = top + height;
    items[i] = { file, index: i, left, top, width, height };
  }

  let totalHeight = 0;
  for (let c = 0; c < cols; c += 1) {
    if (colHeights[c] > totalHeight) totalHeight = colHeights[c];
  }

  return { items, totalHeight };
}

export default function Gallery({
  files,
  density = 'default',
  onSelect,
  onLoadMore,
  hasMore = false,
  isLoading = false,
  isDimmed = false,
  focusIndex = null,
  onFocusRestored,
  onClearFilters,
  hasActiveFilters = false,
}) {
  const viewportRef = useRef(null);
  const sentinelRef = useRef(null);

  const [containerWidth, setContainerWidth] = useState(() =>
    typeof window !== 'undefined' ? document.documentElement.clientWidth : 1200
  );
  const [scrollState, setScrollState] = useState(() => ({
    scrollY: typeof window !== 'undefined' ? window.scrollY : 0,
    viewportHeight: typeof window !== 'undefined' ? window.innerHeight : 900,
    containerTop: 0,
  }));

  const isEmpty = !files.length && !isLoading;

  // Track container width via ResizeObserver whenever the masonry container mounts
  useEffect(() => {
    if (isEmpty) return;
    const el = viewportRef.current;
    if (!el) return;

    const updateWidth = () => {
      const next = el.clientWidth;
      if (next > 0) setContainerWidth(next);
    };

    updateWidth();
    const ro = new ResizeObserver(updateWidth);
    ro.observe(el);
    return () => ro.disconnect();
  }, [isEmpty]);

  // Track viewport scroll & position via rAF-throttled listeners
  useEffect(() => {
    let rafId = null;

    const measure = () => {
      rafId = null;
      const el = viewportRef.current;
      const top = el ? el.getBoundingClientRect().top + window.scrollY : 0;
      setScrollState({
        scrollY: window.scrollY,
        viewportHeight: window.innerHeight,
        containerTop: top,
      });
    };

    const schedule = () => {
      if (rafId === null) {
        rafId = window.requestAnimationFrame(measure);
      }
    };

    measure();
    window.addEventListener('scroll', schedule, { passive: true });
    window.addEventListener('resize', schedule, { passive: true });

    return () => {
      if (rafId !== null) window.cancelAnimationFrame(rafId);
      window.removeEventListener('scroll', schedule);
      window.removeEventListener('resize', schedule);
    };
  }, [files.length, density]);

  const layout = useMemo(
    () => computeMasonryLayout(files, containerWidth, density),
    [files, containerWidth, density]
  );

  // Dedicated bottom sentinel observer for reliable pagination
  useEffect(() => {
    const sentinel = sentinelRef.current;
    if (!sentinel || !hasMore || isLoading || files.length === 0) return;

    const observer = new IntersectionObserver(
      (entries) => {
        if (entries[0]?.isIntersecting) {
          onLoadMore?.();
        }
      },
      { rootMargin: '600px 0px' }
    );

    observer.observe(sentinel);
    return () => observer.disconnect();
  }, [hasMore, isLoading, files.length, onLoadMore, layout.totalHeight]);

  // Restore scroll & keyboard focus to the last viewed tile on viewer close
  useEffect(() => {
    if (focusIndex === null || focusIndex < 0 || focusIndex >= layout.items.length) return;

    const item = layout.items[focusIndex];
    const el = viewportRef.current;
    if (!item || !el) return;

    const containerTop = el.getBoundingClientRect().top + window.scrollY;
    const itemTopAbs = containerTop + item.top;
    const itemBottomAbs = itemTopAbs + item.height;
    const headerOffset = 110;

    if (itemTopAbs < window.scrollY + headerOffset || itemBottomAbs > window.scrollY + window.innerHeight) {
      window.scrollTo({
        top: Math.max(0, itemTopAbs - headerOffset),
        behavior: 'instant',
      });
    }

    const frame = window.requestAnimationFrame(() => {
      const tile = el.querySelector(`[data-tile-index="${focusIndex}"]`);
      tile?.focus({ preventScroll: true });
      onFocusRestored?.();
    });

    return () => window.cancelAnimationFrame(frame);
  }, [focusIndex, layout.items, onFocusRestored]);

  // Slice only tiles intersecting the overscanned viewport
  const visibleItems = useMemo(() => {
    const overscan = Math.max(800, scrollState.viewportHeight * 1.25);
    const minY = scrollState.scrollY - scrollState.containerTop - overscan;
    const maxY = scrollState.scrollY - scrollState.containerTop + scrollState.viewportHeight + overscan;

    return layout.items.filter((item) => item.top + item.height >= minY && item.top <= maxY);
  }, [layout.items, scrollState]);

  if (isEmpty) {
    return (
      <div className="gallery-empty">
        <p>No media matches the current filters.</p>
        {hasActiveFilters && onClearFilters && (
          <button type="button" className="btn btn-ghost" onClick={onClearFilters}>
            Clear filters
          </button>
        )}
      </div>
    );
  }

  return (
    <>
      <div
        ref={viewportRef}
        className={`gallery-masonry-viewport${isDimmed ? ' is-dimmed' : ''}`}
        style={{ height: `${layout.totalHeight}px` }}
      >
        {visibleItems.map(({ file, index, left, top, width, height }) => {
          const caption =
            file.type === 'audio'
              ? file.filename || 'Audio'
              : file.width > 0 && file.height > 0
                ? `${file.width} × ${file.height}`
                : file.filename || file.type;

          return (
            <div
              key={file.id}
              data-tile-index={index}
              className="gallery-tile"
              style={{
                width: `${width}px`,
                height: `${height}px`,
                transform: `translate3d(${left}px, ${top}px, 0)`,
              }}
              onClick={() => onSelect(index)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  onSelect(index);
                }
              }}
              tabIndex={0}
              role="button"
              aria-label={`Open ${file.type}${file.filename ? `: ${file.filename}` : ''}`}
            >
              <LazyImage src={api.thumbnailUrl(file.id)} alt={file.filename || file.path || ''} />

              {(file.type === 'video' || file.type === 'audio' || Boolean(file.liked)) && (
                <div className="tile-badge-top">
                  {Boolean(file.liked) && (
                    <span className="tile-like-dot" aria-label="Liked">
                      <HeartIcon liked size={11} />
                    </span>
                  )}
                  {file.type === 'video' && (
                    <span className="tile-media-pill" aria-label="Video">
                      <PlayIcon size={10} />
                    </span>
                  )}
                  {file.type === 'audio' && (
                    <span className="tile-media-pill" aria-label="Audio">
                      <AudioIcon size={11} />
                    </span>
                  )}
                </div>
              )}

              <div className="tile-caption">{caption}</div>
            </div>
          );
        })}
      </div>

      <div ref={sentinelRef} className="gallery-sentinel" aria-hidden="true" />
    </>
  );
}
