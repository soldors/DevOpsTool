package main

import "testing"

func TestAPIBatchSuccess(t *testing.T) {
	tests := []struct {
		name string
		resp *apiResponse
		want bool
	}{
		{
			name: "nil response",
			resp: nil,
			want: false,
		},
		{
			name: "error with 200",
			resp: &apiResponse{code: 200, err: "connection refused"},
			want: false,
		},
		{
			name: "error with passed assertions",
			resp: &apiResponse{
				code:          200,
				err:           "timeout",
				assertResults: []apiAssertResult{{Pass: true}},
			},
			want: false,
		},
		{
			name: "code below 200",
			resp: &apiResponse{code: 199},
			want: false,
		},
		{
			name: "code zero",
			resp: &apiResponse{code: 0},
			want: false,
		},
		{
			name: "code negative",
			resp: &apiResponse{code: -1},
			want: false,
		},
		{
			name: "code 200 without assertions",
			resp: &apiResponse{code: 200},
			want: true,
		},
		{
			name: "code 200 with empty assertions",
			resp: &apiResponse{code: 200, assertResults: []apiAssertResult{}},
			want: true,
		},
		{
			name: "code 200 with all assertions passing",
			resp: &apiResponse{
				code:          200,
				assertResults: []apiAssertResult{{Pass: true}, {Pass: true}},
			},
			want: true,
		},
		{
			name: "code 200 with one assertion failing",
			resp: &apiResponse{
				code:          200,
				assertResults: []apiAssertResult{{Pass: true}, {Pass: false}},
			},
			want: false,
		},
		{
			name: "code 200 with mixed assertions",
			resp: &apiResponse{
				code:          200,
				assertResults: []apiAssertResult{{Pass: true}, {Pass: false}, {Pass: true}},
			},
			want: false,
		},
		{
			name: "code 200 with only failing assertion",
			resp: &apiResponse{
				code:          200,
				assertResults: []apiAssertResult{{Pass: false}},
			},
			want: false,
		},
		{
			name: "code 301 without assertions",
			resp: &apiResponse{code: 301},
			want: true,
		},
		{
			name: "code 399 without assertions",
			resp: &apiResponse{code: 399},
			want: true,
		},
		{
			name: "code 399 with all assertions passing",
			resp: &apiResponse{
				code:          399,
				assertResults: []apiAssertResult{{Pass: true}},
			},
			want: true,
		},
		{
			name: "code 399 with mixed assertions",
			resp: &apiResponse{
				code:          399,
				assertResults: []apiAssertResult{{Pass: false}, {Pass: true}},
			},
			want: false,
		},
		{
			name: "code 400 boundary",
			resp: &apiResponse{code: 400},
			want: false,
		},
		{
			name: "code 500",
			resp: &apiResponse{code: 500},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := apiBatchSuccess(tt.resp); got != tt.want {
				t.Fatalf("apiBatchSuccess(%+v) = %v, want %v", tt.resp, got, tt.want)
			}
		})
	}
}
