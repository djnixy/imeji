package media

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
)

// Item represents a row in the media table serialized for API responses.
type Item struct {
	ID           int64           `json:"id"`
	Filename     string          `json:"filename"`
	Path         string          `json:"path"`
	Size         *int64          `json:"size"`
	Mtime        *float64        `json:"mtime"`
	Liked        int             `json:"liked"`
	UserComment  *string         `json:"user_comment"`
	Type         *string         `json:"type"`
	Width        *int            `json:"width"`
	Height       *int            `json:"height"`
	Exif         json.RawMessage `json:"exif"`
	GroupTag     *string         `json:"group_tag"`
	OriginalPath *string         `json:"original_path"`
}

// SearchResult is the compact item returned by /api/search.
type SearchResult struct {
	ID          int64   `json:"id"`
	Filename    string  `json:"filename"`
	Type        *string `json:"type"`
	UserComment *string `json:"user_comment"`
}

// GroupCount represents a top-level folder group and its item count.
type GroupCount struct {
	GroupTag string `json:"group_tag"`
	Count    int    `json:"count"`
}

// GalleryResponse matches the paginated response of /api/gallery.
type GalleryResponse struct {
	TotalItems int    `json:"total_items"`
	Page       int    `json:"page"`
	TotalPages int    `json:"total_pages"`
	Items      []Item `json:"items"`
}

// RowScanner is shared by *sql.Row and *sql.Rows.
type RowScanner interface {
	Scan(dest ...any) error
}

// ScanItem scans a full media row matching MediaSelectColumns / MediaSelectColumnsM.
func ScanItem(s RowScanner) (Item, error) {
	var (
		item        Item
		size        sql.NullInt64
		mtime       sql.NullFloat64
		liked       sql.NullInt64
		userComment sql.NullString
		fType       sql.NullString
		width       sql.NullInt64
		height      sql.NullInt64
		exifStr     sql.NullString
		groupTag    sql.NullString
		origPath    sql.NullString
	)

	err := s.Scan(
		&item.ID,
		&item.Filename,
		&item.Path,
		&size,
		&mtime,
		&liked,
		&userComment,
		&fType,
		&width,
		&height,
		&exifStr,
		&groupTag,
		&origPath,
	)
	if err != nil {
		return Item{}, err
	}

	if size.Valid {
		v := size.Int64
		item.Size = &v
	}
	if mtime.Valid {
		v := mtime.Float64
		item.Mtime = &v
	}
	if liked.Valid {
		item.Liked = int(liked.Int64)
	}
	if userComment.Valid {
		v := userComment.String
		item.UserComment = &v
	}
	if fType.Valid {
		v := fType.String
		item.Type = &v
	}
	if width.Valid {
		v := int(width.Int64)
		item.Width = &v
	}
	if height.Valid {
		v := int(height.Int64)
		item.Height = &v
	}
	if groupTag.Valid {
		v := groupTag.String
		item.GroupTag = &v
	}
	if origPath.Valid {
		v := origPath.String
		item.OriginalPath = &v
	}

	item.Exif = ParseExifJSON(exifStr)
	return item, nil
}

// ParseExifJSON converts a nullable JSON string into a valid JSON object (default "{}").
func ParseExifJSON(raw sql.NullString) json.RawMessage {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return json.RawMessage("{}")
	}
	b := []byte(raw.String)
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil || obj == nil {
		return json.RawMessage("{}")
	}
	return json.RawMessage(b)
}

// MediaSelectColumns is the canonical column list matching ScanItem.
const MediaSelectColumns = "id, filename, path, size, mtime, liked, user_comment, type, width, height, exif, group_tag, original_path"

// MediaSelectColumnsM is MediaSelectColumns prefixed with alias "m".
const MediaSelectColumnsM = "m.id, m.filename, m.path, m.size, m.mtime, m.liked, m.user_comment, m.type, m.width, m.height, m.exif, m.group_tag, m.original_path"

var (
	ImageExtensions = map[string]bool{
		".jpg": true, ".jpeg": true, ".png": true,
		".webp": true, ".bmp": true, ".gif": true,
	}
	VideoExtensions = map[string]bool{
		".mp4": true, ".webm": true, ".mov": true,
		".avi": true, ".mkv": true,
	}
	AudioExtensions = map[string]bool{
		".mp3": true, ".wav": true, ".ogg": true,
		".flac": true, ".m4a": true, ".wma": true, ".aac": true,
	}
)

// ClassifyExtension returns ("image"|"video"|"audio", true) for supported media extensions.
func ClassifyExtension(path string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	if ImageExtensions[ext] {
		return "image", true
	}
	if VideoExtensions[ext] {
		return "video", true
	}
	if AudioExtensions[ext] {
		return "audio", true
	}
	return "", false
}
