package main

// D59 · 环境变量管理：公开变量预览、受保护变量遮蔽、缺失与旧数据迁移状态。
//
// 基线 apicfg 已实现 v1→v2 迁移（PendingLegacySecrets / MigrateLegacySecrets）、
// 受保护变量引用（SecretVariableRefs）与冻结替换（FreezeRequestSecrets）。桌面侧：
//   - 展示环境变量：公开变量可预览；受保护变量显示为“••••（受保护引用）”不读回明文。
//   - 缺失状态：resolveAPIVars 已给出缺失变量名，这里汇总到 envMissing。
//   - 迁移状态：envMigrationPending 记录待迁移条数；migrateEnvSecrets 通过凭据适配器
//     执行，失败可重试且不清空既有数据。
//
// 测试：go test ./cmd/opstool/ -run 'TestD59'

import (
	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

// envVarView 是一个环境变量的展示视图。
type envVarView struct {
	key     string
	shown   string // 预览值（受保护变量为遮蔽标记）
	secret  bool
	missing bool
	hasRef  bool
}

// buildEnvVarViews 生成环境变量展示视图（公开可预览、受保护遮蔽、缺失标记）。
func buildEnvVarViews(env *apiEnvironment, missing []string) []envVarView {
	if env == nil {
		return nil
	}
	miss := map[string]bool{}
	for _, m := range missing {
		miss[m] = true
	}
	out := make([]envVarView, 0, len(env.vars))
	for _, v := range env.vars {
		view := envVarView{key: v.key, secret: v.secret, missing: miss[v.key]}
		if v.secret {
			// 受保护变量：即使有值也不预览；标记是否已绑定引用。
			view.shown = "••••（受保护引用）"
			view.hasRef = v.credRef != ""
		} else if v.value == "" {
			view.shown = "（空）"
		} else {
			view.shown = v.value
		}
		out = append(out, view)
	}
	return out
}

// migrateEnvSecrets 把旧版明文秘密迁入受保护凭据存储并把变量改为凭据引用。
// storeSecret 适配 credentials.Store.Put。失败返回错误且不清空 pending（可重试）。
func (d *nativeWindow) migrateEnvSecrets() (int, error) {
	if d.live == nil || d.live.api == nil || d.live.api.store == nil {
		return 0, core.NewError(core.ErrInvalid, "env.migrate", "未启用 -live 配置存储", nil)
	}
	creds := d.live.creds
	if creds == nil {
		return 0, core.NewError(core.ErrInvalid, "env.migrate", "未启用凭据存储", nil)
	}
	store := d.live.api.store
	n, err := store.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return creds.Put(ref, credentials.KindAPIKey, map[string]string{key: value})
	})
	d.app.api.envMigrationPending = len(store.PendingLegacySecrets())
	if err != nil {
		d.app.api.envMigrationErr = scrubAuthErr(err)
	} else {
		d.app.api.envMigrationErr = ""
	}
	d.invalidate()
	return n, err
}
