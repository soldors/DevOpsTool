# D3247 系统剪贴板与注入差别 — SOURCE
注入 clipboardWriter: 验证写入次数与内容(D3212/3215/3217)。系统剪贴板: 需专用会话 GetClipboardData 独立读回(D3218 PARTIAL)。差别: 注入不经 OS 剪贴板; 系统经 CF_UNICODETEXT。
# groupclean
