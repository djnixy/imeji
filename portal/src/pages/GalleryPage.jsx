import React, { useState, useEffect, useCallback, useRef } from 'react';
import { useSearchParams, useLocation, useNavigate } from 'react-router-dom';
import Gallery from '../components/Gallery';
import Viewer from '../components/Viewer';
import ScanningDisplay from '../components/ScanningDisplay';
import {
  SearchIcon,
  CloseIcon,
  RefreshIcon,
  DensityCompactIcon,
  DensityDefaultIcon,
  DensityLargeIcon,
} from '../components/Icons';
import { useSettings } from '../contexts/SettingsContext';
import { useToast } from '../contexts/ToastContext';
import { api } from '../lib/api';
import { isEditableTarget } from '../lib/keyboard';

const SORT_OPTIONS = [
  { value: 'random', label: 'Random' },
  { value: 'date_desc', label: 'Newest' },
  { value: 'date_asc', label: 'Oldest' },
  { value: 'file_asc', label: 'Name A–Z' },
  { value: 'file_desc', label: 'Name Z–A' },
];

const VALID_SORTS = new Set(SORT_OPTIONS.map((o) => o.value));

const DENSITY_OPTIONS = [
  { value: 'compact', label: 'Compact grid', Icon: DensityCompactIcon },
  { value: 'default', label: 'Default grid', Icon: DensityDefaultIcon },
  { value: 'large', label: 'Large grid', Icon: DensityLargeIcon },
];

