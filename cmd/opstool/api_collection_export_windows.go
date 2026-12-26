package main

import (
	"opstool/internal/core/apicfg"
)

// exportAPICollection 把一个集合（含递归子文件夹）导出为 Postman v2.1 JSON。
// 写入前由 apicfg.ExportPostmanCollection 做脱敏；磁盘写入仍走原子发布。
func (d *nativeWindow) exportAPICollection(collID string) bool {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		d.setToast("集合不存在")
		return false
	}
	var descendants []int
	var collect func(string)
	collect = func(parent string) {
		for _, child := range a.apiChildCollections(parent) {
			if child < 0 || child >= len(a.collections) || child == ci {
				continue
			}
			descendants = append(descendants, child)
			collect(a.collections[child].id)
		}
	}
	collect(collID)

	root := a.collections[ci]
	rootCfg := apicfg.Collection{ID: root.id, Name: root.name, ParentID: root.parentID}
	subs := make([]apicfg.Collection, 0, len(descendants))
	var reqs []apicfg.Request
	for _, spec := range root.reqs {
		reqs = append(reqs, apiConfigFromSpec(root.id, spec))
	}
	for _, idx := range descendants {
		c := a.collections[idx]
		subs = append(subs, apicfg.Collection{ID: c.id, Name: c.name, ParentID: c.parentID})
		for _, spec := range c.reqs {
			reqs = append(reqs, apiConfigFromSpec(c.id, spec))
		}
	}
	data, err := apicfg.ExportPostmanCollection(rootCfg, subs, reqs)
	if err != nil {
		d.setToast("导出集合失败：" + err.Error())
		return false
	}
	path := d.saveFileDialog("导出集合 (Postman JSON)", sanitizeFileName(root.name)+".postman.json")
	if path == "" {
		return false
	}
	if err := apiWriteBodyAtomic(path, string(data)); err != nil {
		d.setToast("写入导出文件失败：" + err.Error())
		return false
	}
	d.setToast("已导出脱敏集合：" + root.name + "（受保护字段已替换为占位符）")
	d.invalidate()
	return true
}
