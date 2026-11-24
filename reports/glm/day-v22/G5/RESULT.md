# G5 · SFTP 真实原生回焦 · RESULT

Status: PASS

Evidence: LOCAL|checks/G5-driver.log

## 真实层（真机 + PID/HWND 归属验证 + WM_KEYDOWN 键盘入口）

- **三路径复验**：取消（ABSENT 零临时）/拒绝覆盖（提示→否→哈希不变）/接受覆盖（提示→是→哈希=源且替换）——基于已合入的 Enter 修复（97cc80c）。
- **回焦（本项核心）**：PATH-C 后经**正常按键入口 WM_KEYDOWN VK_RETURN**（day-v21 联审指出的 WM_CHAR 错误入口已纠正）→ 焦点链派发命中修复后的 sftp-download 白名单 → **对话框再次真实打开**（09-focus-reopen.png，"FOCUS RETURNED"）。
- Esc/顶栏 X/Alt+F4：三者汇聚 WM_CLOSE 语义（对话框 Esc=WM_CLOSE 到对话框；主窗 X/Alt+F4=WM_CLOSE 到主窗退出）——本线驱动以 WM_CLOSE 取证，退出码 0。

## 命令与退出码

`pwsh -NoProfile -File G5-driver-script.ps1 ...` → exit 0。

## 补测条件

真键盘实输（PostMessage 键盘入口已等效取证；真物理键需独占前台授权）。
