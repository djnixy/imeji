import React from 'react';

export default function ScanningDisplay({ progress = 0, total = 0 }) {
  const percent = total > 0 ? Math.min(100, Math.round((progress / total) * 100)) : 0;

  return (
    <div className="scanning-view">
      <div className="scanning-card">
        <div className="scanning-header">
          <h2 className="scanning-title">Scanning library</h2>
          <span className="scanning-percent">{percent}%</span>
        </div>
        <div
          className="scanning-track"
          role="progressbar"
          aria-valuenow={percent}
          aria-valuemin={0}
          aria-valuemax={100}
        >
          <div className="scanning-fill" style={{ width: `${percent}%` }} />
        </div>
        <p className="scanning-meta">
          {progress.toLocaleString()} / {total.toLocaleString()} files indexed
        </p>
      </div>
    </div>
  );
}
