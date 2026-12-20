package scanner

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"imeji/internal/config"
	"imeji/internal/db"
	"imeji/internal/media"
	"imeji/internal/thumbnails"
)

const (
	batchCommitSize = 100
	deleteChunkSize = 1000
)

type dbFileState struct {
	size  int64
	mtime float64
}

type videoDimCacheEntry struct {
	size   int64
	mtime  float64
	width  int
	height int
}

type discoveredFile struct {
	path  string
	size  int64
	mtime float64
	ftype string
}

type processedRecord struct {
	path        string
	filename    string
	ftype       string
	size        int64
	mtime       float64
	userComment *string
	width       *int
	height      *int
	exif        *string
	groupTag    *string
	subgroup    *string
	isUpdate    bool
	cacheVideo  bool
}

// Status represents the JSON persisted in scan_status.json.
type Status struct {
	Progress int `json:"progress"`
	Total    int `json:"total"`
}

// Scanner handles bulk directory scanning, single-file upserts/deletes, and thumbnail precomputation.
type Scanner struct {
	bgCtx   context.Context
	cfg     *config.Config
	db      *sql.DB
	thumbs  *thumbnails.Generator
	scanMu  sync.Mutex
	running atomic.Bool
}

func New(bgCtx context.Context, cfg *config.Config, database *sql.DB, thumbs *thumbnails.Generator) *Scanner {
	if bgCtx == nil {
		bgCtx = context.Background()
	}
	return &Scanner{
		bgCtx:  bgCtx,
		cfg:    cfg,
		db:     database,
		thumbs: thumbs,
	}
}

// IsRunning reports whether a library scan or cache reset is currently active.
func (s *Scanner) IsRunning() bool {
	return s.running.Load()
}

// StartAsync launches a non-blocking background scan. Returns false if a scan is already running.
func (s *Scanner) StartAsync(limit int) bool {
	if !s.running.CompareAndSwap(false, true) {
		return false
	}
	s.updateScanStatus(0, 0)
	go func() {
		defer s.running.Store(false)
		if err := s.scanInternal(s.bgCtx, limit); err != nil && s.bgCtx.Err() == nil {
			slog.Error("background scan failed", "err", err)
		}
	}()
	return true
}

// StartCacheCleanupAsync resets the database and runs a fresh background scan without blocking HTTP callers.
func (s *Scanner) StartCacheCleanupAsync(limit int) bool {
	if !s.running.CompareAndSwap(false, true) {
		return false
	}
	_ = os.Remove(s.cfg.InitialScanFlagPath)
	s.updateScanStatus(0, 0)

	go func() {
		defer s.running.Store(false)

		s.scanMu.Lock()
		slog.Info("resetting database for cache cleanup")
		err := db.ResetData(s.db)
		s.scanMu.Unlock()

		if err != nil {
			slog.Error("cache cleanup db reset failed", "err", err)
			return
		}

		if err := s.scanInternal(s.bgCtx, limit); err != nil {
			if s.bgCtx.Err() == nil {
				slog.Error("cache cleanup rescan failed", "err", err)
			}
			return
		}

		if err := os.WriteFile(s.cfg.InitialScanFlagPath, []byte("done"), 0o644); err != nil {
			slog.Warn("failed to recreate initial scan flag", "err", err)
		}
		slog.Info("cache cleanup and re-scan completed")
	}()
	return true
}

// Scan discovers new/modified files, extracts metadata concurrently, commits in batches,
// and (when limit <= 0) removes database rows for files that no longer exist on disk.
func (s *Scanner) Scan(ctx context.Context, limit int) error {
	s.running.Store(true)
	defer s.running.Store(false)
	return s.scanInternal(ctx, limit)
}

