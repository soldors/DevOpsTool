package main

// V710 · 非 SQL 关窗恢复与并发收尾（R10 采纳：DevTools ssh_terminal
// Shutdown/shutdownTabsConcurrently——并发停机、按页聚合错误）。

import (
	"fmt"
	"sync"
	"time"
)

// sshShutdownAll 并发收尾全部 SSH 会话（窗口关闭路径的可测试处理器）。
// 每会话：取消本地工作（传输/浏览句柄）+ live 断开（幂等）。
// 返回聚合错误（含超时未完成的会话下标说明），不阻塞超过 timeout。
func sshShutdownAll(d *nativeWindow, timeout time.Duration) error {
	sessions := d.app.ssh.sessions
	if len(sessions) == 0 {
		return nil
	}
	errs := make([]error, len(sessions))
	var wg sync.WaitGroup
	for i, sess := range sessions {
		i, sess := i, sess
		wg.Add(1)
		go func() {
			defer wg.Done()
			done := make(chan struct{})
			go func() {
				defer close(done)
				d.cancelSSHWork(sess)
				if d.sshLive != nil {
					d.sshLive.disconnect(sess.id)
				}
			}()
			select {
			case <-done:
			case <-time.After(timeout):
				errs[i] = errShutdownTimeout(i)
			}
		}()
	}
	wg.Wait()
	return firstShutdownError(errs)
}

type shutdownTimeoutErr struct{ index int }

func (e *shutdownTimeoutErr) Error() string {
	return fmt.Sprintf("会话退出超时（索引 %d）", e.index)
}

func errShutdownTimeout(i int) error { return &shutdownTimeoutErr{index: i} }

func firstShutdownError(errs []error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
