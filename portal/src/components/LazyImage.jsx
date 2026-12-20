import React, { useState } from 'react';

const LazyImage = React.memo(function LazyImage({ src, alt }) {
  const [loaded, setLoaded] = useState(false);

  return (
    <div className={`lazy-frame${loaded ? ' is-loaded' : ''}`}>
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
