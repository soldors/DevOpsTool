# V1307 · 中文 IME 和原生编辑焦点 · FINAL（D1861–D1910）
## 摘要
- 起始 `v13-V1307-start`=V1305-end。结论：50 轮，PASS 44 / PARTIAL 6 / BLOCKED 0。
- 环境 Win11 build26300；真实中文 IME/125%/150%/RDP 缺 → PARTIAL。
## 结论
- 复用 v7/v8/v9 IME/查找/模态逻辑，以 **INJECT 24 项定向测试 PASS**（`checks/D1865-ime-tests.log`）+ LOCAL(host150% 候选坐标) 验证：组合归属、重复/空提交、取消保词、去重、代理对、UTF-8 查找边界、模态回焦、per-session 草稿。
- 真实中文 IME 实输（D1877/1881/1884）、真实 125/150（D1892）、多屏（D1894）、RDP（D1895）— PARTIAL。
## 命令与退出码
`go build/vet/test` 0；IME/模态定向（TestV901/D52/V805/V705/V605/D53）0（24 PASS）；`-keyboardprobe` 0 PASS。
## 十组 SHA
`fbf85a7 778a0a2 aff4f55 6f1ad62 0a1cc17 460ee15 88c8886 7bc0834 b507f7f 3eabd09`