func (s *Scanner) scanInternal(ctx context.Context, limit int) error {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()

	startTime := time.Now()
	slog.Info("starting library scan", "limit", limit, "gallery_path", s.cfg.GalleryPath)

	dbMedia, err := s.loadExistingMedia()
	if err != nil {
		return fmt.Errorf("load existing media: %w", err)
	}
	slog.Info("loaded existing database records", "count", len(dbMedia))

	videoCache, err := s.loadVideoCache()
	if err != nil {
		slog.Warn("failed to load video dimensions cache", "err", err)
		videoCache = make(map[string]videoDimCacheEntry)
	}

	discoveryStart := time.Now()
	toProcess, discoveredPaths, err := s.discoverFiles(ctx, dbMedia, limit)
	if err != nil {
		return fmt.Errorf("discover files: %w", err)
	}
	discoveryElapsed := time.Since(discoveryStart)
	slog.Info("discovery complete",
		"needs_processing", len(toProcess),
		"discovered_total", len(discoveredPaths),
		"elapsed", discoveryElapsed.Round(time.Millisecond),
	)

	if len(toProcess) > 0 {
		added, updated, err := s.processFiles(ctx, toProcess, dbMedia, videoCache)
		if err != nil {
			return fmt.Errorf("process files: %w", err)
		}
		slog.Info("metadata commit complete", "added", added, "updated", updated)
	} else {
		s.updateScanStatus(0, 0)
	}

	// Deletion phase only runs on unlimited full scans to avoid losing records on partial scans.
	if limit <= 0 {
		var toDelete []string
		for p := range dbMedia {
			if _, stillExists := discoveredPaths[p]; !stillExists {
				toDelete = append(toDelete, p)
			}
		}
		if len(toDelete) > 0 {
			slog.Info("removing deleted files from database", "count", len(toDelete))
			if err := s.deletePathsInChunks(toDelete); err != nil {
				return fmt.Errorf("delete missing paths: %w", err)
			}
		}
	} else {
		slog.Info("scan limit active; skipping deletion phase")
	}

	slog.Info("library scan finished", "elapsed", time.Since(startTime).Round(time.Millisecond))
	return nil
}

func (s *Scanner) loadExistingMedia() (map[string]dbFileState, error) {
	rows, err := s.db.Query("SELECT path, COALESCE(size, 0), COALESCE(mtime, 0) FROM media")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[string]dbFileState)
	for rows.Next() {
		var p string
		var st dbFileState
		if err := rows.Scan(&p, &st.size, &st.mtime); err != nil {
			return nil, err
		}
		result[p] = st
	}
	return result, rows.Err()
}

func (s *Scanner) loadVideoCache() (map[string]videoDimCacheEntry, error) {
	rows, err := s.db.Query("SELECT path, file_size, file_mtime, width, height FROM video_dimensions_cache")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cache := make(map[string]videoDimCacheEntry)
	for rows.Next() {
		var p string
		var entry videoDimCacheEntry
		if err := rows.Scan(&p, &entry.size, &entry.mtime, &entry.width, &entry.height); err != nil {
			return nil, err
		}
		cache[p] = entry
	}
	return cache, rows.Err()
}

func (s *Scanner) discoverFiles(
	ctx context.Context,
	dbMedia map[string]dbFileState,
	limit int,
) ([]discoveredFile, map[string]struct{}, error) {
	entries, err := os.ReadDir(s.cfg.GalleryPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read gallery root %s: %w", s.cfg.GalleryPath, err)
	}

	var (
		mu              sync.Mutex
		toProcess       []discoveredFile
		discoveredPaths map[string]struct{}
		subdirs         []string
	)
	if limit <= 0 {
		discoveredPaths = make(map[string]struct{}, len(dbMedia))
	}

	var limitReached atomic.Bool

	checkFile := func(fullPath string, info fs.FileInfo) {
		ftype, ok := media.ClassifyExtension(fullPath)
		if !ok {
			return
		}

		size := info.Size()
		mtime := float64(info.ModTime().Unix())

		needsProc := false
		if existing, exists := dbMedia[fullPath]; !exists {
			needsProc = true
		} else if existing.size != size || int64(existing.mtime) != int64(mtime) {
			needsProc = true
		}

		mu.Lock()
		defer mu.Unlock()
		if discoveredPaths != nil {
			discoveredPaths[fullPath] = struct{}{}
		}
		if needsProc {
			if limit > 0 && len(toProcess) >= limit {
				limitReached.Store(true)
				return
			}
			toProcess = append(toProcess, discoveredFile{
				path:  fullPath,
				size:  size,
				mtime: mtime,
				ftype: ftype,
			})
			if limit > 0 && len(toProcess) >= limit {
				limitReached.Store(true)
			}
		}
	}

	for _, entry := range entries {
		name := entry.Name()
		fullPath := filepath.Join(s.cfg.GalleryPath, name)
		if entry.IsDir() {
			if name == "recyclebin" || name == "liked" {
				continue
			}
			subdirs = append(subdirs, fullPath)
			continue
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			checkFile(fullPath, info)
		}
	}

	// Walk top-level subdirectories concurrently
	workers := s.cfg.ScanWorkers
	if workers <= 0 {
		workers = 4
	}
	if workers > 4 {
		workers = 4
	}
	if len(subdirs) < workers {
		workers = len(subdirs)
	}
	if workers > 0 {
		dirCh := make(chan string, len(subdirs))
		for _, d := range subdirs {
			dirCh <- d
		}
		close(dirCh)

		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for dir := range dirCh {
					if ctx.Err() != nil || limitReached.Load() {
						return
					}
					_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
						if ctx.Err() != nil || limitReached.Load() {
							return filepath.SkipAll
						}
						if walkErr != nil {
							slog.Warn("walk error", "path", p, "err", walkErr)
							return nil
						}
						if d.IsDir() {
							if strings.Contains(p, s.cfg.RecycleBinPath) {
								return filepath.SkipDir
							}
							return nil
						}
						if d.Type()&os.ModeSymlink != 0 {
							return nil
						}
						info, err := d.Info()
						if err != nil || !info.Mode().IsRegular() {
							return nil
						}
						checkFile(p, info)
						return nil
					})
				}
			}()
		}
		wg.Wait()
	}

	return toProcess, discoveredPaths, ctx.Err()
}

