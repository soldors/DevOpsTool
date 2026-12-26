package main

import (
	"context"
	"fmt"
	"opstool/internal/adapters/ssh"
	"time"
)

func (d *nativeWindow) pickSFTPTree(s *sshSession, dir string, names []string, upload bool) {
	id, gen := s.id, s.gen
	local, ok := pickSettingsFolderNative(d.fileDialogOwner(), "")
	if !ok || local == "" {
		return
	}
	s = d.sshSessionByID(id)
	if s == nil || s.gen != gen {
		return
	}
	if upload {
		d.runSFTPTree(s, dir, "", []string{local}, "上传")
	} else {
		d.runSFTPTree(s, dir, local, names, "下载")
	}
}

func (d *nativeWindow) runSFTPTree(s *sshSession, dir, dest string, names []string, op string) bool {
	host, ok := d.sftpLiveReady(s, op)
	if !ok || len(names) == 0 {
		return false
	}
	if s.sftpTrans != nil && s.sftpTrans.pending {
		d.setToast("已有传输进行中")
		return false
	}
	b, id, gen, h := d.sshLive, s.id, s.gen, *host
	parent := b.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	t := &sftpTransfer{pending: true, upload: op == "上传", batchCancel: cancel, batchStatus: op + " · 正在扫描…"}
	s.sftpTrans = t
	d.invalidate()
	current := func() *sshSession {
		cur := d.sshSessionByID(id)
		if cur == nil || cur.gen != gen || cur.sftpTrans != t {
			return nil
		}
		return cur
	}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer cancel()
		var last time.Time
		report := func(p ssh.TreeProgress) {
			if time.Since(last) < 100*time.Millisecond {
				return
			}
			last = time.Now()
			d.postToUI(func() {
				if current() != nil && t.pending {
					t.progress = p.Fraction
					t.batchStatus = fmt.Sprintf("%s (%d/%d)", op, p.Done+p.Skipped, p.Total)
					d.invalidate()
				}
			})
		}
		var p ssh.TreeProgress
		err := b.withSFTP(ctx, &h, func(ctx context.Context, sc *ssh.SFTPClient) error {
			if op != "删除" {
				var e error
				p, e = sc.TransferTree(ctx, dir, dest, names, op == "上传", report)
				return e
			}
			p.Total = len(names)
			for _, name := range names {
				if validSFTPEntryName(name) != nil {
					return fmt.Errorf("非法名称 %q", name)
				}
			}
			for _, name := range names {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				report(p)
				if e := sc.Remove(ctx, sftpJoinPath(dir, name), true); e != nil {
					return e
				}
				p.Done++
				p.Fraction = float64(p.Done) / float64(p.Total)
			}
			return nil
		})
		canceled := ctx.Err() != nil && err != nil
		d.postToUI(func() {
			cur := current()
			if cur == nil {
				return
			}
			t.pending = false
			t.canceling = false
			t.batchCancel = nil
			t.canceled = canceled
			t.progress = p.Fraction
			state := "完成"
			if canceled {
				state = "已取消"
			} else if err != nil {
				state = "停止"
				t.err = sshErrText(err)
				p.Failed = 1
			}
			t.batchStatus = fmt.Sprintf("%s%s · 成功 %d 跳过 %d 失败 %d", op, state, p.Done, p.Skipped, p.Failed)
			msg := t.batchStatus
			if t.err != "" {
				msg += " · " + t.err
			}
			if cur.sftpOpen && cur.status == sshConnected {
				cur.sftpGen++
				d.refreshSFTPDir(cur)
			}
			d.setToast(msg)
			d.invalidate()
		})
	}()
	return true
}
