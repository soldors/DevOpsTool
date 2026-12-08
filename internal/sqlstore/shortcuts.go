package sqlstore

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"opstool/internal/core/atomicfile"
)

// OpenShortcuts loads a workspace's separate shortcut file. On first use, copy
// the triggered legacy snippets without sharing their editable SQL file paths.
func OpenShortcuts(path, favoritesPath string, defaults []FavoriteItem) (*FavoritesStore, error) {
	if path == "" {
		return &FavoritesStore{items: slices.Clone(defaults)}, nil
	}
	items, err := readFavoriteItems(path)
	switch {
	case err == nil:
		return &FavoritesStore{path: path, items: items}, nil
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}

	legacy, err := readFavoriteItems(favoritesPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取旧收藏以迁移触发词: %w", err)
	}
	hadSnippets := false
	for _, item := range legacy {
		if item.Kind != FavoriteKindSnippet {
			continue
		}
		hadSnippets = true
		if strings.TrimSpace(item.Trigger) != "" {
			item.Path = ""
			items = append(items, item)
		}
	}
	if !hadSnippets {
		items = slices.Clone(defaults)
	}
	if err := writeFavoriteItems(path, items, false); err != nil {
		if !errors.Is(err, atomicfile.ErrExists) {
			return nil, err
		}
		items, err = readFavoriteItems(path)
		if err != nil {
			return nil, err
		}
	}
	return &FavoritesStore{path: path, items: items}, nil
}