func (s *Scanner) processFiles(
	ctx context.Context,
	files []discoveredFile,
	dbMedia map[string]dbFileState,
	videoCache map[string]videoDimCacheEntry,
) (int, int, error) {
	cpuWorkers := s.cfg.ScanWorkers
	if cpuWorkers <= 0 {
		cpuWorkers = runtime.NumCPU()
		if cpuWorkers > 8 {
			cpuWorkers = 8
		}
		if cpuWorkers < 2 {
			cpuWorkers = 2
		}
	}

	jobs := make(chan discoveredFile, cpuWorkers*4)
	results := make(chan processedRecord, cpuWorkers*4)

	var wg sync.WaitGroup
	for i := 0; i < cpuWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for df := range jobs {
				if ctx.Err() != nil {
					return
				}
				rec := s.buildRecord(ctx, df, dbMedia, videoCache)
				results <- rec
			}
		}()
	}

	go func() {
		for _, df := range files {
			select {
			case jobs <- df:
			case <-ctx.Done():
				close(jobs)
				return
			}
		}
		close(jobs)
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	var (
		addBuf    []processedRecord
		updateBuf []processedRecord
		cacheBuf  []processedRecord
		totalAdd  int
		totalUpd  int
		processed int
		total     = len(files)
	)

	s.updateScanStatus(0, total)

	for rec := range results {
		processed++
		if rec.isUpdate {
			updateBuf = append(updateBuf, rec)
		} else {
			addBuf = append(addBuf, rec)
		}
		if rec.cacheVideo && rec.width != nil && rec.height != nil {
			cacheBuf = append(cacheBuf, rec)
		}

		if len(addBuf) >= batchCommitSize {
			if err := s.flushInserts(addBuf); err != nil {
				return totalAdd, totalUpd, err
			}
			totalAdd += len(addBuf)
			addBuf = addBuf[:0]
		}
		if len(updateBuf) >= batchCommitSize {
			if err := s.flushUpdates(updateBuf); err != nil {
				return totalAdd, totalUpd, err
			}
			totalUpd += len(updateBuf)
			updateBuf = updateBuf[:0]
		}
		if len(cacheBuf) >= batchCommitSize {
			_ = s.flushVideoCache(cacheBuf)
			cacheBuf = cacheBuf[:0]
		}

		if processed%50 == 0 || processed == total {
			slog.Info("metadata extraction progress", "processed", processed, "total", total)
			s.updateScanStatus(processed, total)
		}
	}

	if len(addBuf) > 0 {
		if err := s.flushInserts(addBuf); err != nil {
			return totalAdd, totalUpd, err
		}
		totalAdd += len(addBuf)
	}
	if len(updateBuf) > 0 {
		if err := s.flushUpdates(updateBuf); err != nil {
			return totalAdd, totalUpd, err
		}
		totalUpd += len(updateBuf)
	}
	if len(cacheBuf) > 0 {
		_ = s.flushVideoCache(cacheBuf)
	}

	return totalAdd, totalUpd, nil
}

