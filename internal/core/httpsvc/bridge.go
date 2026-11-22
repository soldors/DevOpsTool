package httpsvc

// G57 · 认证发送的稳定桥接契约。
//
// 桌面（DeepSeek）只需三步：
//  1. 分配本地任务标识 localTag（UI 侧自增/UUID），建立 context；
//  2. 调用 SendProtected：桥接内部完成 凭据解析 → 字段校验 → 提交；
//  3. 用返回的 RequestID 归属事件与响应；取消用 ctx 或 Cancel(RequestID)。
//
// 兼容性：现有 Send(ctx, frozen, secrets, limit) 签名保持不变；
// Bridge 是其组合封装，不改变事件与取消语义。

import (
	"context"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/credentials"
)

// Bridge 是受保护发送的稳定桥接。
type Bridge struct {
	svc   *Service
	creds core.CredentialResolver
}

// NewBridge 组合发送服务与凭据解析器。
func NewBridge(svc *Service, creds core.CredentialResolver) *Bridge {
	return &Bridge{svc: svc, creds: creds}
}

// SendProtected 解析凭据引用并提交请求。步骤（G57 冻结）：
//  1. Resolve(ref)：引用缺失 → ErrNotFound（零出站）；
//  2. 字段校验：按 frozen.AuthStyle 校验已解析字段（缺失 → ErrInvalid，零出站）；
//  3. s.Send：TLS/重定向/预览策略照常生效；
//  4. 返回 RequestID（唯一任务 ID）与 Response（状态/头/预览/字节/截断/耗时）。
//
// 早期取消：ctx 取消或 Cancel(RequestID) 在返回前生效；
// 重复关闭：Close 幂等，关闭后的 Send 返回 ErrState。
func (b *Bridge) SendProtected(ctx context.Context, localTag string,
	frozen apicfg.FrozenRequest, ref core.CredentialRef, limit int) (core.RequestID, *Response, error) {

	if err := ctx.Err(); err != nil {
		return "", nil, core.NewError(core.ErrCanceled, "bridge.send", "任务在提交前已取消", err)
	}
	secrets, err := b.creds.Resolve(ctx, ref)
	if err != nil {
		return "", nil, err // 分类错误（not-found/permission/canceled），零出站
	}
	// 字段校验（Resolve 已产出值；缺失或为空 → ErrInvalid，零出站）。
	var missing []string
	for _, field := range credentials.RequiredFieldsFor(string(frozen.AuthStyle)) {
		if strings.TrimSpace(secrets[field]) == "" {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 && frozen.AuthStyle != "" && frozen.AuthStyle != apicfg.AuthNone {
		return "", nil, core.NewError(core.ErrInvalid, "bridge.send",
			"凭据缺少字段: "+strings.Join(missing, ", "), nil)
	}
	return b.svc.Send(ctx, frozen, secrets, limit)
}
