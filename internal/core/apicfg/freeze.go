package apicfg

import (
	"opstool/internal/core"
)

// FrozenRequest 是发送时冻结的目标与环境快照（G16 使用）。
// 字段全部为解析后的最终值；Secret 变量值已就位但禁止进入日志。
type FrozenRequest struct {
	RequestID       string             `json:"requestId"`
	CollectionID    string             `json:"collectionId"`
	Name            string             `json:"name"`
	Method          RequestMethod      `json:"method"`
	URL             string             `json:"url"`        // 已解析
	Headers         []Header           `json:"headers"`    // 已解析
	Body            string             `json:"body"`       // 已解析
	TimeoutSec      int                `json:"timeoutSec"` // 0 = 默认
	CredentialRef   core.CredentialRef `json:"credentialRef,omitempty"`
	AuthStyle       AuthStyle          `json:"authStyle,omitempty"`
	EnvironmentID   string             `json:"environmentId,omitempty"`
	EnvironmentName string             `json:"environmentName,omitempty"`
}

// FreezeRequest 冻结发送目标：解析 URL、头与正文中的全部变量。
// 环境可为 nil（无变量场景）；未知变量返回 ErrInvalid，只报键名。
func FreezeRequest(r Request, env *Environment) (FrozenRequest, error) {
	url, err := ResolveVars(r.URL, env)
	if err != nil {
		return FrozenRequest{}, err
	}
	frozen := FrozenRequest{
		RequestID:       r.ID,
		CollectionID:    r.CollectionID,
		Name:            r.Name,
		Method:          r.Method,
		URL:             url,
		TimeoutSec:      r.TimeoutSec,
		CredentialRef:   r.CredentialRef,
		AuthStyle:       r.AuthStyle,
		EnvironmentID:   envIDOf(env),
		EnvironmentName: envNameOf(env),
	}
	if env != nil {
		frozen.EnvironmentID = env.ID
		frozen.EnvironmentName = env.Name
	}
	for _, h := range r.Headers {
		value, err := ResolveVars(h.Value, env)
		if err != nil {
			return FrozenRequest{}, err
		}
		frozen.Headers = append(frozen.Headers, Header{Key: h.Key, Value: value, Secret: h.Secret})
	}
	body, err := ResolveVars(r.Body, env)
	if err != nil {
		return FrozenRequest{}, err
	}
	frozen.Body = body
	return frozen, nil
}

func envIDOf(env *Environment) string {
	if env == nil {
		return ""
	}
	return env.ID
}

func envNameOf(env *Environment) string {
	if env == nil {
		return ""
	}
	return env.Name
}
