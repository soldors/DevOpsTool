package main

import (
	"fmt"
	"testing"
	"time"
)

func TestHomeRecentRows(t *testing.T) {
	base := time.Date(2025, time.March, 1, 12, 0, 0, 0, time.UTC)
	at := func(step int) time.Time {
		return base.Add(-time.Duration(step) * time.Minute)
	}

	duplicateNames := []homeItem{
		{name: "同名", id: "sql-a", kind: moduleSQL, at: at(0)},
		{name: "同名", id: "api-a", kind: moduleAPI, at: at(1)},
		{name: "同名", id: "ssh-a", kind: moduleSSH, at: at(2)},
		{name: "同名", id: "trace-a", kind: moduleTrace, at: at(3)},
		{name: "同名", id: "sql-b", kind: moduleSQL, at: at(4)},
		{name: "同名", id: "api-b", kind: moduleAPI, at: at(5)},
		{name: "同名", id: "ssh-b", kind: moduleSSH, at: at(6)},
		{name: "同名", id: "trace-b", kind: moduleTrace, at: at(7)},
		{name: "唯一名称", id: "api-c", kind: moduleAPI, at: at(8)},
	}

	stress := make([]homeItem, 0, 34*4)
	for _, group := range []struct {
		prefix string
		kind   module
	}{
		{prefix: "sql", kind: moduleSQL},
		{prefix: "api", kind: moduleAPI},
		{prefix: "ssh", kind: moduleSSH},
		{prefix: "trace", kind: moduleTrace},
	} {
		for i := 0; i < 34; i++ {
			stress = append(stress, homeItem{
				name: fmt.Sprintf("%s 名称 %02d", group.prefix, i),
				id:   fmt.Sprintf("%s-%02d", group.prefix, i),
				kind: group.kind,
				at:   at(len(stress)),
			})
		}
	}

	ids := func(prefix string, count int) []string {
		out := make([]string, count)
		for i := range out {
			out[i] = fmt.Sprintf("%s-%02d", prefix, i)
		}
		return out
	}

	empty := []homeItem{}
	onlySQL := []homeItem{{name: "SQL", id: "sql-only", kind: moduleSQL, at: at(0)}}
	onlyAPI := []homeItem{{name: "API", id: "api-only", kind: moduleAPI, at: at(0)}}
	onlySSH := []homeItem{{name: "SSH", id: "ssh-only", kind: moduleSSH, at: at(0)}}
	onlyTrace := []homeItem{{name: "追踪", id: "trace-only", kind: moduleTrace, at: at(0)}}

	tests := []struct {
		name    string
		input   []homeItem
		filter  int
		wantIDs []string
	}{
		{
			name:    "全部筛选保留原顺序并保留重复名称",
			input:   duplicateNames,
			filter:  0,
			wantIDs: []string{"sql-a", "api-a", "ssh-a", "trace-a", "sql-b", "api-b", "ssh-b", "trace-b", "api-c"},
		},
		{
			name:    "SQL筛选保留重复名称和原顺序",
			input:   duplicateNames,
			filter:  1,
			wantIDs: []string{"sql-a", "sql-b"},
		},
		{
			name:    "API筛选保留重复名称和原顺序",
			input:   duplicateNames,
			filter:  2,
			wantIDs: []string{"api-a", "api-b", "api-c"},
		},
		{
			name:    "SSH筛选保留重复名称和原顺序",
			input:   duplicateNames,
			filter:  3,
			wantIDs: []string{"ssh-a", "ssh-b"},
		},
		{
			name:    "追踪筛选保留重复名称和原顺序",
			input:   duplicateNames,
			filter:  4,
			wantIDs: []string{"trace-a", "trace-b"},
		},
		{
			name:    "全部先筛选后限30条",
			input:   stress,
			filter:  0,
			wantIDs: ids("sql", 30),
		},
		{
			name:    "SQL筛选后限30条",
			input:   stress,
			filter:  1,
			wantIDs: ids("sql", 30),
		},
		{
			name:    "前30条SQL之后的API仍可找到并限30条",
			input:   stress,
			filter:  2,
			wantIDs: ids("api", 30),
		},
		{
			name:    "SSH筛选后限30条",
			input:   stress,
			filter:  3,
			wantIDs: ids("ssh", 30),
		},
		{
			name:    "追踪筛选后限30条",
			input:   stress,
			filter:  4,
			wantIDs: ids("trace", 30),
		},
		{
			name:   "空输入全部返回空",
			input:  empty,
			filter: 0,
		},
		{
			name:   "空输入SQL返回空",
			input:  empty,
			filter: 1,
		},
		{
			name:   "空输入API返回空",
			input:  empty,
			filter: 2,
		},
		{
			name:   "空输入SSH返回空",
			input:  empty,
			filter: 3,
		},
		{
			name:   "空输入追踪返回空",
			input:  empty,
			filter: 4,
		},
		{
			name:   "无SQL匹配返回空",
			input:  onlyAPI,
			filter: 1,
		},
		{
			name:   "无API匹配返回空",
			input:  onlyTrace,
			filter: 2,
		},
		{
			name:   "无SSH匹配返回空",
			input:  onlySQL,
			filter: 3,
		},
		{
			name:   "无追踪匹配返回空",
			input:  onlySSH,
			filter: 4,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			input := append([]homeItem(nil), tc.input...)
			byID := make(map[string]homeItem, len(input))
			for _, item := range input {
				if _, exists := byID[item.id]; exists {
					t.Fatalf("测试输入包含重复 id %q", item.id)
				}
				byID[item.id] = item
			}

			got := homeRecentRows(input, tc.filter)
			if len(got) != len(tc.wantIDs) {
				t.Fatalf("homeRecentRows(filter=%d) 返回 %d 条 %+v，期望 %d 条 id=%v", tc.filter, len(got), got, len(tc.wantIDs), tc.wantIDs)
			}
			for i, wantID := range tc.wantIDs {
				if got[i].id != wantID {
					t.Errorf("homeRecentRows(filter=%d)[%d].id = %q，期望 %q", tc.filter, i, got[i].id, wantID)
					continue
				}
				want, ok := byID[wantID]
				if !ok {
					t.Fatalf("期望 id %q 不在测试输入中", wantID)
				}
				if got[i].name != want.name || got[i].kind != want.kind || !got[i].at.Equal(want.at) {
					t.Errorf("homeRecentRows(filter=%d)[%d] = {name:%q id:%q kind:%v at:%v}，期望 {name:%q id:%q kind:%v at:%v}",
						tc.filter, i, got[i].name, got[i].id, got[i].kind, got[i].at,
						want.name, want.id, want.kind, want.at)
				}
			}
		})
	}
}
