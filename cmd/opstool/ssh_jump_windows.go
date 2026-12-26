package main

// ssh_jump_windows.go · 桌面侧跳板机链解析与拨号选项组装。
//
// 主机清单的 JumpHostID 形成链；这里按连接→库→Schema 无关的 SSH 主机模型
// 解析，环路/超过 5 跳在拨号前就返回明确错误。每跳凭据在内存解析，不落盘。

import (
	"context"
	"github.com/twgh/xcgui/wapi"
	"strings"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

func (b *sshLive) hostSecrets(ctx context.Context, h sshHost) (core.Secrets, error) {
	if h.authKind == sshAuthAgent {
		return core.Secrets{"username": h.user, "authMode": "agent"}, nil
	}
	if b.creds == nil {
		return nil, core.NewError(core.ErrAuth, "ssh", "凭据服务未就绪", nil)
	}
	secrets, err := b.creds.Resolve(ctx, core.CredentialRef(h.credRef))
	if err != nil {
		return nil, err
	}
	if secrets == nil {
		return nil, core.NewError(core.ErrAuth, "ssh", "未找到凭据", nil)
	}
	if strings.TrimSpace(secrets["username"]) == "" {
		secrets["username"] = h.user
	}
	return secrets, nil
}

// hostDialOptions 解析 host 的跳板链并返回 adapter 拨号选项。
func (b *sshLive) hostDialOptions(ctx context.Context, host sshHost) (ssh.DialOptions, error) {
	hosts := b.hostList()
	lookup := func(id string) (sshHost, bool) {
		for _, h := range hosts {
			if h.id == id {
				return h, true
			}
		}
		return sshHost{}, false
	}
	seen := map[string]bool{host.id: true}
	var chain []sshHost
	id := strings.TrimSpace(host.JumpHostID)
	for depth := 0; id != ""; depth++ {
		if depth >= ssh.MaxJumpHops {
			return ssh.DialOptions{}, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机链超过最大 5 跳限制", nil)
		}
		if seen[id] {
			return ssh.DialOptions{}, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机链存在环路："+id, nil)
		}
		seen[id] = true
		h, ok := lookup(id)
		if !ok {
			return ssh.DialOptions{}, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机不存在或已删除："+id, nil)
		}
		chain = append(chain, h)
		id = strings.TrimSpace(h.JumpHostID)
	}
	// 从最外层（链尾）开始拨号。
	opts := ssh.DialOptions{LegacyCrypto: host.LegacyCrypto, ForwardAgent: host.ForwardAgent, Challenge: b.challengeFor(host)}
	for i := len(chain) - 1; i >= 0; i-- {
		h := chain[i]
		secrets, err := b.hostSecrets(ctx, h)
		if err != nil {
			return ssh.DialOptions{}, err
		}
		port := atoiPos(strings.TrimSpace(h.port))
		if port <= 0 {
			port = 22
		}
		opts.JumpHosts = append(opts.JumpHosts, ssh.JumpHost{
			ID: h.id, Name: h.name, Host: h.host, Port: port, User: h.user,
			JumpHostID: h.JumpHostID, LegacyCrypto: h.LegacyCrypto, Secrets: secrets,
		})
	}
	return opts, nil
}

// 每个问题独立确认；只在 UI 线程创建/销毁输入框。取消不会返回部分应答。
func (b *sshLive) challengeFor(h sshHost) ssh.ChallengeHandler {
	return func(ctx context.Context, user, instruction string, qs []string, echo []bool) ([]string, error) {
		if len(qs) > 10 || len(qs) != len(echo) {
			return nil, context.Canceled
		}
		out := make([]string, 0, len(qs))
		for i, q := range qs {
			type result struct {
				value string
				ok    bool
			}
			ch := make(chan result, 1)
			b.d.postToUI(func() {
				d := b.d
				if ctx.Err() != nil || d.hwnd == 0 || d.modal.open || d.confirm.open || d.settingsDlg.open {
					ch <- result{}
					return
				}
				d.showModal(modalInput, "SSH 交互认证 · "+firstNonEmptyString(ssh.ChallengePeer(ctx), h.host), q, "", "", false, instruction, "", "提交", func(v string, _ bool) { ch <- result{v, true} })
				if !d.modal.open || d.modal.edit == 0 {
					ch <- result{}
					return
				}
				if !echo[i] {
					wapi.SendMessageW(d.modal.edit, 0x00CC, editPasswordMaskChar, 0)
				}
				d.modal.challengeCancel = func() { ch <- result{} }
				hwnd := d.modal.hwnd
				d.modal.challengeStop = context.AfterFunc(ctx, func() {
					d.postToUI(func() {
						if d.modal.hwnd == hwnd && d.modal.challengeCancel != nil {
							d.closeModal()
						}
					})
				})
			})
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case r := <-ch:
				if !r.ok {
					return nil, context.Canceled
				}
				out = append(out, r.value)
			}
		}
		return out, nil
	}
}
