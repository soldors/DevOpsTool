package apicfg

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

// FrozenRequest 是发送时冻结的目标与环境快照（G16 使用）。
// 字段全部为解析后的最终值；Secret 变量值已就位但禁止进入日志。
type FrozenRequest struct {
	RequestID         string             `json:"requestId"`
	CollectionID      string             `json:"collectionId"`
	Name              string             `json:"name"`
	Method            RequestMethod      `json:"method"`
	URL               string             `json:"url"`        // 已解析
	Headers           []Header           `json:"headers"`    // 已解析
	Body              string             `json:"body"`       // 已解析
	TimeoutSec        int                `json:"timeoutSec"` // 0 = 默认
	SSHHostID         string             `json:"sshHostId,omitempty"`
	InsecureTLS       bool               `json:"insecureTls,omitempty"`
	ProxyURL          string             `json:"proxyUrl,omitempty"` // 已解析
	NoFollowRedirects bool               `json:"noFollowRedirects,omitempty"`
	ClientCertPath    string             `json:"clientCertPath,omitempty"`
	ClientKeyPath     string             `json:"clientKeyPath,omitempty"`
	ClientKeyPassRef  core.CredentialRef `json:"clientKeyPassRef,omitempty"`
	CredentialRef     core.CredentialRef `json:"credentialRef,omitempty"`
	AuthStyle         AuthStyle          `json:"authStyle,omitempty"`
	EnvironmentID     string             `json:"environmentId,omitempty"`
	EnvironmentName   string             `json:"environmentName,omitempty"`
	FrozenAt          time.Time          `json:"frozenAt"` // 冻结时刻；发送后模板变化不影响本快照

	// SecretSources 记录受保护值被使用的位置（G54，只有名称与来源，无值）。
	SecretSources []SecretSource `json:"secretSources,omitempty"`

	// secretValues 是冻结时解析出的受保护值（不序列化；仅内存中供
	// 发送侧做日志/事件脱敏，禁止写回普通配置）。
	secretValues map[string]string
}

// SecretLocation 描述受保护值的使用位置。
type SecretLocation string

const (
	LocURLPath  SecretLocation = "url-path"
	LocURLQuery SecretLocation = "url-query"
	LocHeader   SecretLocation = "header"
	LocBody     SecretLocation = "body"
	LocAuth     SecretLocation = "auth"
	LocProxy    SecretLocation = "proxy"
)

// SecretSource 记录一个受保护值的使用位置（无值）。
type SecretSource struct {
	Key      string             `json:"key"`            // 变量键或凭据字段名
	Ref      core.CredentialRef `json:"ref,omitempty"`  // 来源凭据引用
	Location SecretLocation     `json:"location"`       // 使用位置
	Name     string             `json:"name,omitempty"` // 目标名（如头名）
}

