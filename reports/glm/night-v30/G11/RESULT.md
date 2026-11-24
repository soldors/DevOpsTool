# G11 · SSH 指纹确认与重试隔离 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G11-run.log

## 结论

重连代次递增（2→3）+ 首连卡弹出 + 断开回收 + 信任库落盘

定向回归：`TestNV30G7ReconnectGenerationFocus`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G7ReconnectGenerationFocus' -v` → exit 0。

（检查点前移。）
