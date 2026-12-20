import React, { useMemo } from 'react';
import { CloseIcon, CopyIcon } from './Icons';
import { parseExifData, isTagField, splitExifTags } from '../lib/exif';
import { useToast } from '../contexts/ToastContext';

export default function ExifPanel({ exif, onClose, onFilterTag }) {
  const { notify } = useToast();
  const entries = useMemo(() => parseExifData(exif), [exif]);

  const copyText = async (text, label = 'Copied') => {
    try {
      await navigator.clipboard.writeText(String(text));
      notify(label);
    } catch {
      notify('Clipboard unavailable', 'error');
    }
  };

  const handleTagClick = (e, tag) => {
    if (e.altKey || !onFilterTag) {
      copyText(tag, `Copied "${tag}"`);
    } else {
      onFilterTag(tag);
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
          <>
            {onFilterTag && (
              <p className="exif-hint">Click a tag to filter gallery · Alt+click to copy</p>
            )}
            <div className="exif-list">
              {entries.map(([key, value]) => (
                <div key={key} className="exif-row">
                  <div className="exif-row-head">
                    <div className="exif-key">{key}</div>
                    <button
                      type="button"
                      className="exif-copy-btn"
                      onClick={() => copyText(value, `Copied ${key}`)}
                      title={`Copy ${key}`}
                      aria-label={`Copy ${key}`}
                    >
                      <CopyIcon size={11} />
                      <span>Copy</span>
                    </button>
                  </div>

                  <div className="exif-val">
                    {isTagField(key, value) ? (
                      <div className="exif-tags">
                        {splitExifTags(value).map((tag, idx) => (
                          <button
                            key={`${tag}-${idx}`}
                            type="button"
                            className="exif-tag"
                            onClick={(e) => handleTagClick(e, tag)}
                            title={onFilterTag ? `Filter by "${tag}" (Alt+click to copy)` : 'Copy tag'}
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
          </>
        )}
      </div>
    </aside>
  );
}
