// Package apicfg 实现 API 请求集合、环境与变量的持久化模型（G15）。
//
// 契约：
//   - 请求归属集合；环境提供变量集；请求 URL/头/正文可引用 {{变量}}。
//   - 发送时冻结目标与环境：FreezeRequest 一次性解析全部变量并返回
//     不可变快照；未知变量返回 ErrInvalid 且只报变量名不报值。
//   - Secret 标记的变量值不进入错误文案；凭据本体走凭据引用。
package apicfg

import (
	"regexp"
	"strings"
	"time"

	"opstool/internal/core"
)

// RequestMethod 是允许的 HTTP 方法。
type RequestMethod string

const (
	MethodGet     RequestMethod = "GET"
	MethodPost    RequestMethod = "POST"
	MethodPut     RequestMethod = "PUT"
	MethodPatch   RequestMethod = "PATCH"
	MethodDelete  RequestMethod = "DELETE"
	MethodHead    RequestMethod = "HEAD"
	MethodOptions RequestMethod = "OPTIONS"
)

// AuthStyle 描述认证方式；凭据本体由凭据引用解析（G03/G16）。
type AuthStyle string

const (
	AuthNone   AuthStyle = "none"
	AuthBearer AuthStyle = "bearer"
	AuthBasic  AuthStyle = "basic"
	AuthAPIKey AuthStyle = "apikey"
)

// Header 是一个请求头；Secret=true 表示值来自凭据引用，展示时打码。
type Header struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Secret   bool   `json:"secret,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Request 是一条 API 请求配置。
type Flow struct {
	Extract string `json:"extract,omitempty"`
	Bearer  string `json:"bearerVariable,omitempty"`
}
type Request struct {
	Flow Flow `json:"flow,omitempty"`

	ID                string             `json:"id"`
	CollectionID      string             `json:"collectionId"`
	Name              string             `json:"name"`
	Method            RequestMethod      `json:"method"`
	URL               string             `json:"url"`                 // 可含 {{变量}}
	Headers           []Header           `json:"headers"`             // 可含 {{变量}}
	Body              string             `json:"body"`                // 可含 {{变量}}
	BodyType          string             `json:"bodyType,omitempty"`  // none/json/xml/raw/urlencoded/multipart；空=json（旧值）
	Asserts           []string           `json:"asserts,omitempty"`   // 每项 "kind|key|op|value"
	TimeoutSec        int                `json:"timeoutSec"`          // 0 = 默认 30
	SSHHostID         string             `json:"sshHostId,omitempty"` // 可选：经此 SSH 主机的代理访问目标
	InsecureTLS       bool               `json:"insecureTls,omitempty"`
	ProxyURL          string             `json:"proxyUrl,omitempty"` // 可含 {{变量}}；http/https/socks5/socks5h
	NoFollowRedirects bool               `json:"noFollowRedirects,omitempty"`
	ClientCertPath    string             `json:"clientCertPath,omitempty"`
	ClientKeyPath     string             `json:"clientKeyPath,omitempty"`
	ClientKeyPassRef  core.CredentialRef `json:"clientKeyPassRef,omitempty"`
	CredentialRef     core.CredentialRef `json:"credentialRef,omitempty"`
	AuthStyle         AuthStyle          `json:"authStyle,omitempty"`
	CreatedAt         time.Time          `json:"createdAt"`
	UpdatedAt         time.Time          `json:"updatedAt"`
}

// Collection 是请求分组。
type Collection struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ParentID 为空表示顶层集合；非空表示某集合/文件夹下的子文件夹（阶段二·2）。
	ParentID  string    `json:"parentId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Variable 是环境变量（G23 语义）：
//   - Secret=false：明文变量，Value 必填，CredentialRef 必须为空。
//   - Secret=true：受保护变量，值存放在受保护凭据存储中，
//     CredentialRef 必填；Value 不落盘（旧 v1 文件中的明文经
//     MigrateLegacySecrets 迁移后清空），读取时不回填。
type Variable struct {
	Key           string             `json:"key"`
	Value         string             `json:"value,omitempty"`
	Secret        bool               `json:"secret,omitempty"`
	CredentialRef core.CredentialRef `json:"credentialRef,omitempty"`
	// PendingValue 标记"明文值待补"（工作区导入 G85）：值为空且待补，
	// 常规读取不受影响；补齐值后该标记应清除。旧文件无此字段（false）。
	PendingValue bool `json:"pendingValue,omitempty"`
}

// SecretRef 描述一个待解析的受保护变量引用。
type SecretRef struct {
	EnvID         string             `json:"envId"`
	Key           string             `json:"key"`
	CredentialRef core.CredentialRef `json:"credentialRef"`
}

// SecretVariableRefs 返回环境中全部受保护变量的引用（供凭据解析）。
func SecretVariableRefs(env *Environment) []SecretRef {
	if env == nil {
		return nil
	}
	out := make([]SecretRef, 0, len(env.Variables))
	for _, v := range env.Variables {
		if v.Secret && v.CredentialRef != "" {
			out = append(out, SecretRef{EnvID: env.ID, Key: v.Key, CredentialRef: v.CredentialRef})
		}
	}
	return out
}

// Environment 是一组环境变量。
type Environment struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Variables []Variable `json:"variables"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// varPattern 匹配 {{key}} 变量引用。
var varPattern = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// MissingVars 列出文本中未在环境中定义的变量名。
func MissingVars(text string, env *Environment) []string {
	var missing []string
	for _, m := range varPattern.FindAllStringSubmatch(text, -1) {
		key := m[1]
		if env != nil && env.Has(key) {
			continue
		}
		found := false
		for _, existing := range missing {
			if existing == key {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, key)
		}
	}
	return missing
}

// Has 报告环境是否定义了指定变量。
func (e *Environment) Has(key string) bool {
	if e == nil {
		return false
	}
	for _, v := range e.Variables {
		if v.Key == key {
			return true
		}
	}
	return false
}

// Value 返回变量值。
func (e *Environment) Value(key string) (string, bool) {
	if e == nil {
		return "", false
	}
	for _, v := range e.Variables {
		if v.Key == key {
			return v.Value, true
		}
	}
	return "", false
}

// ResolveVars 用环境变量替换 {{key}}；未知变量返回分类错误（只含变量名）。
func ResolveVars(text string, env *Environment) (string, error) {
	var missing []string
	result := varPattern.ReplaceAllStringFunc(text, func(match string) string {
		m := varPattern.FindStringSubmatch(match)
		key := m[1]
		if val, ok := env.Value(key); ok {
			return val
		}
		missing = append(missing, key)
		return match
	})
	if len(missing) > 0 {
		return "", core.NewError(core.ErrInvalid, "apicfg.vars",
			"未知变量: {{ "+strings.Join(missing, " }}, {{ ")+" }}", nil)
	}
	return result, nil
}
