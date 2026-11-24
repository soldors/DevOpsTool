# night-v30 Core · 第一轮交接

Status: PASS
Evidence: LOCAL|checks/round1-full-tests.log
Evidence: LOCAL|checks/round1-vet.log
Evidence: LOCAL|checks/round1-builds.log

## 起止与进度

- 分支：`night-v30-core`
- 起点：`e6ab5bb84fe4cc1f509ec43ea0902fb4ef2e068b`（标签 `night-v30-follow-up-base`）
- 第一轮验证 HEAD：`a12bc0effbfa36db3d924669743193e094a23757`
- 产品基线：`f210da4acbe800ac356a85655c1d5278d624f053`
- C1–C15、C31–C45 全部独立提交并过检：27 PASS、3 PARTIAL。
- 下一步：同工作树直接开始 C16–C30、C46–C60。

## 实际改动

- C1 生产修复：PostgreSQL 快照值数多于字段时返回分类错误且不暴露部分快照；短行/空行按字段数补 NULL。
- 新增共享 PG16 隔离夹具，覆盖预览、取消、超时、prepared、精确类型和 CSV 真链路。
- 新增时间/数值总序、UTF-8 全偏移、dollar/注释边界、CSV 空行/宽表/冻结与取消阶段测试。
- C41 将提交中 deadline 改为手动上下文，消除压力下 deadline 提前到期的墙钟竞争。

## 第一轮门禁

```text
go test ./... -count=1   # 0
go vet ./...              # 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o .build-night30/opstool-amd64.exe ./cmd/opstool # 0
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -o .build-night30/opstool-386.exe ./cmd/opstool   # 0
```

环境：Windows、Go 1.26.1；常规测试不含 live 标签。原始日志见 `checks/round1-*`。

## 待裁决/缺项

- C43 PARTIAL：Windows 目标读取句柄打开时，即使 FILE_SHARE_DELETE，`os.Rename` 仍 Access denied；已验证完整旧文件、保旧、关闭后替换与即时读取。需 Codex 裁决是否接受该平台边界或采用其他文件生命周期方案。
- C44 PARTIAL：只有授权本地 PG16.3，缺第二大版本对照。
- C45 PARTIAL：双架构构建与 386 live 编译通过；race 因 cgo 关闭及无 gcc 未执行。
- 构建产物仅保留本地 `.build-night30/`，未提交二进制。
