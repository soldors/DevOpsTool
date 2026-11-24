# G2 · API 真实编辑到回环收包 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G2-run.log
Evidence: LOOPBACK|checks/G2-run.log
Evidence: LOCAL|checks/G2-mouseedit-attempt.txt

## 层级说明

- **LOOPBACK**：隔离账号凭据引用绑定 bearer → 两条独立请求（GET r1/POST r2）真实回环送达，次序/体长/认证头脱敏断言全过。
- **INJECT/DISK**：两条请求落盘 + 重开读回 ID 独立；api.json 无秘密明文。
- **LOCAL**：鼠标定位 URL 光标+键盘编辑需独占桌面（工作站锁屏——day-v19 G1 实测 08C 锁屏截图），本会话不可用。

## 未完成 → PARTIAL

真实鼠标定位光标与键盘编辑（apiURLEditAt 需前台鼠标）。补测：独占桌面复用 day-v18 G2 驱动（回环夹具已交付）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV19G2' -v` → exit 0。

（检查点前移：独立提交。）
