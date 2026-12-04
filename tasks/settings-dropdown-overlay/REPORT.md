# 设置 →「编辑器」字体下拉：层级/锚点/裁剪/穿透修复

分支：`codex/settings-dropdown-overlay`（基线 `7f67bb50`，本地合并入 `main`，未 push）
平台：Windows 10 x64，Go 1.26.1，纯 Go（`CGO_ENABLED=0`），GDI 自绘 + `UpdateLayeredWindow`

## 一、根因（精确到函数）

| 缺陷 | 根因 |
| --- | --- |
| 下拉被下方控件反向压盖 | `settingsPaintEditor` 在绘制字体行时**就地**调用 `settingsFontMenuPaint`，而同一函数随后才画「字号 / Tab 缩进 / 开关 / 预览卡片」，整帧末尾又画 Footer 按钮 → 后绘制者覆盖先绘制者（Z-Order 倒置） |
| 锚点偏高、压住触发框 | 旧 `settingsFontMenuRect` 以 `fontR.Bottom+4` 起算，但高度 `= items*rowH+8` 未封顶；列表较长时又用 `content.Bottom` 钳位并向上翻折，翻折后 `Top` 仍可能落在触发框内 |
| 无最大高度/无滚动裁剪 | 旧实现高度只受内容项数影响，无 `min(…, scale(220), 可用高度)` 上限；也没有内部滚动状态与滚动条，列表一路延伸到被预览卡片截断 |
| 事件穿透与键盘冲突 | `WM_LBUTTONDOWN/UP`、`WM_MOUSEMOVE`、`WM_MOUSEWHEEL`、`WM_KEYDOWN` 全部直接走 `settingsModalSetHover` / `settingsModalClick` / 页面滚动 / 全局 Esc，没有"先问浮层"的路由；`settingsModalClick` 也只按命中栈派发，落在下拉与 `字号`/`Tab` 重叠区时会点到底层控件 |

## 二、修复方案

### 1) Deferred Overlay Pass（消除层级倒置）
- `settingsPaintEditor` 只画触发框（当前字体名 + 折叠箭头 + "点击选择字体"），并记录 `fontTriggerRect`；
- `settingsModalPaint` 在**画完**页面、滚动条、Footer 与 Toast 之后，最后调用 `settingsDropdownPaint`；
- 面板背景用不透明底色 + 1px 边框 + 轻阴影；`applySettingsAlpha` 对卡片内像素统一置 `Alpha=0xFF`，保证底层强调色/开关/文字绝不可能透出。

### 2) 锚点、最大高度、裁剪与内部滚动
`settingsDropdownRect` 成为几何唯一真源：
- 横向与触发框对齐（`Left/Width` 相同），纵向 `Top = trigger.Bottom + scale(4)`；
- 高度 `= quantize(min(内容高, scale(220), 可用高度))`，并**量化为整行**（`n*rowH + 2*padY`），不出现半截被裁的行；
- 面板底边严格 `<= Footer 顶边 - scale(8)`，与触发框交集面积为 0；
- 下方不足最小高度且上方更宽裕时向上翻折（`Bottom = trigger.Top - scale(4)`）；
- 绘制时 `SaveDC + IntersectClipRect` 裁剪到面板内边距；`SlimScrollBarCore` 提供面板内细滚动条，滚轮/翻页/键盘均钳位 `[0, maxScroll]`，展开时自动把当前选中字体滚入可视区。

### 3) Overlay 优先的事件路由（根治穿透）
只要存在展开的浮层：
- `WM_MOUSEMOVE`：只更新面板内高亮（`settingsDropdownMoveOver`），不进入 `settingsModalSetHover`；
- `WM_LBUTTONDOWN`：点击选项 → 选中 + 刷新预览 + 收起；点击触发框 → 收起；点击面板内边距/滚动条 → 只消费；点击面板外（哪怕正压底层按钮/开关）→ **只收起并消费**，并置 `swallowUp` 吞掉随后的 `WM_LBUTTONUP`；
- `WM_LBUTTONUP`：若按下已被浮层消费，直接返回；浮层仍展开时也不派发；
- `WM_MOUSEWHEEL`：只滚面板，不滚父页面；
- `WM_KEYDOWN`：`Esc` 只收面板（不关设置窗）、`↑/↓` 移动高亮、`Enter` 确认、`PageUp/PageDown` 翻页，其余按键在展开期间一律吞掉；
- `settingsModalClick` 顶部再加一道浮层护栏（供测试与异常路径调用）。

