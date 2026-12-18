package main

// ssh_host_cred_reuse_windows.go · 编辑态「留空即沿用已存凭据」。
//
// 规则（密码与私钥口令统一）：
//   - 编辑已有主机、且未切换认证方式、未更换私钥路径时，密码/口令留空 → 沿用原加密
//     凭据中的值，绝不用空值覆盖；输入非空新值则覆盖更新。
//   - 切换认证方式或更换私钥路径 → 不沿用旧密码/旧口令，按当前表单输入写入。
//
// 该判定同时供「保存」与「测试连接」使用，保证两条路径一致。

import (
	"context"
	"strings"

	"opstool/internal/core"
)

// sshHostFormReusesStored 报告当前编辑态是否允许沿用已存凭据。
func (d *nativeWindow) sshHostFormReusesStored() bool {
	f := &d.app.ssh.hostForm
	if strings.TrimSpace(f.editingHostID) == "" {
		return false
	}
	old := d.sshHostByID(f.editingHostID)
	// 手工编辑时私钥口令跟随本地密钥文件；远端密码绑定主机、账户及端口。
	if f.authMode != sshAuthKey && (old == nil || old.user != strings.TrimSpace(f.user) || sshEndpointKey(old.user, old.host, old.port) != sshEndpointKey(f.user, f.host, f.port)) {
		return false
	}
	if f.authMode != f.origAuthMode {
		return false // 切换了认证方式：不沿用
	}
	if f.authMode == sshAuthKey && strings.TrimSpace(f.keyPath) != strings.TrimSpace(f.origKeyPath) {
		return false // 换了私钥路径：不沿用旧口令
	}
	return true
}

// sshHostStoredSecrets 读取当前主机已存的凭据字段（无凭据或读取失败返回 nil）。
func (d *nativeWindow) sshHostStoredSecrets() core.Secrets {
	f := &d.app.ssh.hostForm
	ref := strings.TrimSpace(f.credRef)
	if ref == "" {
		// 旧私钥引用可能只写在路径里。
		if strings.HasPrefix(strings.TrimSpace(f.keyPath), "cred://") {
			ref = strings.TrimSpace(f.keyPath)
		}
	}
	if ref == "" || d.authProv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2e9)
	defer cancel()
	sec, err := d.authProv.Resolve(ctx, core.CredentialRef(ref))
	if err != nil {
		return nil
	}
	return sec
}

// sshHostEffectiveSecrets 返回本次保存/测试应使用的凭据字段。
// reused 表示本次是否用到了已存凭据（供界面文案与测试断言）。
func (d *nativeWindow) sshHostEffectiveSecrets() (sec core.Secrets, reused bool) {
	f := &d.app.ssh.hostForm
	reuse := d.sshHostFormReusesStored()
	stored := core.Secrets(nil)
	if reuse {
		stored = d.sshHostStoredSecrets()
	}
	username := strings.TrimSpace(f.user)
	if username == "" && stored != nil {
		username = stored["username"]
	}
	if f.authMode == sshAuthAgent {
		return core.Secrets{"username": username, "authMode": "agent"}, reuse
	}
	if f.authMode == sshAuthKey {
		keyPath := strings.TrimSpace(f.keyPath)
		pass := f.keyPass
		if pass == "" && stored != nil {
			pass = stored["passphrase"]
			reused = pass != ""
		}
		sec = core.Secrets{"username": username, "keyPath": keyPath}
		if pass != "" {
			sec["passphrase"] = pass
		}
		// 旧 cred:// 引用：直接解析既有凭据。
		if strings.HasPrefix(keyPath, "cred://") && d.authProv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2e9)
			defer cancel()
			if s2, err := d.authProv.Resolve(ctx, core.CredentialRef(keyPath)); err == nil {
				for k, v := range s2 {
					if _, ok := sec[k]; !ok || v != "" {
						sec[k] = v
					}
				}
				reused = true
			}
		}
		if username != "" {
			sec["username"] = username
		}
		return sec, reused
	}
	pass := f.password
	if pass == "" && stored != nil {
		pass = stored["password"]
		reused = pass != ""
	}
	if pass == "" {
		return nil, false
	}
	return core.Secrets{"username": username, "password": pass}, reused
}
