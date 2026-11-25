# D3465 · 真实系统剪贴板独立进程读回 — PARTIAL(LOCAL)
已覆盖(INJECT)：D3461 原值分类(NULL/空串/长中文/高精度)、D3462 换行制表、D3463 失败重试、D3464 多标签不跨会话。
缺项：真实前台复制后由独立进程 GetClipboardData(CF_UNICODETEXT) 读回并逐字节对照。
复跑：专用桌面启动候选→选中宽表行→Ctrl+C→独立进程读回→与 rowOriginal 输出比对（含 \t 与中文）。
