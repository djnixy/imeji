import React, { useEffect } from 'react';
import { CloseIcon } from './Icons';

const SECTIONS = [
  {
    title: 'Gallery',
    items: [
      { label: 'Focus search filter', keys: ['/'] },
      { label: 'Clear / blur search', keys: ['Esc'] },
      { label: 'Open focused item', keys: ['Enter'] },
      { label: 'Toggle shortcuts legend', keys: ['?'] },
    ],
  },
  {
    title: 'Viewer',
    items: [
      { label: 'Next / previous media', keys: ['→', '←'] },
      { label: 'Toggle click-zoom', keys: ['z'] },
      { label: 'Zoom in / out / reset', keys: ['+', '-', '0'] },
      { label: 'Toggle EXIF metadata', keys: ['i'] },
      { label: 'Like / unlike', keys: ['l'] },
      { label: 'Move to recycle bin', keys: ['d'] },
      { label: 'Play / pause video or audio', keys: ['Space'] },
      { label: 'Mute / unmute video or audio', keys: ['m'] },
      { label: 'Roll another random search result', keys: ['r'] },
      { label: 'Close panel or viewer', keys: ['Esc'] },
    ],
  },
];

export default function ShortcutsModal({ open, onClose }) {
  useEffect(() => {
    if (!open) return;

    const onKeyDown = (e) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
      }
    };

    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [open, onClose]);

  if (!open) return null;

  return (
    <div className="dialog-backdrop" onClick={onClose} role="presentation">
      <div
        className="dialog-box shortcuts-box"
        role="dialog"
        aria-modal="true"
        aria-labelledby="shortcuts-title"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="dialog-head">
          <h3 id="shortcuts-title" className="dialog-title">
            Keyboard Shortcuts
          </h3>
          <button
            type="button"
            className="icon-btn"
            onClick={onClose}
            aria-label="Close shortcuts"
          >
            <CloseIcon size={16} />
          </button>
        </div>

        {SECTIONS.map((section) => (
          <div key={section.title} className="shortcuts-section">
            <h4 className="shortcuts-heading">{section.title}</h4>
            <div className="shortcuts-list">
              {section.items.map((item) => (
                <div key={item.label} className="shortcut-row">
                  <span>{item.label}</span>
                  <span className="shortcut-keys">
                    {item.keys.map((k) => (
                      <kbd key={k}>{k}</kbd>
                    ))}
                  </span>
                </div>
              ))}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
