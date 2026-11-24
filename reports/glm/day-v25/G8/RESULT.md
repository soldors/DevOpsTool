# G8 · SSH 信任失败与其他资产可用性 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G8-run.log

## 结论（真实回环三段）

- **指纹变更阻断**：预写旧指纹 → changed 卡（无就地接受）→ 信任库保持旧值。
- **人工核验后恢复**：信任库更新为真实指纹 → 直连成功（sshConnected）。
- **其他会话/资产**：主机清单与资产行为不受信任事件影响。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G8SSHTrustFailureAssetAvailability' -v` → exit 0。
