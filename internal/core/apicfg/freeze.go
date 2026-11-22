package apicfg

import (
	"fmt"
	"strings"
	"time"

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
	FrozenAt        time.Time          `json:"frozenAt"` // 冻结时刻；发送后模板变化不影响本快照
}

// FreezeRequest 冻结发送目标：解析 URL、头与正文中的全部变量。
// 环境可为 nil（无变量场景）；未知变量返回 ErrInvalid，只报键名。
// 环境含受保护变量（Secret）时必须改用 FreezeRequestSecrets（G24 冻结契约）。
func FreezeRequest(r Request, env *Environment) (FrozenRequest, error) {
	if err := ensureNoUnresolvedSecrets(env); err != nil {
		return FrozenRequest{}, err
	}
	return freeze(r, env)
}

// FreezeRequestSecrets 在冻结时以 values（变量键 → 已解析值）替换受保护变量。
// values 来自调用方经凭据服务解析的结果；错误只报变量名，不回显值。
func FreezeRequestSecrets(r Request, env *Environment, values map[string]string) (FrozenRequest, error) {
	effective, err := applySecretValues(env, values)
	if err != nil {
		return FrozenRequest{}, err
	}
	return freeze(r, effective)
}

// applySecretValues 复制环境并把 Secret 变量的值替换为调用方解析结果。
func applySecretValues(env *Environment, values map[string]string) (*Environment, error) {
	if env == nil {
		return nil, nil
	}
	out := &Environment{ID: env.ID, Name: env.Name, Variables: make([]Variable, len(env.Variables))}
	copy(out.Variables, env.Variables)
	for i := range out.Variables {
		if !out.Variables[i].Secret {
			continue
		}
		key := out.Variables[i].Key
		value, ok := values[key]
		if !ok {
			return nil, core.NewError(core.ErrInvalid, "apicfg.freeze",
				fmt.Sprintf("受保护变量 %q 缺少凭据解析结果", key), nil)
		}
		out.Variables[i].Value = value
	}
	return out, nil
}

// ensureNoUnresolvedSecrets 报告环境中值缺失的受保护变量。
func ensureNoUnresolvedSecrets(env *Environment) error {
	if env == nil {
		return nil
	}
	var names []string
	for _, v := range env.Variables {
		if v.Secret && v.Value == "" {
			names = append(names, v.Key)
		}
	}
	if len(names) > 0 {
		return core.NewError(core.ErrInvalid, "apicfg.freeze",
			fmt.Sprintf("环境包含受保护变量 %q，需经凭据解析后冻结", strings.Join(names, ", ")), nil)
	}
	return nil
}

func freeze(r Request, env *Environment) (FrozenRequest, error) {
	url, err := ResolveVars(r.URL, env)
	if err != nil {
		return FrozenRequest{}, err
	}
	frozenAt := time.Now()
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
		FrozenAt:        frozenAt,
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
