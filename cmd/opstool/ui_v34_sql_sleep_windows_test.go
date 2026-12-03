package main

import (
	"testing"
	"time"
)

func sleepV34(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

func v34waitRun(t *testing.T, d *nativeWindow, s *session) {
	t.Helper()
	for i := 0; i < 500; i++ {
		// 排空后台 mock 回投的待处理事件（测试无消息泵）。
		d.drainPending()
		switch s.status {
		case statusDone, statusFailed, statusCanceled, statusTimeout:
			return
		}
		sleepV34(10)
	}
	t.Fatalf("run did not finish, status=%v, runID=%q", s.status, s.runID)
}