export default function GalleryPage({ shortcutsOpen = false }) {
  const { settings, saveSettings } = useSettings();
  const { notify } = useToast();
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const navigate = useNavigate();

  const urlQuery = searchParams.get('q') || '';
  const rawSort = searchParams.get('sort') || 'random';
  const sortBy = VALID_SORTS.has(rawSort) ? rawSort : 'random';
  const selectedGroup = searchParams.get('group') || '';
  const selectedSubgroup = selectedGroup ? searchParams.get('subgroup') || '' : '';

  const [queryInput, setQueryInput] = useState(urlQuery);
  const [shuffleTick, setShuffleTick] = useState(0);

  const [scanStatus, setScanStatus] = useState({
    scan_complete: false,
    progress: 0,
    total: 0,
  });

  const [files, setFiles] = useState([]);
  const [viewerIndex, setViewerIndex] = useState(null);
  const [restoreFocusIndex, setRestoreFocusIndex] = useState(null);

  const [groups, setGroups] = useState([]);
  const [subgroups, setSubgroups] = useState([]);
  const [isLoadingSubgroups, setIsLoadingSubgroups] = useState(false);

  const [page, setPage] = useState(1);
  const [hasMore, setHasMore] = useState(true);
  const [isLoading, setIsLoading] = useState(false);

  const searchInputRef = useRef(null);
  const lastViewerIndexRef = useRef(null);

  const filterKey = `${sortBy}|${urlQuery}|${selectedGroup}|${selectedSubgroup}|${shuffleTick}`;
  const prevFilterKeyRef = useRef(filterKey);

  // Helper to update URL search params cleanly
  const updateParams = useCallback(
    (patch, { replace = false } = {}) => {
      const next = new URLSearchParams(searchParams);
      Object.entries(patch).forEach(([key, value]) => {
        if (!value || (key === 'sort' && value === 'random')) {
          next.delete(key);
        } else {
          next.set(key, value);
        }
      });
      setSearchParams(next, { replace });
    },
    [searchParams, setSearchParams]
  );

  // Sync external URL query changes (e.g. Back/Forward or tag filter) into input
  useEffect(() => {
    setQueryInput(urlQuery);
  }, [urlQuery]);

  // Push user typing into URL after 350ms without overwriting immediate URL updates
  useEffect(() => {
    if (queryInput === urlQuery) return;
    const timer = setTimeout(() => {
      updateParams({ q: queryInput }, { replace: true });
    }, 350);
    return () => clearTimeout(timer);
  }, [queryInput, urlQuery, updateParams]);

  // Close viewer automatically when browser Back pops the viewer history state
  useEffect(() => {
    if (!location.state?.viewerOpen && viewerIndex !== null) {
      setRestoreFocusIndex(lastViewerIndexRef.current);
      setViewerIndex(null);
    }
  }, [location.state, viewerIndex]);

  // Keyboard shortcut '/' to focus search when in gallery
  useEffect(() => {
    if (viewerIndex !== null || shortcutsOpen) return;

    const onKeyDown = (e) => {
      if (e.key === '/' && !e.ctrlKey && !e.metaKey && !e.altKey && !isEditableTarget(e.target)) {
        e.preventDefault();
        searchInputRef.current?.focus();
        searchInputRef.current?.select();
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [viewerIndex, shortcutsOpen]);

  // Poll scan status using sequential timeout
  useEffect(() => {
    let active = true;
    let timerId = null;
    const controller = new AbortController();

    const poll = async () => {
      try {
        const data = await api.getScanStatus(controller.signal);
        if (!active) return;
        setScanStatus(data);
        if (!data.scan_complete) {
          timerId = setTimeout(poll, 2000);
        }
      } catch (err) {
        if (!active || err.name === 'AbortError') return;
        setScanStatus((prev) => ({ ...prev, scan_complete: true }));
      }
    };

    poll();

    return () => {
      active = false;
      clearTimeout(timerId);
      controller.abort();
    };
  }, []);

  // Load top-level groups once scan completes
  useEffect(() => {
    if (!scanStatus.scan_complete) return;
    const controller = new AbortController();

    api
      .getGroups(controller.signal)
      .then((data) => {
        if (Array.isArray(data)) setGroups(data);
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          notify('Failed to load groups', 'error');
        }
      });

    return () => controller.abort();
  }, [scanStatus.scan_complete, notify]);

  // Load subgroups when a group is selected
  useEffect(() => {
    if (!selectedGroup) {
      setSubgroups([]);
      return;
    }

    const controller = new AbortController();
    setIsLoadingSubgroups(true);

    api
      .getSubgroups(selectedGroup, controller.signal)
      .then((data) => {
        setSubgroups(Array.isArray(data) ? data : []);
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          setSubgroups([]);
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setIsLoadingSubgroups(false);
        }
      });

    return () => controller.abort();
  }, [selectedGroup]);

  // Fetch gallery items cleanly with scroll reset on filter change
  useEffect(() => {
    if (!scanStatus.scan_complete) return;

    if (prevFilterKeyRef.current !== filterKey) {
      prevFilterKeyRef.current = filterKey;
      window.scrollTo({ top: 0, behavior: 'instant' });
      if (page !== 1) {
        setPage(1);
        return;
      }
    }

    const controller = new AbortController();
    setIsLoading(true);

    api
      .getGallery(
        {
          sort: sortBy,
          q: urlQuery,
          page,
          limit: settings.galleryBatchSize,
          group: selectedGroup,
          subgroup: selectedSubgroup,
        },
        controller.signal
      )
      .then((data) => {
        const items = Array.isArray(data?.items) ? data.items : [];
        setFiles((prev) => (page === 1 ? items : [...prev, ...items]));
        setHasMore(page < (data?.total_pages || 0));
      })
      .catch((err) => {
        if (err.name === 'AbortError') return;
        notify(err.message || 'Failed to load gallery', 'error');
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setIsLoading(false);
        }
      });

    return () => controller.abort();
  }, [
    scanStatus.scan_complete,
    filterKey,
    page,
    sortBy,
    urlQuery,
    selectedGroup,
    selectedSubgroup,
    settings.galleryBatchSize,
    notify,
  ]);

  const loadMore = useCallback(() => {
    if (!isLoading && hasMore) {
      setPage((prev) => prev + 1);
    }
  }, [isLoading, hasMore]);

  const openViewer = useCallback(
    (index) => {
      lastViewerIndexRef.current = index;
      setViewerIndex(index);
      if (!location.state?.viewerOpen) {
        navigate(
          { pathname: location.pathname, search: location.search },
          { state: { viewerOpen: true } }
        );
      }
    },
    [location.pathname, location.search, location.state, navigate]
  );

  const handleViewerIndexChange = useCallback((nextIndex) => {
    lastViewerIndexRef.current = nextIndex;
    setViewerIndex(nextIndex);
  }, []);

  const closeViewer = useCallback(() => {
    setRestoreFocusIndex(lastViewerIndexRef.current);
    setViewerIndex(null);
    if (location.state?.viewerOpen) {
      navigate(-1);
    }
  }, [location.state, navigate]);

  const handleFilterTag = useCallback(
    (tag) => {
      setViewerIndex(null);
      setQueryInput(tag);
      updateParams({ q: tag }, { replace: Boolean(location.state?.viewerOpen) });
    },
    [location.state, updateParams]
  );

  const clearFilters = useCallback(() => {
    setQueryInput('');
    setSearchParams({}, { replace: false });
  }, [setSearchParams]);

  const handleLike = useCallback(
    async (fileId) => {
      setFiles((prev) =>
        prev.map((f) => (f.id === fileId ? { ...f, liked: f.liked ? 0 : 1 } : f))
      );
      try {
        await api.toggleLike(fileId);
      } catch (err) {
        setFiles((prev) =>
          prev.map((f) => (f.id === fileId ? { ...f, liked: f.liked ? 0 : 1 } : f))
        );
        notify(err.message || 'Failed to update like', 'error');
      }
    },
    [notify]
  );

  const handleDelete = useCallback(
    async (fileId) => {
      const snapshotFiles = files;
      const snapshotIndex = viewerIndex;
      const nextFiles = files.filter((f) => f.id !== fileId);

      setFiles(nextFiles);

      if (viewerIndex !== null) {
        if (nextFiles.length === 0) {
          closeViewer();
        } else if (viewerIndex >= nextFiles.length) {
          const clamped = nextFiles.length - 1;
          lastViewerIndexRef.current = clamped;
          setViewerIndex(clamped);
        }
      }

      try {
        await api.deleteFile(fileId);
        notify('Moved to recycle bin');
      } catch (err) {
        setFiles(snapshotFiles);
        setViewerIndex(snapshotIndex);
        notify(err.message || 'Failed to delete file', 'error');
      }
    },
    [files, viewerIndex, closeViewer, notify]
  );

  if (!scanStatus.scan_complete) {
    return <ScanningDisplay progress={scanStatus.progress} total={scanStatus.total} />;
  }

  const hasActiveFilters = Boolean(urlQuery || selectedGroup || selectedSubgroup);
  const isTransitioning = isLoading && page === 1 && files.length > 0;

  return (
    <>
      <section className="gallery-toolbar" aria-label="Gallery filters">
        <div className="toolbar-row">
          <div className="search-field">
            <span className="search-field-icon">
              <SearchIcon size={14} />
            </span>
            <input
              ref={searchInputRef}
              type="text"
              className="search-input"
              placeholder="Filter filename or EXIF…"
              aria-label="Filter filename or EXIF"
              value={queryInput}
              onChange={(e) => setQueryInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Escape') {
                  if (queryInput) {
                    setQueryInput('');
                    updateParams({ q: '' }, { replace: true });
                  } else {
                    e.currentTarget.blur();
                  }
                }
              }}
            />
            {queryInput ? (
              <button
                type="button"
                className="search-clear-btn"
                onClick={() => {
                  setQueryInput('');
                  updateParams({ q: '' }, { replace: true });
                }}
                aria-label="Clear filter"
              >
                <CloseIcon size={13} />
              </button>
            ) : (
              <kbd className="search-kbd" aria-hidden="true">
                /
              </kbd>
            )}
          </div>

          <div className="toolbar-controls">
            <div className="density-group" role="group" aria-label="Grid density">
              {DENSITY_OPTIONS.map(({ value, label, Icon }) => (
                <button
                  key={value}
                  type="button"
                  className={`density-btn${settings.gridDensity === value ? ' active' : ''}`}
                  onClick={() => saveSettings({ gridDensity: value })}
                  title={label}
                  aria-label={label}
                  aria-pressed={settings.gridDensity === value}
                >
                  <Icon size={13} />
                </button>
              ))}
            </div>

            <select
              className="sort-select"
              aria-label="Sort media"
              value={sortBy}
              onChange={(e) => updateParams({ sort: e.target.value })}
            >
              {SORT_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>

            {sortBy === 'random' && (
              <button
                type="button"
                className="icon-btn"
                onClick={() => setShuffleTick((t) => t + 1)}
                title="Reshuffle gallery"
                aria-label="Reshuffle gallery"
              >
                <RefreshIcon size={15} />
              </button>
            )}
          </div>
        </div>

        {groups.length > 0 && (
          <div className="filter-rail" role="tablist" aria-label="Groups">
            <button
              type="button"
              role="tab"
              aria-selected={selectedGroup === ''}
              className={`filter-chip${selectedGroup === '' ? ' active' : ''}`}
              onClick={() => updateParams({ group: '', subgroup: '' })}
            >
              All
            </button>
            {groups.map((group) => (
              <button
                key={group.group_tag}
                type="button"
                role="tab"
                aria-selected={selectedGroup === group.group_tag}
                className={`filter-chip${selectedGroup === group.group_tag ? ' active' : ''}`}
                onClick={() => updateParams({ group: group.group_tag, subgroup: '' })}
              >
                <span>{group.group_tag}</span>
                <span className="filter-chip-count">{group.count}</span>
              </button>
            ))}
          </div>
        )}

        {selectedGroup && (isLoadingSubgroups || subgroups.length > 0) && (
          <div className="filter-rail sub-rail" role="tablist" aria-label="Subgroups">
            {isLoadingSubgroups ? (
              <span className="filter-rail-status">Loading subfolders…</span>
            ) : (
              <>
                <button
                  type="button"
                  role="tab"
                  aria-selected={selectedSubgroup === ''}
                  className={`filter-chip${selectedSubgroup === '' ? ' active' : ''}`}
                  onClick={() => updateParams({ subgroup: '' })}
                >
                  All {selectedGroup}
                </button>
                {subgroups.map((sub) => (
                  <button
                    key={sub}
                    type="button"
                    role="tab"
                    aria-selected={selectedSubgroup === sub}
                    className={`filter-chip${selectedSubgroup === sub ? ' active' : ''}`}
                    onClick={() => updateParams({ subgroup: sub })}
                  >
                    {sub}
                  </button>
                ))}
              </>
            )}
          </div>
        )}
      </section>

      <Gallery
        files={files}
        density={settings.gridDensity}
        onSelect={openViewer}
        onLoadMore={loadMore}
        hasMore={hasMore}
        isLoading={isLoading}
        isDimmed={isTransitioning}
        focusIndex={restoreFocusIndex}
        onFocusRestored={() => setRestoreFocusIndex(null)}
        hasActiveFilters={hasActiveFilters}
        onClearFilters={clearFilters}
      />

      {isLoading && (
        <div className="gallery-footer-loader" aria-label="Loading media">
          <div className="spinner" />
        </div>
      )}

      {viewerIndex !== null && files.length > 0 && (
        <Viewer
          files={files}
          activeIndex={viewerIndex}
          onIndexChange={handleViewerIndexChange}
          onClose={closeViewer}
          onLike={handleLike}
          onDelete={handleDelete}
          onLoadMore={loadMore}
          onFilterTag={handleFilterTag}
          zoomLevel={settings.zoomLevel}
          isLoadingMore={isLoading && page > 1}
          shortcutsOpen={shortcutsOpen}
        />
      )}
    </>
  );
}
