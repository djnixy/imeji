import React, { useMemo } from 'react';
import { CloseIcon } from './Icons';
import { parseExifData, isTagField, splitExifTags } from '../lib/exif';
import { useToast } from '../contexts/ToastContext';

export default function ExifPanel({ exif, onClose }) {
  const { notify } = useToast();
  const entries = useMemo(() => parseExifData(exif), [exif]);

  const handleCopyTag = async (tag) => {
    try {
      await navigator.clipboard.writeText(tag);
      notify(`Copied "${tag}"`);
    } catch {
      // Clipboard unavailable in insecure context
    }
  };

  return (
    <aside
      className="exif-drawer"
      aria-label="Image metadata"
      onClick={(e) => e.stopPropagation()}
      onWheel={(e) => e.stopPropagation()}
      onTouchStart={(e) => e.stopPropagation()}
      onTouchEnd={(e) => e.stopPropagation()}
    >
      <div className="exif-drawer-header">
        <h3 className="exif-drawer-title">Metadata</h3>
        <button
          type="button"
          className="viewer-btn"
          onClick={onClose}
          title="Close metadata (i)"
          aria-label="Close metadata"
        >
          <CloseIcon size={16} />
        </button>
      </div>

      <div className="exif-drawer-body">
        {!entries ? (
          <p className="exif-empty">No EXIF metadata available.</p>
        ) : (
          <div className="exif-list">
            {entries.map(([key, value]) => (
              <div key={key} className="exif-row">
                <div className="exif-key">{key}</div>
                <div className="exif-val">
                  {isTagField(key, value) ? (
                    <div className="exif-tags">
                      {splitExifTags(value).map((tag, idx) => (
                        <button
                          key={`${tag}-${idx}`}
                          type="button"
                          className="exif-tag"
                          onClick={() => handleCopyTag(tag)}
                          title="Copy tag"
                        >
                          {tag}
                        </button>
                      ))}
                    </div>
                  ) : (
                    String(value)
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </aside>
  );
}
