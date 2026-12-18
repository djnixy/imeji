import React, { useState, useEffect, useCallback, useRef } from 'react';
import Gallery from '../components/Gallery';
import Viewer from '../components/Viewer';
import ScanningDisplay from '../components/ScanningDisplay';
import { SearchIcon, CloseIcon, RefreshIcon } from '../components/Icons';
import useDebounce from '../hooks/useDebounce';
import { useSettings } from '../contexts/SettingsContext';
import { useToast } from '../contexts/ToastContext';
import { api } from '../lib/api';

const SORT_OPTIONS = [
  { value: 'random', label: 'Random' },
  { value: 'date_desc', label: 'Newest' },
  { value: 'date_asc', label: 'Oldest' },
  { value: 'file_asc', label: 'Name A–Z' },
  { value: 'file_desc', label: 'Name Z–A' },
];

export default function GalleryPage() {
  const { settings } = useSettings();
  const { notify } = useToast();

  const [scanStatus, setScanStatus] = useState({
    scan_complete: false,
    progress: 0,
    total: 0,
  });

  const [files, setFiles] = useState([]);
  const [viewerIndex, setViewerIndex] = useState(null);

  const [sortBy, setSortBy] = useState('random');
  const [shuffleTick, setShuffleTick] = useState(0);
  const [query, setQuery] = useState('');
  const debouncedQuery = useDebounce(query, 350);

  const [groups, setGroups] = useState([]);
  const [selectedGroup, setSelectedGroup] = useState('');
  const [subgroups, setSubgroups] = useState([]);
  const [selectedSubgroup, setSelectedSubgroup] = useState('');
  const [isLoadingSubgroups, setIsLoadingSubgroups] = useState(false);

  const [page, setPage] = useState(1);
  const [hasMore, setHasMore] = useState(true);
  const [isLoading, setIsLoading] = useState(false);

  const filterKey = `${sortBy}|${debouncedQuery}|${selectedGroup}|${selectedSubgroup}|${shuffleTick}`;
  const prevFilterKeyRef = useRef(filterKey);

  // Poll scan status using sequential timeout (prevents overlapping polls)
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

  // Load top-level groups once scan finishes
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
      setSelectedSubgroup('');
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

  // Fetch gallery items cleanly without stale-page race conditions
  useEffect(() => {
    if (!scanStatus.scan_complete) return;

    if (prevFilterKeyRef.current !== filterKey) {
      prevFilterKeyRef.current = filterKey;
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
          q: debouncedQuery,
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
    debouncedQuery,
    selectedGroup,
    selectedSubgroup,
    settings.galleryBatchSize,
    notify,
  ]);

  // Infinite scroll sentinel
  const observerRef = useRef(null);
  const lastItemRef = useCallback(
    (node) => {
      if (isLoading) return;
      if (observerRef.current) observerRef.current.disconnect();
      observerRef.current = new IntersectionObserver(
        (entries) => {
          if (entries[0]?.isIntersecting && hasMore) {
            setPage((prev) => prev + 1);
          }
        },
        { rootMargin: '400px' }
      );
      if (node) observerRef.current.observe(node);
    },
    [isLoading, hasMore]
  );

  const loadMore = useCallback(() => {
    if (!isLoading && hasMore) {
      setPage((prev) => prev + 1);
    }
  }, [isLoading, hasMore]);

  const handleGroupSelect = (groupTag) => {
    setSelectedGroup(groupTag);
    setSelectedSubgroup('');
  };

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
          setViewerIndex(null);
        } else if (viewerIndex >= nextFiles.length) {
          setViewerIndex(nextFiles.length - 1);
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
    [files, viewerIndex, notify]
  );

  if (!scanStatus.scan_complete) {
    return <ScanningDisplay progress={scanStatus.progress} total={scanStatus.total} />;
  }

  return (
    <>
      <section className="gallery-toolbar" aria-label="Gallery filters">
        <div className="toolbar-row">
          <div className="search-field">
            <span className="search-field-icon">
              <SearchIcon size={14} />
            </span>
            <input
              type="text"
              className="search-input"
              placeholder="Filter filename or EXIF…"
              aria-label="Filter filename or EXIF"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            {query && (
              <button
                type="button"
                className="search-clear-btn"
                onClick={() => setQuery('')}
                aria-label="Clear filter"
              >
                <CloseIcon size={13} />
              </button>
            )}
          </div>

          <div className="toolbar-controls">
            <select
              className="sort-select"
              aria-label="Sort media"
              value={sortBy}
              onChange={(e) => setSortBy(e.target.value)}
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
              onClick={() => handleGroupSelect('')}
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
                onClick={() => handleGroupSelect(group.group_tag)}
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
                  onClick={() => setSelectedSubgroup('')}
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
                    onClick={() => setSelectedSubgroup(sub)}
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
        onSelect={setViewerIndex}
        lastItemRef={lastItemRef}
        isLoading={isLoading}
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
          onIndexChange={setViewerIndex}
          onClose={() => setViewerIndex(null)}
          onLike={handleLike}
          onDelete={handleDelete}
          onLoadMore={loadMore}
          zoomLevel={settings.zoomLevel}
          isLoadingMore={isLoading && page > 1}
        />
      )}
    </>
  );
}
