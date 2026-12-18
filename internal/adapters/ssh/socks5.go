package ssh

// socks5.go · 纯 Go 的 RFC 1928 SOCKS5 服务端（无认证、CONNECT）。
//
// 仅支持 no-auth 协商与 CONNECT；IPv4、域名、IPv6 目标均通过目标 SSH
// 客户端的 Dial("tcp", target) 转发。每个入站连接独立完成握手后交给
// 隧道双向复制循环。

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"time"

	"opstool/internal/core"
)

func socks5Reply(w io.Writer, rep byte) {
	_, _ = w.Write([]byte{0x05, rep, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
}

// acceptSOCKS5 在已接受的本地连接上完成 SOCKS5 握手，并返回已连接到目标
// 的远程连接（由目标 SSH 客户端 Dial 建立）。
func acceptSOCKS5(ctx context.Context, local net.Conn, client *Conn) (net.Conn, error) {
	_ = local.SetDeadline(time.Now().Add(20 * time.Second))
	defer local.SetDeadline(time.Time{})

	head := make([]byte, 2)
	if _, err := io.ReadFull(local, head); err != nil {
		return nil, err
	}
	if head[0] != 0x05 {
		return nil, core.NewError(core.ErrInvalid, "socks5", "不支持的 SOCKS 版本", nil)
	}
	methods := make([]byte, int(head[1]))
	if _, err := io.ReadFull(local, methods); err != nil {
		return nil, err
	}
	noAuth := false
	for _, m := range methods {
		if m == 0x00 {
			noAuth = true
		}
	}
	if !noAuth {
		_, _ = local.Write([]byte{0x05, 0xff})
		return nil, core.NewError(core.ErrAuth, "socks5", "仅支持无认证 SOCKS5 代理", nil)
	}
	if _, err := local.Write([]byte{0x05, 0x00}); err != nil {
		return nil, err
	}

	req := make([]byte, 4)
	if _, err := io.ReadFull(local, req); err != nil {
		return nil, err
	}
	if req[0] != 0x05 {
		return nil, core.NewError(core.ErrInvalid, "socks5", "SOCKS5 请求版本错误", nil)
	}
	if req[1] != 0x01 {
		socks5Reply(local, 0x07) // command not supported
		return nil, core.NewError(core.ErrInvalid, "socks5", "仅支持 CONNECT 命令", nil)
	}
	var host string
	switch req[3] {
	case 0x01:
		b := make([]byte, 4)
		if _, err := io.ReadFull(local, b); err != nil {
			return nil, err
		}
		host = net.IP(b).String()
	case 0x03:
		lb := make([]byte, 1)
		if _, err := io.ReadFull(local, lb); err != nil {
			return nil, err
		}
		if lb[0] == 0 {
			socks5Reply(local, 0x08)
			return nil, core.NewError(core.ErrInvalid, "socks5", "目标域名为空", nil)
		}
		b := make([]byte, int(lb[0]))
		if _, err := io.ReadFull(local, b); err != nil {
			return nil, err
		}
		host = string(b)
	case 0x04:
		b := make([]byte, 16)
		if _, err := io.ReadFull(local, b); err != nil {
			return nil, err
		}
		host = net.IP(b).String()
	default:
		socks5Reply(local, 0x08) // address type not supported
		return nil, core.NewError(core.ErrInvalid, "socks5", "不支持的 SOCKS5 地址类型", nil)
	}
	pb := make([]byte, 2)
	if _, err := io.ReadFull(local, pb); err != nil {
		return nil, err
	}
	port := int(binary.BigEndian.Uint16(pb))
	if port < 1 || port > 65535 || host == "" {
		socks5Reply(local, 0x08)
		return nil, core.NewError(core.ErrInvalid, "socks5", "无效的目标地址", nil)
	}
	target := net.JoinHostPort(host, strconv.Itoa(port))
	type result struct {
		conn net.Conn
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		c, err := client.Dial("tcp", target)
		ch <- result{c, err}
	}()
	var remote net.Conn
	select {
	case <-ctx.Done():
		return nil, core.NewError(core.ErrCanceled, "socks5", "操作已取消", ctx.Err())
	case r := <-ch:
		if r.err != nil {
			socks5Reply(local, 0x05) // connection refused
			return nil, r.err
		}
		remote = r.conn
	}
	if _, err := local.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
		remote.Close()
		return nil, err
	}
	return remote, nil
}
