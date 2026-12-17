package main

import (
	"strings"
	"testing"
	"time"
)

func TestAPIResponseDeltaWindows(t *testing.T) {
	const key = "req-1@env-1"
	base := apiResponseSummary{
		RequestKey: key,
		Status:     "200",
		Code:       200,
		Size:       1024,
		Elapsed:    1000 * time.Millisecond,
		Headers:    4,
	}

	withDelta := func(elapsed time.Duration, size, headers int) apiResponseSummary {
		s := base
		s.Elapsed = elapsed
		s.Size = size
		s.Headers = headers
		return s
	}

	cases := []struct {
		name          string
		a, b          apiResponseSummary
		want          []string
		notComparable bool
	}{
		{
			name: "耗时减少",
			a:    base,
			b:    withDelta(675*time.Millisecond, base.Size, base.Headers),
			want: []string{"耗时 -325 ms"},
		},
		{
			name: "大小增加",
			a:    base,
			b:    withDelta(base.Elapsed, base.Size+128, base.Headers),
			want: []string{"大小 +128 B"},
		},
		{
			name: "响应头数量增加",
			a:    base,
			b:    withDelta(base.Elapsed, base.Size, base.Headers+2),
			want: []string{"响应头数量 +2"},
		},
		{
			name: "耗时增加反向符号",
			a:    withDelta(675*time.Millisecond, base.Size, base.Headers),
			b:    base,
			want: []string{"耗时 +325 ms"},
		},
		{
			name: "大小减少反向符号",
			a:    withDelta(base.Elapsed, base.Size+128, base.Headers),
			b:    base,
			want: []string{"大小 -128 B"},
		},
		{
			name: "响应头数量减少反向符号",
			a:    withDelta(base.Elapsed, base.Size, base.Headers+2),
			b:    base,
			want: []string{"响应头数量 -2"},
		},
		{
			name: "不同 RequestKey 不可比较",
			a:    base,
			b: apiResponseSummary{
				RequestKey: "req-2@env-1",
				Status:     base.Status,
				Code:       base.Code,
				Size:       base.Size,
				Elapsed:    base.Elapsed,
				Headers:    base.Headers,
			},
			want:          []string{"不可比较", "不同请求"},
			notComparable: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diff := apiCompareResponses(tc.a, tc.b)
			if tc.notComparable {
				if diff.Comparable {
					t.Fatalf("diff=%+v, want not comparable", diff)
				}
			} else if !diff.Comparable {
				t.Fatalf("diff=%+v, want comparable", diff)
			}
			line := apiCompareLine(diff)
			for _, want := range tc.want {
				if !strings.Contains(line, want) {
					t.Fatalf("apiCompareLine=%q, want contains %q", line, want)
				}
			}
		})
	}
}