### 4) 全窗统一下拉排查
5 个页签的控件清点结果：
| 页签 | 控件类型 | 是否需要浮层机制 |
| --- | --- | --- |
| 外观 | 分段（theme/scale/render）+ 强调色圆点选择器 | 否（就地绘制，无弹出面板） |
| 编辑器 | 分段（字号/Tab）+ 开关 ×3 + **字体下拉** | 是（唯一浮层） |
| 查询与结果 | 分段（timeout/maxrows/readonly） | 否 |
| SSH 与 SFTP | 开关 + 路径行（原生 `IFileDialog`/`SHBrowseForFolder`） | 否（系统对话框，不属自绘浮层） |
| 常规与存储 | 开关 + 路径行（同上） | 否 |

因此设置窗内自绘下拉**只有字体一个**；已统一到 `settingsDropdown` 单一状态，切页/应用/确定都会先清空，天然保证"任意时刻最多一个浮层"。

## 三、回归测试（新增 `cmd/opstool/zz_settings_dropdown_test.go`，8 项全 PASS）

| 测试 | 断言 |
| --- | --- |
| `TestSettingsDropdownGeometryAnchors` | 96/144 DPI：面板与触发框交集 0、横向完全对齐、高度 ≤ scale(220)、底边不越过 Footer |
| `TestSettingsDropdownLongListScrollClamps` | 24 项时 `maxScroll = 内容高 - 可视高`；滚轮下滚钳位到 `maxScroll`、上滚钳位 0；可见项命中矩形严格在面板内 |
| `TestSettingsDropdownSwallowsOverlappingClick` | 点击面板与「字号 16」/「Tab 4 空格」重叠处：字体变为该坐标对应项、面板收起、`EditorFontSize`/`TabWidth` **100% 未变** |
| `TestSettingsDropdownOutsideClickDoesNotReachControls` | 点击面板外的「自动换行」开关：只收面板，`WordWrap` 未变 |
| `TestSettingsDropdownKeyboardIsolation` | `Esc` 只收面板（设置窗仍开）、`↓/↑` 改变高亮、`Enter` 选中并收起 |
| `TestSettingsDropdownPaintsOpaqueOverContent` | Light/Dark 双主题：面板内边距像素 RGB == 主题面板色且 `Alpha==0xFF`；面板与底层分段控件重叠处为面板背景（非底层像素）；基线（未展开）同点 != 面板色（负向对照） |
| `TestSettingsDropdownRealWindowGDIStable` | 真实 HWND：开设置窗 → 编辑器页 → 展开 → 滚轮 10 步 → 选字体收起，**20 轮**，`GR_GDIOBJECTS` 净增长 **0** |
| `TestSettingsDropdownIsSingleAndClosesOnPageSwitch` | 应用/切页会关闭已展开的浮层（全窗唯一） |

**负向对照实测**：临时把 `settingsDropdownPaint` 改回"字体行后就地绘制"，`TestSettingsDropdownPaintsOpaqueOverContent` 立即失败并输出
`dropdown panel pixel over "seg:fontsize:14" = EDEEFF, want surface FFFFFF: Z-order inverted`，恢复后全绿。

## 四、全量验收（本机实测）

```
go vet ./...                                   exit 0
go test ./internal/...                         exit 0
go test ./cmd/opstool                          exit 0（85.3s，全量无失败）
3 个 topbar/theme 像素测试                     PASS（t.Skip 计数 0，保持 t.Fatal）
scripts/build.ps1 -Arch all                    exit 0
dist/OpsTool-Demo-x64.exe -smoke -render gdi   exit 0
dist/OpsTool-Demo-x86.exe -smoke -render gdi   exit 0
```

## 五、截图

`tasks/settings-dropdown-overlay/shots/`：`light-collapsed.png`、`light-expanded.png`、`dark-collapsed.png`、`dark-expanded.png`、`light-144-expanded.png`、`narrow-expanded.png`
（生成方式：`SETTINGS_DROPDOWN_SHOT=<dir> go test ./cmd/opstool -run TestSettingsDropdownShot`）

## 六、未验项

1. Win7 实机、RDP 与真实输入法候选窗与设置窗分层窗口的组合未实测（沿用既有分层窗口路径）。
2. 真库环境未参与本任务（纯 UI 层修复）。
3. 真实鼠标拖动面板滚动条滑块未做拖动实现（本任务要求为"滚轮滚动 + 紧凑滚动条"，滚动条支持点击翻页与视觉指示；拖动属后续可选项）。
