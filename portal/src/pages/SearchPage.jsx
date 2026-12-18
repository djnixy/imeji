import React, { useState } from 'react';
import { useNavigate } from 'react-router-dom';

export default function SearchPage() {
  const [query, setQuery] = useState('');
  const navigate = useNavigate();

  const handleSubmit = (e) => {
    e.preventDefault();
    navigate(`/random-result?q=${encodeURIComponent(query.trim())}`);
  };

  return (
    <div className="page-narrow search-page">
      <h1 className="page-heading">Random Search</h1>
      <p className="page-subtitle">
        Surface a single random item matching a filename or EXIF metadata query.
      </p>

      <form className="search-form" onSubmit={handleSubmit}>
        <label htmlFor="random-search-input" className="sr-only">
          Search filename or EXIF
        </label>
        <input
          id="random-search-input"
          type="text"
          className="search-form-input"
          placeholder="Artist, tag, or filename…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          autoFocus
        />
        <button type="submit" className="btn btn-primary">
          Find Random
        </button>
      </form>

      <p className="search-hint">Leave blank to pick randomly from the entire library.</p>
    </div>
  );
}