func (s *Scanner) buildRecord(
	ctx context.Context,
	df discoveredFile,
	dbMedia map[string]dbFileState,
	videoCache map[string]videoDimCacheEntry,
) processedRecord {
	var meta media.Metadata
	cacheVideo := false

	if df.ftype == "video" {
		if cached, ok := videoCache[df.path]; ok && cached.size == df.size && int64(cached.mtime) == int64(df.mtime) {
			w, h := cached.width, cached.height
			meta.Width = &w
			meta.Height = &h
		} else {
			meta = media.ExtractMetadata(ctx, df.path, df.ftype)
			cacheVideo = true
		}
	} else {
		meta = media.ExtractMetadata(ctx, df.path, df.ftype)
	}

	groupTag, subgroup := s.extractGroupAndSubgroup(df.path)
	_, isUpdate := dbMedia[df.path]
	return processedRecord{
		path:        df.path,
		filename:    filepath.Base(df.path),
		ftype:       df.ftype,
		size:        df.size,
		mtime:       df.mtime,
		userComment: meta.UserComment,
		width:       meta.Width,
		height:      meta.Height,
		exif:        meta.ExifJSON,
		groupTag:    groupTag,
		subgroup:    subgroup,
		isUpdate:    isUpdate,
		cacheVideo:  cacheVideo,
	}
}

func (s *Scanner) extractGroupAndSubgroup(fullPath string) (*string, *string) {
	rel, err := filepath.Rel(s.cfg.GalleryPath, fullPath)
	if err != nil {
		return nil, nil
	}
	parts := strings.Split(rel, string(os.PathSeparator))
	var groupTag, subgroup *string
	if len(parts) > 1 && parts[0] != "" && parts[0] != "." {
		g := parts[0]
		groupTag = &g
	}
	if len(parts) > 2 && parts[1] != "" && parts[1] != "." {
		sub := parts[1]
		subgroup = &sub
	}
	return groupTag, subgroup
}

