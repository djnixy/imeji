import React, { useState } from 'react';

const LazyImage = React.memo(function LazyImage({ src, alt, width, height }) {
  const [loaded, setLoaded] = useState(false);
  const aspectRatio = width > 0 && height > 0 ? `${width} / ${height}` : '1 / 1';

  return (
    <div className={`lazy-frame${loaded ? ' is-loaded' : ''}`} style={{ aspectRatio }}>
      <img
        src={src}
        alt={alt}
        className={`lazy-img${loaded ? ' is-loaded' : ''}`}
        loading="lazy"
        decoding="async"
        onLoad={() => setLoaded(true)}
        onError={() => setLoaded(true)}
      />
    </div>
  );
});

export default LazyImage;
