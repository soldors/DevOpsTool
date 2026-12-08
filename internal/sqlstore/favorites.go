package sqlstore

// favorites.go · 收藏对象/SQL 片段的线程安全 JSON 持久化。

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"opstool/internal/core/atomicfile"
)

type FavoriteKind string

const (
	FavoriteKindObject  FavoriteKind = "object"
	FavoriteKindSnippet FavoriteKind = "snippet"
)

type FavoriteItem struct {
	ID         string       `json:"id"`
	Kind       FavoriteKind `json:"kind"`
	Title      string       `json:"title"`
	Group      string       `json:"group,omitempty"`
	Pinned     bool         `json:"pinned"`
	ConnID     string       `json:"conn_id,omitempty"`
	ConnName   string       `json:"conn_name,omitempty"`
	Dialect    string       `json:"dialect,omitempty"`
	Database   string       `json:"database,omitempty"`
	Schema     string       `json:"schema,omitempty"`
	ObjectName string       `json:"object_name,omitempty"`
	ObjectType string       `json:"object_type,omitempty"`
	SQL        string       `json:"sql,omitempty"`
	Trigger    string       `json:"trigger,omitempty"`
	Path       string       `json:"path,omitempty"`
	CreatedAt  time.Time    `json:"created_at"`
	UpdatedAt  time.Time    `json:"updated_at"`
	LastUsedAt time.Time    `json:"last_used_at"`
}

type favoritesDoc struct {
	Version int            `json:"version"`
	Items   []FavoriteItem `json:"items"`
}

type FavoritesStore struct {
	mu    sync.Mutex
	path  string
	items []FavoriteItem
}

func OpenFavorites(path string) *FavoritesStore {
	items, _ := readFavoriteItems(path)
	return &FavoritesStore{path: path, items: items}
}

func readFavoriteItems(path string) ([]FavoriteItem, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc favoritesDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return doc.Items, nil
}

func (s *FavoritesStore) Path() string { return s.path }

func (s *FavoritesStore) Items() []FavoriteItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]FavoriteItem(nil), s.items...)
	sortFavorites(out)
	return out
}

func sortFavorites(items []FavoriteItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Pinned != items[j].Pinned {
			return items[i].Pinned
		}
		return favoriteStamp(items[i]).After(favoriteStamp(items[j]))
	})
}

func favoriteStamp(it FavoriteItem) time.Time {
	if it.LastUsedAt.After(it.UpdatedAt) {
		if it.LastUsedAt.After(it.CreatedAt) {
			return it.LastUsedAt
		}
		return it.CreatedAt
	}
	if it.UpdatedAt.After(it.CreatedAt) {
		return it.UpdatedAt
	}
	return it.CreatedAt
}

func objectKey(connID, database, schema, name, typ string) string {
	h := sha1.Sum([]byte(strings.Join([]string{connID, database, schema, name, typ}, "\x00")))
	return hex.EncodeToString(h[:])
}

func (s *FavoritesStore) findObjectLocked(connID, database, schema, name, typ string) int {
	for i := range s.items {
		it := s.items[i]
		if it.Kind != FavoriteKindObject {
			continue
		}
		if it.ConnID == connID && it.Database == database && it.Schema == schema &&
			it.ObjectName == name && it.ObjectType == typ {
			return i
		}
	}
	return -1
}

func (s *FavoritesStore) IsObjectFavorited(connID, database, schema, name, typ string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findObjectLocked(connID, database, schema, name, typ) >= 0
}

// RemoveObject 按对象自然键删除收藏，兼容节点 ID 与持久化 ID 不一致的旧数据。
func (s *FavoritesStore) RemoveObject(connID, database, schema, name, typ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.findObjectLocked(connID, database, schema, name, typ)
	if idx < 0 {
		return nil
	}
	s.items = append(s.items[:idx], s.items[idx+1:]...)
	return s.saveLocked()
}

// ToggleObjectFavorite 返回切换后的收藏状态。
func (s *FavoritesStore) ToggleObjectFavorite(it FavoriteItem) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.findObjectLocked(it.ConnID, it.Database, it.Schema, it.ObjectName, it.ObjectType)
	now := time.Now().UTC()
	if idx >= 0 {
		s.items = append(s.items[:idx], s.items[idx+1:]...)
		if err := s.saveLocked(); err != nil {
			return false, err
		}
		return false, nil
	}
	it.Kind = FavoriteKindObject
	if it.ID == "" {
		it.ID = objectKey(it.ConnID, it.Database, it.Schema, it.ObjectName, it.ObjectType)
	}
	if it.CreatedAt.IsZero() {
		it.CreatedAt = now
	}
	it.UpdatedAt, it.LastUsedAt = now, now
	s.items = append(s.items, it)
	if err := s.saveLocked(); err != nil {
		return false, err
	}
	return true, nil
}

func ValidTrigger(trigger string) bool {
	for _, r := range trigger {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func (s *FavoritesStore) Upsert(it FavoriteItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it.Trigger = strings.TrimSpace(it.Trigger)
	if it.Kind == FavoriteKindSnippet && it.Trigger != "" && !ValidTrigger(it.Trigger) {
		return fmt.Errorf("无效的片段触发词")
	}
	now := time.Now().UTC()
	if it.CreatedAt.IsZero() {
		it.CreatedAt = now
	}
	it.UpdatedAt = now
	if it.Kind == FavoriteKindObject {
		if idx := s.findObjectLocked(it.ConnID, it.Database, it.Schema, it.ObjectName, it.ObjectType); idx >= 0 {
			it.ID = s.items[idx].ID
			it.CreatedAt = s.items[idx].CreatedAt
			return s.replaceItemLocked(idx, it)
		}
	}
	if it.ID == "" {
		it.ID = fmt.Sprintf("snippet-%d", now.UnixNano())
	}
	for i := range s.items {
		if s.items[i].ID == it.ID {
			it.CreatedAt = s.items[i].CreatedAt
			return s.replaceItemLocked(i, it)
		}
	}
	return s.commitItemsLocked(append(s.items, it))
}

func (s *FavoritesStore) replaceItemLocked(index int, item FavoriteItem) error {
	items := slices.Clone(s.items)
	items[index] = item
	return s.commitItemsLocked(items)
}

func (s *FavoritesStore) commitItemsLocked(items []FavoriteItem) error {
	if err := writeFavoriteItems(s.path, items, true); err != nil {
		return err
	}
	s.items = items
	return nil
}

func (s *FavoritesStore) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			items := slices.Delete(slices.Clone(s.items), i, i+1)
			return s.commitItemsLocked(items)
		}
	}
	return nil
}

func (s *FavoritesStore) SetPinned(id string, pinned bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Pinned = pinned
			s.items[i].UpdatedAt = time.Now().UTC()
			return s.saveLocked()
		}
	}
	return nil
}

func (s *FavoritesStore) MarkUsed(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].LastUsedAt = time.Now().UTC()
			return s.saveLocked()
		}
	}
	return nil
}

func (s *FavoritesStore) saveLocked() error {
	return writeFavoriteItems(s.path, s.items, true)
}

func writeFavoriteItems(path string, items []FavoriteItem, overwrite bool) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	doc := favoritesDoc{Version: 1, Items: items}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return atomicfile.Publish(f.Name(), path, overwrite)
}
