import React from 'react';
import Masonry from 'react-masonry-css';
import LazyImage from './LazyImage';
import { PlayIcon, AudioIcon, HeartIcon } from './Icons';
import { api } from '../lib/api';

const BREAKPOINTS = {
  default: 5,
  1440: 4,
  1024: 3,
  640: 2,
};

export default function Gallery({ files, onSelect, lastItemRef, isLoading }) {
  if (!files.length && !isLoading) {
    return (
      <div className="gallery-empty">
        <p>No media matches the current filters.</p>
      </div>
    );
  }

  return (
    <Masonry
      breakpointCols={BREAKPOINTS}
      className="gallery-masonry"
      columnClassName="gallery-masonry-col"
    >
      {files.map((file, index) => {
        const isLast = index === files.length - 1;
        const caption =
          file.type === 'audio'
            ? file.filename || 'Audio'
            : file.width > 0 && file.height > 0
              ? `${file.width} × ${file.height}`
              : file.filename || file.type;

        return (
          <div
            key={file.id}
            ref={isLast ? lastItemRef : null}
            className="gallery-tile"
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
            <LazyImage
              src={api.thumbnailUrl(file.id)}
              alt={file.filename || file.path || ''}
              width={file.width}
              height={file.height}
            />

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
    </Masonry>
  );
}