func (s *Scanner) flushInserts(records []processedRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
		INSERT INTO media (path, filename, type, size, mtime, user_comment, width, height, exif, group_tag, subgroup)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for _, r := range records {
		if _, err := stmt.Exec(
			r.path, r.filename, r.ftype, r.size, r.mtime,
			r.userComment, r.width, r.height, r.exif, r.groupTag, r.subgroup,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Scanner) flushUpdates(records []processedRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
		UPDATE media
		SET size=?, mtime=?, user_comment=?, width=?, height=?, exif=?, group_tag=?, subgroup=?
		WHERE path=?
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for _, r := range records {
		if _, err := stmt.Exec(
			r.size, r.mtime, r.userComment, r.width, r.height, r.exif, r.groupTag, r.subgroup, r.path,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Scanner) flushVideoCache(records []processedRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
		INSERT OR REPLACE INTO video_dimensions_cache (path, file_size, file_mtime, width, height)
		VALUES (?, ?, ?, ?, ?)
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for _, r := range records {
		if r.width == nil || r.height == nil {
			continue
		}
		_, _ = stmt.Exec(r.path, r.size, r.mtime, *r.width, *r.height)
	}
	return tx.Commit()
}

func (s *Scanner) deletePathsInChunks(paths []string) error {
	for i := 0; i < len(paths); i += deleteChunkSize {
		end := i + deleteChunkSize
		if end > len(paths) {
			end = len(paths)
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		stmt, err := tx.Prepare("DELETE FROM media WHERE path = ?")
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		for _, p := range paths[i:end] {
			if _, err := stmt.Exec(p); err != nil {
				_ = stmt.Close()
				_ = tx.Rollback()
				return err
			}
		}
		_ = stmt.Close()
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scanner) updateScanStatus(progress, total int) {
	b, err := json.Marshal(Status{Progress: progress, Total: total})
	if err != nil {
		return
	}
	if err := media.WriteFileAtomic(s.cfg.ScanStatusPath, b, 0o644); err != nil {
		slog.Warn("failed to write scan status", "err", err)
	}
}

// ProcessSingleFile upserts a single file into the database (used by the real-time watcher).
func (s *Scanner) ProcessSingleFile(ctx context.Context, path string) error {
	ftype, ok := media.ClassifyExtension(path)
	if !ok {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			slog.Warn("file disappeared before processing", "path", path)
			return nil
		}
		return err
	}
	if info.IsDir() {
		return nil
	}

	meta := media.ExtractMetadata(ctx, path, ftype)
	groupTag, subgroup := s.extractGroupAndSubgroup(path)
	mtime := float64(info.ModTime().Unix())

	var existingID int64
	err = s.db.QueryRow("SELECT id FROM media WHERE path = ?", path).Scan(&existingID)
	switch err {
	case nil:
		_, err = s.db.Exec(
			`UPDATE media SET size=?, mtime=?, user_comment=?, width=?, height=?, exif=?, group_tag=?, subgroup=? WHERE path=?`,
			info.Size(), mtime, meta.UserComment, meta.Width, meta.Height, meta.ExifJSON, groupTag, subgroup, path,
		)
		if err == nil {
			slog.Info("updated media record", "path", path)
		}
		return err
	case sql.ErrNoRows:
		_, err = s.db.Exec(
			`INSERT INTO media (path, filename, type, size, mtime, user_comment, width, height, exif, group_tag, subgroup)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			path, filepath.Base(path), ftype, info.Size(), mtime,
			meta.UserComment, meta.Width, meta.Height, meta.ExifJSON, groupTag, subgroup,
		)
		if err == nil {
			slog.Info("inserted new media record", "path", path)
		}
		return err
	default:
		return err
	}
}

// DeleteSingleFile removes a media record and its cached thumbnails (used by the real-time watcher).
func (s *Scanner) DeleteSingleFile(path string) error {
	var id int64
	err := s.db.QueryRow("SELECT id FROM media WHERE path = ?", path).Scan(&id)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}

	if _, err := s.db.Exec("DELETE FROM media WHERE id = ?", id); err != nil {
		return err
	}
	slog.Info("deleted media record", "path", path, "id", id)
	s.thumbs.Delete(id)
	return nil
}

// PrecomputeMissingThumbnails scans a paginated slice of media rows and generates missing thumbnails concurrently.
func (s *Scanner) PrecomputeMissingThumbnails(ctx context.Context, batchSize int, lastProcessedID int64) (bool, int64, error) {
	rows, err := s.db.Query(
		"SELECT id, path, COALESCE(type, 'video') FROM media WHERE id > ? ORDER BY id LIMIT ?",
		lastProcessedID, batchSize*2,
	)
	if err != nil {
		return false, lastProcessedID, err
	}
	defer rows.Close()

	type thumbJob struct {
		id    int64
		path  string
		ftype string
	}

	var missing []thumbJob
	maxIDSeen := lastProcessedID

	for rows.Next() {
		var job thumbJob
		if err := rows.Scan(&job.id, &job.path, &job.ftype); err != nil {
			return false, lastProcessedID, err
		}
		if job.id > maxIDSeen {
			maxIDSeen = job.id
		}
		dst, _ := s.thumbs.ThumbPathAndMime(job.id, job.path, job.ftype)
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			missing = append(missing, job)
			if len(missing) >= batchSize {
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return false, lastProcessedID, err
	}

	if len(missing) == 0 {
		if maxIDSeen == lastProcessedID {
			return false, 0, nil
		}
		return false, maxIDSeen, nil
	}

	slog.Info("precomputing missing thumbnails", "count", len(missing))

	thumbWorkers := s.cfg.ThumbWorkers
	if thumbWorkers <= 0 {
		thumbWorkers = runtime.NumCPU()
		if thumbWorkers > 4 {
			thumbWorkers = 4
		}
		if thumbWorkers < 2 {
			thumbWorkers = 2
		}
	}

	jobCh := make(chan thumbJob, len(missing))
	for _, j := range missing {
		jobCh <- j
	}
	close(jobCh)

	var wg sync.WaitGroup
	for i := 0; i < thumbWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				if ctx.Err() != nil {
					return
				}
				if _, err := os.Stat(job.path); os.IsNotExist(err) {
					continue
				}
				if err := s.thumbs.Generate(ctx, job.id, job.path, job.ftype); err != nil {
					slog.Error("failed to precompute thumbnail", "id", job.id, "err", err)
				}
			}
		}()
	}
	wg.Wait()

	return true, maxIDSeen, nil
}