// SecretValues 返回冻结时解析出的受保护值（发送侧脱敏用；不序列化）。
func (f FrozenRequest) SecretValues() map[string]string {
	return f.secretValues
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
	if err := ensureNoPendingReferenced(r, env); err != nil {
		return FrozenRequest{}, err
	}
	if env != nil {
		_, hostStart, hasScheme := strings.Cut(r.URL, "://")
		prefix := r.URL
		if hasScheme {
			tail := strings.IndexAny(hostStart, "/?#")
			if tail >= 0 {
				prefix = prefix[:len(prefix)-len(hostStart)+tail]
			}
		} else if tail := strings.IndexAny(prefix, "/?#"); tail >= 0 {
			prefix = prefix[:tail]
		}
		authorityVars := MissingVars(prefix, nil)
		for _, v := range env.Variables {
			if v.Secret && slices.Contains(authorityVars, v.Key) {
				return FrozenRequest{}, core.NewError(core.ErrInvalid, "apicfg.freeze", "请求协议和主机不能使用受保护变量", nil)
			}
		}
	}
	url, err := ResolveVars(r.URL, env)
	if err != nil {
		return FrozenRequest{}, err
	}
	proxyURL, err := ResolveVars(r.ProxyURL, env)
	if err != nil {
		return FrozenRequest{}, err
	}
	frozenAt := time.Now()
	sources, values := collectSecretSources(r, env)
	frozen := FrozenRequest{
		RequestID:         r.ID,
		CollectionID:      r.CollectionID,
		Name:              r.Name,
		Method:            r.Method,
		URL:               url,
		TimeoutSec:        r.TimeoutSec,
		SSHHostID:         r.SSHHostID,
		InsecureTLS:       r.InsecureTLS,
		ProxyURL:          proxyURL,
		NoFollowRedirects: r.NoFollowRedirects,
		ClientCertPath:    r.ClientCertPath,
		ClientKeyPath:     r.ClientKeyPath,
		ClientKeyPassRef:  r.ClientKeyPassRef,
		CredentialRef:     r.CredentialRef,
		AuthStyle:         r.AuthStyle,
		EnvironmentID:     envIDOf(env),
		EnvironmentName:   envNameOf(env),
		FrozenAt:          frozenAt,
		SecretSources:     sources,
		secretValues:      values,
	}
	if env != nil {
		frozen.EnvironmentID = env.ID
		frozen.EnvironmentName = env.Name
	}
	for _, h := range r.Headers {
		if h.Disabled {
			continue
		}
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

// ensureNoPendingReferenced 拒绝引用"明文值待补"变量的冻结（G88）：
// URL、请求头或正文引用任一待补变量时返回需补值错误，只列出待补
// 变量名；未被引用的待补变量不阻塞无关请求。受保护变量（凭据引用
// 解析）不受影响；旧配置无 PendingValue 标记，兼容不变。
func ensureNoPendingReferenced(r Request, env *Environment) error {
	if env == nil {
		return nil
	}
	pending := map[string]bool{}
	for _, v := range env.Variables {
		if v.PendingValue && !v.Secret && v.Value == "" {
			pending[v.Key] = true
		}
	}
	if len(pending) == 0 {
		return nil
	}
	var referenced []string
	seen := map[string]bool{}
	add := func(text string) {
		for _, key := range MissingVars(text, nil) { // 列出文本中全部 {{key}}
			if pending[key] && !seen[key] {
				seen[key] = true
				referenced = append(referenced, key)
			}
		}
	}
	add(r.URL)
	add(r.ProxyURL)
	for _, h := range r.Headers {
		if h.Disabled {
			continue
		}
		add(h.Value)
	}
	add(r.Body)
	if len(referenced) > 0 {
		return core.NewError(core.ErrInvalid, "apicfg.freeze",
			"以下变量值待补，请补齐后再发送: "+strings.Join(referenced, ", "), nil)
	}
	return nil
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

// collectSecretSources 扫描模板中每个受保护变量的使用位置，
// 返回来源清单（无值）与解析值映射（仅内存）。
func collectSecretSources(r Request, env *Environment) ([]SecretSource, map[string]string) {
	if env == nil {
		return nil, nil
	}
	var sources []SecretSource
	values := map[string]string{}
	for _, v := range env.Variables {
		if !v.Secret {
			continue
		}
		if v.Value == "" {
			continue // 未解析（FreezeRequest 已拒绝；SecretValues 路径已填值）
		}
		values[v.Key] = v.Value
		if slices.Contains(MissingVars(r.URL, nil), v.Key) {
			// 路径与查询可能同时使用同一变量：分别记录。
			qi := strings.Index(r.URL, "?")
			pathPart, queryPart := r.URL, ""
			if qi >= 0 {
				pathPart, queryPart = r.URL[:qi], r.URL[qi:]
			}
			if slices.Contains(MissingVars(pathPart, nil), v.Key) {
				sources = append(sources, SecretSource{Key: v.Key, Ref: v.CredentialRef, Location: LocURLPath})
			}
			if slices.Contains(MissingVars(queryPart, nil), v.Key) {
				sources = append(sources, SecretSource{Key: v.Key, Ref: v.CredentialRef, Location: LocURLQuery})
			}
		}
		for _, h := range r.Headers {
			if h.Disabled {
				continue
			}
			if slices.Contains(MissingVars(h.Value, nil), v.Key) {
				sources = append(sources, SecretSource{Key: v.Key, Ref: v.CredentialRef,
					Location: LocHeader, Name: h.Key})
			}
		}
		if slices.Contains(MissingVars(r.Body, nil), v.Key) {
			sources = append(sources, SecretSource{Key: v.Key, Ref: v.CredentialRef, Location: LocBody})
		}
		if slices.Contains(MissingVars(r.ProxyURL, nil), v.Key) {
			sources = append(sources, SecretSource{Key: v.Key, Ref: v.CredentialRef, Location: LocProxy})
		}
	}
	// 认证凭据来源（值来自 Send 的 secrets，位置固定为 auth）。
	if r.AuthStyle != "" && r.AuthStyle != AuthNone && r.CredentialRef != "" {
		for _, field := range RequiredFieldsForAuth(r.AuthStyle) {
			sources = append(sources, SecretSource{Key: field, Ref: r.CredentialRef, Location: LocAuth})
		}
	}
	return sources, values
}

// RequiredFieldsForAuth 返回认证风格所需字段（引用 credentials.RequiredFieldsFor 语义）。
func RequiredFieldsForAuth(style AuthStyle) []string {
	return credentials.RequiredFieldsFor(string(style))
}
