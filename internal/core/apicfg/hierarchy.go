package apicfg

// hierarchy.go · 集合子文件夹层级（阶段二·2）的纯逻辑：循环归属检测与后代枚举。
//
// 模型：Collection.ParentID 为空 = 顶层集合；非空 = 该节点下的子文件夹。
// 请求的 CollectionID 可指向顶层集合或任一文件夹（ListRequests 按 CollectionID 过滤）。

import (
	"time"

	"opstool/internal/core"
)

func timeNowUTC() time.Time { return time.Now().UTC().Truncate(time.Second) }

// IsDescendant 报告 candidate 是否为 ancestor 的后代（含自身）；用于阻止循环归属。
func (s *Store) IsDescendant(childID, ancestorID string) bool {
	if childID == "" || ancestorID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isDescendantLocked(childID, ancestorID)
}

func (s *Store) isDescendantLocked(childID, ancestorID string) bool {
	if childID == ancestorID {
		return true
	}
	// 从 childID 向上追溯到根，判断是否经过 ancestorID。
	guard := 0
	cur := childID
	for cur != "" && guard < 10000 {
		guard++
		col, ok := s.colls[cur]
		if !ok {
			return false
		}
		parent := col.ParentID
		if parent == "" {
			return false
		}
		if parent == ancestorID {
			return true
		}
		cur = parent
	}
	return false
}

// MoveFolder 把 folderID 的子节点（含自身 ParentID）设置到 targetParentID。
// 拒绝循环：target 是 folder 自身或其后代时为错误。空 target = 移到顶层。
func (s *Store) MoveFolder(folderID, targetParentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	col, ok := s.colls[folderID]
	if !ok {
		return core.NewError(core.ErrNotFound, "apicfg.move", "文件夹不存在", nil)
	}
	if targetParentID == folderID {
		return core.NewError(core.ErrInvalid, "apicfg.move", "不能把文件夹移动到自身之下", nil)
	}
	if targetParentID != "" {
		if _, ok := s.colls[targetParentID]; !ok {
			return core.NewError(core.ErrNotFound, "apicfg.move", "目标文件夹不存在", nil)
		}
		if s.isDescendantLocked(targetParentID, folderID) {
			return core.NewError(core.ErrInvalid, "apicfg.move", "不能把文件夹移动到其子文件夹之下（循环归属）", nil)
		}
	}
	col.ParentID = targetParentID
	col.UpdatedAt = timeNowUTC()
	next := s.snapshotEnv()
	next.Collections = appendWith(next.Collections, col)
	return s.writeAll(next, func() { s.colls[folderID] = col })
}

// FolderImpact 报告删除某文件夹的影响：子文件夹数与被直接/间接引用的请求数。
func (s *Store) FolderImpact(folderID string) (subfolders int, requests int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	desc := s.descendantSetLocked(folderID)
	for id := range desc {
		if id != folderID {
			subfolders++
		}
		for _, r := range s.reqs {
			if r.CollectionID == id {
				requests++
			}
		}
	}
	return
}

func (s *Store) descendantSetLocked(root string) map[string]bool {
	out := map[string]bool{root: true}
	changed := true
	for changed {
		changed = false
		for id, col := range s.colls {
			if out[id] {
				continue
			}
			if out[col.ParentID] {
				out[id] = true
				changed = true
			}
		}
	}
	return out
}

// DeleteCollectionTree 删除文件夹及其所有子文件夹，前提是整棵树内无请求。
// 有请求时返回错误并零改动（调用方用 FolderImpact 先提示）。
func (s *Store) DeleteCollectionTree(folderID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.colls[folderID]; !ok {
		return core.NewError(core.ErrNotFound, "apicfg.delete", "文件夹不存在", nil)
	}
	desc := s.descendantSetLocked(folderID)
	for _, r := range s.reqs {
		if desc[r.CollectionID] {
			return core.NewError(core.ErrState, "apicfg.delete", "文件夹内仍有请求，请先删除或移动", nil)
		}
	}
	next := s.snapshotEnv()
	kept := next.Collections[:0]
	for _, c := range next.Collections {
		if !desc[c.ID] {
			kept = append(kept, c)
		}
	}
	next.Collections = kept
	return s.writeAll(next, func() {
		for id := range desc {
			delete(s.colls, id)
		}
	})
}
