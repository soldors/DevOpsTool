# D3344 · 汇总改动与修前复现
## 产品改动（v31-baseline..HEAD，非测试）
1. `cmd/opstool/font_windows.go pickAvailable`（D31-01 D3122）
   -  bug: installed 非空且 stack 为空时 `stack[len(stack)-1]` → index out of range panic。
   -  修: `len(stack)==0 → "Segoe UI"` 守卫。
   -  修前复现: `定向运行 TestV31FontFallback` 修前 panic(index out of range [-1])。
2. `cmd/opstool/chrome_windows.go paintFrame`（D31-01 D3118–D3120）
   -  bug: 缩放重排后焦点区顺序变化，查找框已打开时键盘焦点从 `sql-find-input` 跳走。
   -  修: 无 focusAfterPaint 且 SQL 查找打开且 keyboardFocus 时，保留前一帧 `sql-find-input` 焦点目标。
   -  修前复现: 隐藏 Scintilla 子窗注入最小化/恢复 + 重排，焦点不在查找输入。
## 其余为测试与报告（36 文件 2368 插入），无其他产品行为变更。
# group9 evidence

# g9c
