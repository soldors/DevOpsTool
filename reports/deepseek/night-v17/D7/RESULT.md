# D7 · 独立数据目录的 Demo 和真实模式隔离 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D7-isolation.log

## 结论

- 独立数据目录隔离以 LOCAL 实测 PARTIAL-PASS：
  - **Demo 模式不读写 `-data-dir`**：以两个独立临时目录启动 Demo（`-data-dir dirA` / `dirB`，dirA 预置一个含 `SECRET-LIVE` 的 `ssh_hosts.json` 干扰文件），两实例 `-smoke -render gdi` 均 **exit 0 / PASS**；Demo 结束后 dirA 仅剩原干扰文件（未被 Demo 读取或改写）、dirB 为空 —— 证明 Demo（mock 资产）不触碰 live 数据目录，跨目录不误读。
  - **真实模式守卫**：`-live -smoke` → exit 1，stderr「真实连接模式需使用 GDI，且不支持模拟自检和自动运行」（live 模式拒绝模拟自检，保证真实模式不被冒烟替代）。
- **真实模式 live 的已保存连接列表/活动标签默认态/跨进程重开隔离** 需要交互式真实 DB 的 live 会话（live 禁 smoke，无法 headless 冒烟），故该真实模式前台隔离路径 **PARTIAL**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。合成 Demo 资产 + 临时数据目录；无交互式真实 DB live 会话。

## 已验（LOCAL，`checks/D7-isolation.log`）

- dirA（预置干扰 `ssh_hosts.json`=SECRET-LIVE）：Demo `exit=0 last=PASS Win32 GDI…`；结束后 `dirA files: ssh_hosts.json`（未变，Demo 未读写）。
- dirB（空）：Demo `exit=0 last=PASS`；`dirB files:`（空）。
- `-live -smoke`：`exit=1 stderr=真实连接模式需使用 GDI，且不支持模拟自检和自动运行`。

## 保留 / DevTools 适配（R08/R10）

- 参考 DevTools R08/R10。落点：`main_windows.go`（`-data-dir` 解析：空→`%LOCALAPPDATA%/OpsTool/workbench`，非空用给定目录）、`live_windows.go initLive(dir)`（live 打开工作台并持久化到 d.liveDataDir）、`native_windows.go`（Demo 用 `newAppState` mock，不调 initLive）。Demo 与 live 在数据目录层天然隔离（Demo 无持久化路径）。

## 预期 vs 实际

- 预期：两个独立工作区运行 Demo 及真实模式，分别从干净目录启动；核对已保存连接列表、活动标签默认态、未配置提示、跨进程重开隔离。
- 实际：Demo 目录隔离 + 干扰文件不被误读 + live 守卫 已验（LOCAL）；真实模式 live 的保存连接/标签/重开隔离待交互式真实 DB。

## 失败条件 / 缺什么

- 缺：**交互式真实 DB 的 live 会话**（本地可用 PostgreSQL），在两个独立 `-data-dir` 分别以 `-live` 启动，核对各目录已保存连接列表独立、活动标签默认态、未配置提示、跨进程重开互不串。

## 补测步骤

1. 准备本机 PostgreSQL 与两个临时 `-data-dir` A/B。
2. `dist/opstool-v17-x64.exe -live -data-dir A` 交互启动，保存一条合成连接；关闭；再 `-live -data-dir B` 启动 → 连接列表应不含 A 的保存项（隔离）。
3. 往返重开 A 核对保存连接/活动标签默认态；未配置目录启动应显示未配置提示。
4. 记录两目录文件清单与 UI 结果。

## 命令与退出码

```
# Demo 隔离（两目录，dirA 预置干扰文件）
dist/opstool-v17-x64.exe -data-dir <dirA> -smoke -render gdi   # exit 0（PASS，不读写 data-dir）
dist/opstool-v17-x64.exe -data-dir <dirB> -smoke -render gdi   # exit 0（PASS）
# live 守卫
dist/opstool-v17-x64.exe -live -data-dir <dirA> -smoke          # exit 1（拒绝模拟自检）
```

## 源码改动（本线所有权内）

- 无产品源码改动。证据 `checks/D7-isolation.log`。
