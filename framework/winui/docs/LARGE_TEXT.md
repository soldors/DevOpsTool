# P21 大文本与增量日志（LARGE_TEXT）

使用 `widget.TextView` 显示只读等宽文本，配合 `widget.BoundedLogSource` 限制日志行数和字节预算。详见 `examples/textviewer`。

换源时调用 `SetSource`，即使行号或行键相同也会重置旧选择、命中及搜索代次。仅新增内容时使用 `NotifySourceUpdated`。外部源若原地替换旧行而非追加，应显式换源或更新代次。反向选择保留锚点方向，导出按文档顺序。

## 1. 公开入口与最小接入示例

公开声明由 `TestPublicReference` 生成在 `docs/REFERENCE.md`（本分支单独提交快照）。

核心类型：
- `BoundedLogConfig{MaxLines int, MaxBytes int64, MaxLineBytes int}` -> `NewBoundedLogSource(cfg) *BoundedLogSource`
  - 实现既有 `LogSource`（`Len()`/`At(index) LogEntry`），可直接传给 `LogView` 或 `TextView`。
  - 方法：`AppendLine`、`AppendChunk`、`Flush`、`Reset`、`LineID`、`BaseLineID`、`IndexOfLineID`、`Generation`、`Revision`、`LineTruncated`、`Stats() BoundedLogStats`、`SnapshotBatch`。
- `TextView`（零值可用）：
  - 绘制与几何：`Draw(f, id, cmd, b, src)`（签名与 `LogView.Draw` 一致；`cmd != 0` 时注册行/滚动条命中，供 `Activate`/`Drag` 调用）、`ViewRect()`、`VisibleRows()`。
  - 滚动与跟随：`Offset`、`OffsetX`、`Follow`、`ShowLineNo`、`SetShowLineNo`、`ScrollToBottom`、`ScrollHorizontal`、`Wheel`、`IsScrollBar`、`Drag`、`IsHScrollBar`、`HDrag`、`Key(w, ev)`（方向键/翻页/Home/End/F3/Shift+F3）。
  - 选区与输出：`SetSelection`、`Click`、`SelectedTextBounded(src, maxBytes)`、`WriteSelectedTo(ctx, dst, src, opt)`；包级函数 `WriteSelectionTo(ctx, dst, src, startRow, endRow, opt)`。
  - 源与搜索：`SetSource`、`NotifySourceUpdated`、`SetSearch(w, src, query, matchCase, opt...)`、`SetSearchOptions`、`CancelSearch`、`ClearSearch`、`StepSearchBatch`、`NextMatch`、`PrevMatch`、`SearchStats()`、`SearchMatches()`、`CurrentMatch()`、`SearchQuery()`。

最小接入：

```go
bsrc := widget.NewBoundedLogSource(widget.BoundedLogConfig{MaxLines: 100000, MaxBytes: 32 << 20})
tv := &widget.TextView{Follow: true, ShowLineNo: true}
// View.Draw 中：
// tv.Draw(f, f.ID(1), myCmd, box, bsrc)
// Activate 按钮中：
bsrc.AppendChunk(chunkBytes) // 流式分块输入；批次结束需要展示尾行时可 bsrc.Flush()
tv.NotifySourceUpdated(w, bsrc)
tv.SetSearch(w, bsrc, "ERROR", false, widget.SearchOptions{MaxMatches: 4096, BatchLines: 128})
```

---

## 2. 有界日志源规则与内存预算

### 2.1 分隔符、CRLF 跨块、孤立 CR、空行、残缺与非法 UTF-8、无换行尾

规则对所有分块切分位置不变（测试对 8 组字符串枚举了**所有 2 段切分点与所有 3 段切分点**逐一比对期望切片）：

| 场景 | 明确规则 |
| --- | --- |
| `LF` (`\n`) | 行分隔符；若前一字节是 `\r` 则在同一 `\r` 分支内消费 `\n` 作为 CRLF（不产生多余空行）。行文本不含分隔符。 |
| 孤立 `CR` (`\r` 后不是 `\n`) | 同样作为行终止符（兼容经典回车分行/进度刷新行），行文本不含该 `\r`。 |
| 跨块 `CRLF` | 当块尾为 `\r` 时立即提交该行并置内部 `pendingCR=true` 标记；下一块首字节若为 `\n` 则仅吞掉该 `\n`，不会生成第二条空行。因此任意位置切开的 `\r\n` 与不切分完全等价。 |
| 空行 | 连续分隔符保留空行（`"\n\n"` -> 两个 `""`；`"\r\n"` -> 一个 `""`；`"\r\r\n"` -> 两个 `""`）。 |
| 块尾残缺 UTF-8 / 非法字节 | 内部按原始字节缓冲，仅在成行时转换为精确长度新 `string` 并用 `strings.ToValidUTF8(..., "\uFFFD")` 消毒；每个 `At(i).Text` 保证为合法 UTF-8（有效输入零额外分配）。非法字节替换为 U+FFFD，不计入“按长度截断丢弃字节” `DroppedBytes`（规则单列避免混淆）。 |
| 最后无换行行 | 保留在有界 `pending` 缓冲区直至分隔符到达或调用 `Flush()`；`Flush()` 仅提交非空（或已截断的）尾行，**绝不**在分隔符后补幽灵空行，重复 `Flush()` 幂等不增行。 |
| 连续无换行超长输入 | `pending` 字节数硬上限 `MaxLineBytes`（默认 `min(64 KiB, MaxBytes)`）。输入超过上限时按输入侧 UTF-8 rune 起始字节对齐截断保留前缀，后续该行所有超额字节直接丢弃并计入 `DroppedBytes`、标记 `pendingTrunc`；成行时 `LineTruncated(index)=true`、`Stats().TruncatedLines` 与 `Stats().DroppedBytes` 可观察。纯 ASCII 输入满足精确字节守恒：`输入总字节 == 保留行字节 + pending 字节 + DroppedBytes`（测试对 100,003 字节无换行输入逐块验证）。 |

### 2.2 双上限容量、淘汰、行身份与代次

- **行数上限 `MaxLines`**：环形数组 `ring` 槽位按 `(head + i) % len(ring)` O(1) 寻址；追加与头部淘汰均 **O(1) 不逐条搬迁**（只有容量倍增扩容时做一次摊销紧凑复制，`len(ring)` 永不超过 `MaxLines`）。
- **总字节上限 `MaxBytes`（覆盖未完成行）**：不变量保证**任何公开方法返回时** `Stats().Bytes + Stats().PendingBytes <= MaxBytes` 且 `Lines <= MaxLines`。写入 pending 字节后若使 `总保留字节 + pending 字节 > MaxBytes`，立即从头部淘汰最旧完整行直到满足预算；成行插入同样先淘汰到两者都有空间再入环。`MaxLineBytes` 在构造时钳制到 `<= MaxBytes`，保证单行本身不会突破总字节预算。
- **避免短子串持有巨型缓冲**：成行时 `string(b.pending)` 复制**精确行长度**的新字符串（不引用原始分块切片底层数组）；淘汰槽位立即 `boundedLineSlot{}` 清零释放旧 `string` 引用；`Reset()` `clear(b.ring)` 清空全部槽位引用。
- **行身份与代次**：行 ID 从 `1` 开始严格递增连续分配（`nextLineID` 每行 `+1`），永不复用（即使 `Reset()` 后也不回退、不复用旧 ID）；`IndexOfLineID(id)` 利用 `id - baseID` O(1) 求当前下标并复核槽位 ID。`Reset()` 清空行并把 `Generation()` 加 1；`Revision()` 在内容/pending 变动时递增供 UI 检测变化。
- 源方法内部使用 `sync.RWMutex`：UI 线程读写和后台只读快照互不产生数据竞争。

### 2.3 内存预算分解（正文载荷 vs 索引、快照与常数额外开销）

以下 `sizeof` 为测试实测日志值（amd64；386 相应字段宽度为 4/8 字节对齐）：

| 开销类别 | 大小/上界计算 | 是否计入 `MaxBytes` 文本预算 |
| --- | --- | --- |
| 保留行 UTF-8 文本字节 | `sum(len(line.text))`（实测 `Stats().Bytes`） | ✅ 计入 |
| 未完成行 `pending` 原始字节 | `len(pending) <= MaxLineBytes`（`MaxLineBytes <= MaxBytes`） | ✅ 计入（与保留行合计 `<= MaxBytes`） |
| 环形行槽索引数组 `ring` | `len(ring) <= MaxLines`；每槽 `boundedLineSlot` amd64 **40 B**（id 8 + string 头 16 + int 8 + bool/填充 8），386 约 **20 B**。例如 `MaxLines=10000` 时槽数组上限约 **400 KB**（amd64）。这是定长槽索引开销，不是百万行字符串拷贝。 | ❌ 单列索引开销 |
| 环形容量增长摊销 | 初始槽容量 `min(MaxLines, 64)`，倍增到不超过 `MaxLines` | ❌ 已包含在上行槽数上界内 |
| 搜索保留命中切片 `TextView.search.matches` | `len <= MaxMatches`（默认 **4096**，`SearchOptions.MaxMatches` 可调小）；`sizeof(LineMatch)` amd64 **32 B**（386 **20 B**）。默认上限约 **128 KiB**，且容量只增到实际命中数、`Cancel` 保留而 `ClearSearch` 只把长度清零不立即释放（重搜同视图复用底层数组）。 | ❌ 单列搜索缓存上限 |
| 后台单批次不可变快照（仅 `BoundedLogSource` 后台模式） | `texts []string`（每元素 16 B 头，不复制字符串字节本体——字符串本身不可变且由源保留）+ `ids []uint64`（每元素 8 B），长度均 `<= batchLines`（默认 128） -> 单批切片内存约 `128 * 24 B ≈ 3 KiB`（amd64）。在途 worker 搜索批次同时最多 **1 批**在飞（`w.Post` + ack 串行链）。 | ❌ 单列快照开销（常数批大小） |
| 后台单批结果 `matches` 临时切片 | 每批 `maxNewMatches = min(MaxMatches, 256)`（默认 <=256 项 × 32 B ≈ **8 KiB**），UI 合并后立即释放给 GC；行内 `lineSearchSpans` 的临时 `spans` 切片容量限制 **<=128 项**（<=4 KiB），单行海量命中也不会生成百万级 span 数组。 | ❌ 常数临时开销 |
| 非 ASCII 长行分段折叠索引（纯扫描期间） | 段目标 `32 KiB`，重叠 `len(foldedQuery)*4 + 64`；`origOff`/`foldOff` 切片长度上限 `<= len(w)`，窗口字节大小 `<= step + overlap`（几 KB 到几十 KB 级，**与行长无关**；1 MiB 或 100 MiB 单行也只按固定分段窗口分配）。 | ❌ 分段临时常数开销 |
| `TextView` 视图层常数结构 | `hits` 命中映射项数 `<= visible`（视口行数）；`visMatches` 映射键数 `<= visible` 且每行切片底层数组跨帧复用（`[:0]` 重置长度，不删键，避免数千命中行每帧重分配）；`hintByte/hintPx` 切片长度恒为 `visible`（`visible` 通常 20–60 行，几十至几百字节）。 | ❌ 视口常数开销 |

---

## 3. `TextView` 绘制、长行、Follow 与选区淘汰规则

### 3.1 虚拟化读取与长行有界窗口

- `Draw` 使用现有 `ListRange` 计算 `[first, end)` 可见完整行范围，主循环每行只调一次 `src.At(i).Text`；额外常量预探针最多读取 **6** 个采样行估算水平内容宽度。实测 `n = 1,000` 与 `n = 1,000,000` 在相同视口下稳态绘制 `At` 次数**完全相等**（测试实测均为 **30 次/帧**，视口 `visible = 24` 行），`BenchmarkP21SteadyDraw` 测得 `src_at/op = 33`（27 可见行 + 6 探针）在 1000 行和 1,000,000 行下完全相同。
- **1 MiB 单行横向窗口**：
  - `findLineWindow` 用纯 Go rune 类别宽度算术（ASCII/普通 rune 为 `cellW`、CJK rune 为 `cjkW`、Tab 固定 4 个 `cellW`）在 `int` 索引上定位覆盖 `[OffsetX, OffsetX+viewW)` 的字节区间 `[startB, endB)`，左右边界都对齐到 UTF-8 rune 起始/结束边界（中文、emoji、多字节字符绝不切成半个字符）。查找过程**不调用 `MeasureText`、不做整行 `strings.ToLower`、不做整行 UTF-16 转换、不分配内存**；`TextView` 维护视口槽位的 `hintByte/hintPx` 缓存，连续横向滚动只扫描增量部分。
  - 绘制文本仅把有界可见切片 `vis = line[startB:endB]` 传给 `f.Text`（矩形宽度给足切片测量宽 + padding，配合 `WithClip` 裁剪且不在可视区内出现省略号）；搜索高亮的 `pw/hw` 也只在 `vis` 的小切片上调用 `font.MeasureText`（同时高亮与文本共享同一 `xStart` 与局部 `pw`，二者像素位置严格自洽对齐）。命中区间与可见区间求交后切 `vis` 的子区间，落在 rune 边界上。
  - 实测 1 MiB 单行：跨 2000 个平滑横向偏移最大可见切片字节数实测为 **148 B**（远小于 1 MiB），全部切片 `utf8.ValidString` 为 true；带 4096 个缓存命中的 1 MiB 行滚动基准优化后 `B/op` 为 **~3.5 KB/op**（只含固定小文本测量/绘制开销，见第 7 节前后对比）。
- 等宽无自动折行；水平 `OffsetX`（`>=0`）支持 `ScrollHorizontal`、左右方向键与底部水平滚动条拖动。水平最大宽度 `hMaxRowW` 取按源累计的高水位采样估计（换源或 `Reset` 代次变化时清零），避免滚动到短行区域时水平滚动条忽隐忽现。

### 3.2 Follow、滚离阅读位置与头部淘汰

- `Follow=true` 时每次绘制把 `Offset` 钉在 `max(0, count-visible)`；追加新行自动跟底。
- 用户 `Wheel` 向上滚离底部或 `Drag` 离开底部时自动把 `Follow` 置为 `false`（滚回底部自动恢复 `true`；`ScrollToBottom()` 显式恢复跟底；搜索 `NextMatch/PrevMatch` 定位后暂时置 `Follow=false` 以免跟底把阅读位置抢回底部）。
- 头部淘汰时通过 `BaseLineID` 差值精确计算本帧以来从头部淘汰的行数 `evicted = curBaseID - lastBaseID`，把阅读 `Offset` 调整为 `max(0, Offset - evicted)`：只要读者正在看的行没有被淘汰，**同一 `LineID` 继续停留在同一屏幕行位置**；若正在看的行本身被淘汰，则安全钳到 `0`（最早幸存行）。追加发生在尾部且未淘汰时不改变 `Offset`。重复同步 100 次无变化输入零漂移（测试验证）。

### 3.3 选区淘汰规则（明确书面规则）

`SetSelection(anchor, active)` / `Click(id, shift)` 以当前行下标指定选区，同时绑定稳定行 ID 闭区间 `[minID, maxID]`：
- 每次同步/绘制/读取前，将 `[minID, maxID]` 与源当前保留行 ID 区间 `[baseID, lastID]` 求**闭区间交集**（行 ID 连续递增，交集换算回当前行下标 O(1)）：
  - **交集非空**（部分选中行被淘汰）：选区**收缩**到交集对应的幸存行子区间，`SelectedTextBounded` 与 `WriteSelectedTo` 只输出这些幸存行原文；
  - **交集为空**（所有选中行均被淘汰或 `n == 0`）：**清空选区**。
- 因此绝不会选错行、也不会复制到新顶上来顶替旧下标的其他行（测试独立用原始行文本切片验证部分淘汰后精确等于幸存原文，全部淘汰后为空）。
- `BoundedLogSource.Reset()` 导致 `Generation()` 变化时，清空选区并复位非跟底 `Offset`、递增视图 `srcEpoch`，让旧代次异步结果全部失效。
- 对不暴露 `LineID` 的外部普通 `LogSource`：源长度收缩时把越界选区端点钳制到有效范围（全部无效则清空），若源对象本身被替换（`SetSource` 或 `Draw` 传入新 `src`）则清空旧选区并递增 `srcEpoch`。

---

## 4. 字面量搜索、增量策略与并发/线程契约

### 4.1 匹配坐标与大小写折叠

- **字面量、非重叠**匹配（同一行内命中后从前一个命中末尾继续查找）；`SearchOptions.MatchCase`（或 `SetSearch` 参数 `matchCase`）控制区分大小写（`true` 区分，直接 `strings.Index` 零分配精确字节偏移；`false` 使用 `unicode.ToLower` 逐 rune 折叠）。
- 命中坐标 `LineMatch{StartByte, EndByte}` **始终指向原始 UTF-8 文本的字节区间 `[StartByte, EndByte)`**（不是折叠后字符串偏移）。非 ASCII 不区分大小写实现按 rune 同步维护 `origOff` 与 `foldOff` 两组字节偏移并二分映射，因此**折叠改变 UTF-8 字节长度**时边界依然精确落在原 rune 边界：
  - `Ⱥ`（U+023A，**2 字节**）小写为 `ⱥ`（U+2C65，**3 字节**）：查 `"ⱥ"` 不区分大小写能匹配原文中的 `"Ⱥ"`，span 切出原文恰好 `"Ⱥ"`；
  - `İ`（U+0130，2 字节）-> `i`（1 字节）：span 覆盖原文 2 字节 `"İ"`；
  - Kelvin 符 `K`（U+212A，3 字节）-> `k`（1 字节）：三种 `k/K/K` 混排可同时命中并各自切对原文；
  - 中文无大小写变化按 UTF-8 字节精确命中；`😀` 等多字节字符命中不切开代理项。
- 1 MiB 以上超长行查找：
  - 纯 ASCII 且 `matchCase=false` 使用零分配 ASCII 折叠扫描（实测 1 MiB 行只产生 **2 次**结果切片微分配，与行长无关）；
  - 非 ASCII 使用第 2.3 节所述的**固定步长分段 + 重叠右上下文窗口**（`32 KiB` 段 + 重叠 `4*len(foldedQuery)+64` 字节，按原段范围去重），绝不为 1 MiB 行一次性生成整行小写副本或整行偏移数组；每行 span 收集预算 `<=128` 项。

### 4.2 首次查找、绘制分离与增量更新

- `Draw` **从不执行全源搜索**：只把当前已缓存的 `matches`（`<= MaxMatches`）按可见行分组做高亮；首次查找由 `SetSearch` 显式启动，与绘制完全分开。
- **增量处理**：`NotifySourceUpdated`（`SetSource` 或源 `Generation()` 变化也会触发状态同步）在初始扫描空闲时仅调度增量批：
  - 对带 `LineID` 的源（如 `BoundedLogSource`）：只扫描 `LineID > maxScannedID` 的新行（按 `baseID` 计算起始行，O(1) 定位），不重扫已扫前缀。实测追加 **300** 行新数据后增量阶段 `ScannedLines` 增量实测为 **300** 行（而非重扫 4300 行）。
  - 对无 `LineID` 的外部 `LogSource`：新行 `[knownLen, n)`；若原尾行字节长度发生变化（尾行仍在增长）则把区间起点回退到 `knownLen-1`（只重扫**变化的尾行**），并先删除缓存中该旧尾行的旧命中再写入新命中。实测修改第 299 行并追加 3 行新行时增量 `ScannedLines` 增量为 **4** 行（1 尾行 + 3 新行），匹配总数精确更新。
  - 头部淘汰由 `rebaseMatchesOnly` 通过 `IndexOfLineID` 更新缓存命中的当前 `Index` 并淘汰已消失行 ID 的命中；当前游标按**完整匹配键 `(LineID, StartByte, EndByte)`** 恢复（修复审查中发现的同一行多个命中共享 `LineID` 时游标回跳到前一条的问题）。

### 4.3 命中缓存上限与跨缓存前后导航

- 保留命中集合硬上限 `SearchOptions.MaxMatches`（默认 **4096**）。初始/增量扫描一旦达到缓存上限即暂停继续填充（`SearchStats().Partial = true`，`CachedMatches == MaxMatches`），`ScanCursor`/`scanByte` 精确记录下一个未扫位置（包括行内字节断点）。外部 capped 测试实测 `2000` 行（共 80 个匹配）在 `MaxMatches=50` 时只扫描了 **1226** 行、保留 **50** 个命中就停止，证明首次搜索按需分批、不强迫读完整个百万行源。
- `NextMatch` 与 `PrevMatch` 优先在缓存内移动。越过缓存边界后按 `BatchLines` 分批向前或向后找相邻命中，保留行内原始 UTF-8 字节位置。扫描跨过文档末尾才回到开头，反向跨过开头才从末尾继续。回绕时若目标已被淘汰，则从该命中重新建立连续缓存。
- 返回 true 表示已受理导航请求。若目标较远，当前命中暂时不动，`SearchStats().Searching` 为 true。有窗口时由 `Window.Post` 在 UI 线程续查，命中后自动滚入视口。传入 nil 窗口时，调用方需继续调用 `StepSearchBatch(src)`，直到返回 false。
- 续查期间重复的同向请求合并，反向请求以当前位置为准。取消、清空、重新搜索或切换数据源会撤销旧导航。
- 每次 `mergeMatches` 用 `(LineID 或 Index, StartByte, EndByte)` 去重（小批量用零分配线性比较，大批量用 hash map），异步结果、UI 批次与同步导航交错也不会产生重复命中。

### 4.4 线程模型、`Window.Post`/`Done` 契约与生命周期守卫

`host.Window.Post` 的契约（源码核对）：后台安全、非阻塞；窗口已关闭（`hwnd == 0`）或**内部队列长度达到 64** 时返回 `false`；窗口销毁时未处理回调直接失效丢弃。`Window.Done()` 在窗口 `detach`（销毁）时关闭 `chan struct{}`。

本实现严格遵循该契约：
1. **外部普通 `LogSource`**（不是 `*BoundedLogSource`）：
   - **只由 UI 线程有界分批读取**，不在任何后台 goroutine 调用外部 `src.At`/`Len`；
   - 通过 `w.Post` 驱动**单飞行（single-flight）UI 批**（`batchQueued` 保证同一时刻最多只有 1 个搜索批闭包在队列里，因此队列占用 `<= 1`，永远不会因搜索把 64 容量队列塞满而返回 false；若 `w.Post` 仍返回 false 表示窗口关闭或队列满，立即停止搜索标记 `searching=false`，安全退出）；
   - 每批最多扫描 `BatchLines` 行（默认 128）读取 `src.At`，批与批之间回到消息循环；测试用 `GetCurrentThreadId` 断言所有 `At` 读取线程均为 UI 线程。
2. **有界 `BoundedLogSource` 初始后台搜索**（传入 `w != nil` 时）：
   - 启动 **1 个**后台 worker goroutine（`ActiveWorkers` 原子计数暴露当前在途 worker 数）；
   - worker 每轮只通过 `BoundedLogSource` 自身的 RWMutex 快照方法 `snapshotFromLineID` 复制 `<= BatchLines` 个字符串头与行 ID 到**自有 `texts`/`ids` 切片**中，随后匹配阶段只读取这些**不可变、自有所有权的切片**，绝不读取可变 `TextView`/`Frame`/HWND 或外部可变 `LogSource`；
   - 结果通过 `w.Post` 回传 UI 线程执行 `applyWorkerBatch`，并通过容量 1 的缓冲 channel `ack` 通知 worker `keepGoing`：worker 等待 ack 时同时 `select { case <-ctx.Done(): case <-w.Done(): }`，且只发一次 `Post` 再等 ack。若窗口队列暂满，后台只重试投递，取消或关窗即可终止等待。外部日志源始终在 UI 线程读取。
3. **守卫与淘汰/旧结果丢弃**：UI 合并前依次检查：
   - `t.gen == msg.gen`（搜索代次：`SetSearch`/`CancelSearch`/`ClearSearch`/源重置重启都会 `gen++`，旧 `w.Post` 闭包发现 `t.batchGen == g` 不等或 `t.gen != g` 立即空操作返回，不改动新搜索的 `batchQueued` 标记）；
   - `t.epoch == msg.epoch`（视图源 epoch：换源 `SetSource`、源切换递增）；
   - `t.query == msg.query` 与 `src == msg.src`；
   - 源 `Generation()` 与快照时 `srcGen` 相等（`BoundedLogSource.Reset()` 后 worker 自己也会检测到 `srcGen` 变化自行退出）；
   - `select { case <-w.Done(): return false; default: }` 窗口存活检查；
   - 合并时按当前 `LineID` 重新查行下标，已淘汰的行直接丢弃，绝不写入已经属于新数据的下标。
4. **窗口关闭与取消后任务退出**：
   - 窗口销毁时 `w.Done()` 关闭：正在 `select` 等待 ack 的 worker 立即返回，即使 `w.Post` 的闭包因窗口销毁被 `drain` 丢弃也不会永久挂起 worker；
   - `CancelSearch()`/`SetSearch` 取消 `context`，worker 每批检查 `ctx.Err()`，纯扫描函数 `runSearchBatch` 每 4 行检查一次 `ctx.Err()`，即使单个 1 MiB 行分段扫描也在行/窗口间及时返回；
   - 测试实测：显式 `CancelSearch`、快速换查询、换源、`Reset()` 后均在 10 秒边界内收敛，且额外泵 30ms 后旧回调不修改结果；**不调用 CancelSearch 直接关闭目标窗口**（用 keeper 窗口维持泵），后台 worker 也自动在 10 秒内退出到 `ActiveWorkers == 0`（实测约 0.4 秒内全部退出）。

---

## 5. 选区输出：短复制字节上限与 `io.Writer` 分块流式写出

- **不改旧合约**：`LogView.SelectedText(src)` 与 `DiffView.SelectedText()` 源码和测试均未改。
- **短选择内存复制**：`TextView.SelectedTextBounded(src, maxBytes)` 在 `maxBytes <= 0` 时使用 `DefaultShortCopyMaxBytes`（**256 KiB**）。按行拼接（行间 `\n`，与 `LogView` 一致），达到 `maxBytes` 立即停止，截断点在 UTF-8 rune 起始字节上，返回 `(text, truncated bool)`，`int64(len(text)) <= maxBytes`。内部用 Go 内建 `append([]byte, s...)` 直接追加字符串字节，不为每行额外生成 `[]byte` 中间拷贝。
- **大选区 `io.Writer` 分块写出**：`WriteSelectionTo(ctx, dst, src, startRow, endRow, opt)` 与 `(*TextView).WriteSelectedTo(...)`：
  - 内存占用为 `O(ChunkBytes)`（默认 32 KiB，可配置最小 1 字节；只分配**一个**可复用 `make([]byte, chunk)` 缓冲循环拷贝行子切片），不构建整段选区字符串，因此百万行选区也能流式输出；
  - **短写处理**：`dst.Write` 返回 `n < len(p)` 且 `err == nil` 时循环写剩余字节直到写完；若返回 `n == 0, err == nil` 或 `n` 越界则返回 `io.ErrShortWrite`（测试用每次只收 7 字节/13 字节的短写 writer 验证最终输出与一次性正常写出逐字节相同）；
  - **错误即停**：`Write` 返回非 nil `err` 时立即停止后续行与后续块写入，返回 `(累计已被 dst 接收的字节数, 原始 err)`（测试 mock 在触发失败的调用之后 `callsAfterFail == 0` 且 `written == buf.Len()`）；
  - **取消**：支持 `ctx == nil`（视为 `Background`）或显式 `ctx`；每次写一行前、写每个块及每次短写重试前检查 `ctx.Err()`，取消时返回 `(已写出字节数, context.Canceled)`。

---

## 6. `examples/textviewer` 示例说明

文件：`examples/textviewer/main_windows.go`、`main_windows_test.go`（`TestMain` 为 `os.Exit(host.RunChecks(0, m.Run))`）。

- 仅用公开 API（`gfx`、`host`、`widget`）与标准库；`package main` 及其测试**不导入** `internal/win32`、`uitest`、`golang.org/x/sys/windows`（已通过 `TestWinUISourceGate` 与依赖枚举检查）。
- 窗口提供两组工具栏按钮：
  - 第 1 行：暂停/继续追加（内部 `time.AfterFunc` 只向 `w.Post` 投递回调、由 UI 线程执行生成与 `NotifySourceUpdated`，并带 `tickGen` 代次与 `w.Done()` 守卫防旧定时器复活；暂停立即失效定时器）、跟底/跳底、切换搜索词（`ERROR`/`WARN`/`中文关键字`/`INFO`）、切换大小写、上一处。
  - 第 2 行：下一处（或键盘 `F3`，`Shift+F3` 上一处）、选择当前页（行点击也可选择行；`Shift` 点击扩展）、分块写出选区（输出到带 23 字节短写的内存 `io.Writer`，处理短写）、模拟写失败（注入第 4 次写失败，验证即停与状态提示）。
  - 信息条实时显示保留行/上限、字节/预算、**淘汰行数**、**丢弃字节数**、暂停/跟底状态、缓存命中数和在途 worker 数。
- **运行方式**：
  - 正常交互：构建后运行 `examples/textviewer`（数据全部本地生成，不读真实日志文件、不碰系统剪贴板；`Ctrl+C`/Copy 钩子写入内存导出缓冲而非真实剪贴板）。
  - 私有桌面自检：`.\textviewer.exe -smoke`（内部 `host.RunChecks(30*time.Second, ...)`，关闭定时器走同步确定性自检并退出码 0；实测构建与 `-smoke` 退出码均为 `0`）。
- 自动化测试只用内存（无 `t.TempDir` 文件写入需求），验证定时连续追加、暂停期间 120ms 字节/行数不变、恢复按钮重新追加、超过 4000 行淘汰计数非零、Follow 与滚轮解除、搜索/大小写/Next/Prev、64 字节短复制截断、短写与正常输出一致、模拟写失败与取消。

---

## 7. 基准测试结果与波动（无硬编码耗时阈值）

基准全部使用固定视口离屏 DIB 帧和**预先构建好的源/行切片**，在 `b.ResetTimer()` 前完成构造与预热；计时不含 `Snapshot` 截图拷贝与测试数据构造。`widget` 基准由 `TestMain` 在隔离桌面运行，**不与其他组全量门禁并行**（按顺序执行）。

### 7.1 正式验收基准命令结果（`-benchtime=300ms`，`GOARCH=amd64` / `386`）

（下表数值直接取自正式验收日志 `accept-02-bench-amd64.log` 与 `accept-02-bench-386.log`：）

| 基准子项 | amd64 ns/op（B/op，allocs/op） | 386 ns/op（B/op，allocs/op） | 源访问与峰值容量指标 |
| --- | --- | --- | --- |
| `SteadyDraw/rows1000` | 2,674,236 ns（16,616 B，525 allocs） | 3,452,853 ns（12,888 B，525 allocs） | `src_at/op = 33`，源载荷 52,890 B，峰值行数 1,000 |
| `SteadyDraw/rows1000000` | 2,616,981 ns（16,616 B，525 allocs） | 3,404,274 ns（12,888 B，525 allocs） | `src_at/op = 33`（与 1000 行相同），源载荷 55,888,890 B，峰值行数 1,000,000 |
| `LongLineScroll`（1 MiB 单行） | 1,223,496 ns（**3,720 B**，144 allocs） | 1,494,610 ns（**2,835 B**，143 allocs） | 行字节 1,048,576，`src_at/op = 2`，最大可见切片 `137` B（指标记录值） |
| `BoundedAppend/cap1k_lines_bytes2MiB` | 491.8 ns（208 B，4 allocs） | 807.0 ns（208 B，4 allocs） | `src_at/op = 0`，峰值保留字节 43,834、行数 1,000（行数预算上限先到）；字节预算 2,097,152 |
| `BoundedAppend/cap20k_lines_bytes16MiB` | 568.0 ns（208 B，4 allocs） | 1,257 ns（208 B，4 allocs） | `src_at/op = 0`，峰值保留行 20,000（行数预算上限），峰值保留字节 876,336，字节预算 16,777,216 |
| `ColdSearch/lines10000`（大小写不敏感冷查找） | 483,392 ns（2,528 B，79 allocs） | 1,747,137 ns（1,896 B，79 allocs） | `src_lines_scanned/query` = 10,000，源行数 10,000 |
| `ColdSearch/lines200000` | 10,720,768 ns（50,016 B，1563 allocs） | 31,401,100 ns（37,512 B，1563 allocs） | `src_lines_scanned/query` = 200,000，源行数 200,000 |
| `HotNavigation/cached100`（缓存内 Next 热导航） | 98.54 ns（**0 B**，**0 allocs**） | 408.0 ns（**0 B**，**0 allocs**） | `src_at/op = 2`（外部源尾行长度 O(1) 探测），缓存容量 100 |
| `HotNavigation/cached500`（缓存内 Next 热导航） | 99.05 ns（**0 B**，**0 allocs**） | 336.4 ns（**0 B**，**0 allocs**） | `src_at/op = 2`，缓存容量 500 |

> 注：`BoundedAppend` 两项 `peak_retained_bytes` 为样本字符串长度约 44 B 时分别在 1000 行（行数上限先到）和 20,000 行（行数上限先到）下的实际驻留文本字节，字节预算上限分别为 2 MiB / 16 MiB（均满足 `<= MaxBytes` 且有大量余量）；另由测试 `TestP21BoundedSourceDualCapsTruncationAndMonotonicIDs` 用 30 B 定长行验证了纯字节预算先到时的精确淘汰（`MaxBytes=100` 恰好保留 3 行、淘汰 7 行）。
> `LongLineScroll` 基准预构建搜索 `"中文"` 在该 1 MiB 混合行上可命中达默认 `MaxMatches`（4096）上限的缓存规模，因此同时考验了多命中行缓存下横向滚动不整行分配的稳定性。

### 7.2 1 MiB 长行滚动优化的前后对比数据（自审修复证据）

自审基准首轮发现 `visMatches` 用 `delete` 清空 map 导致下一帧为 4096 命中行重新扩容切片，产生 **514,940 B/op、184 allocs/op**（约 503 KiB/帧）。改为保留 map 键、切片 `[:0]` 复用底层数组后：

| 指标 | 修复前 | 修复后 | 变化 |
| --- | --- | --- | --- |
| `BenchmarkP21LongLineScroll` `B/op`（amd64） | **514,940 B/op** | **约 3,544–3,720 B/op**（多次 300ms 测量值） | 降低约 **145 倍**，与 1 MiB 行长彻底解耦 |
| `allocs/op` | 184 allocs/op | 144 allocs/op（其余为固定小文本 GDI/Measure 调用常数分配） | 减少约 40 allocs/op，且不再按命中数重分配 |

### 7.3 `-count=5` 重复测量时间波动（amd64，`-benchtime=300ms`）

同机连续跑 5 次，统计各子项 `ns/op` 的 min / mean / max 与相对均值的 `(max-min)/mean` 振幅（仅作环境波动记录，不设硬编码机器阈值）：

| 基准子项 | min ns/op | mean ns/op | max ns/op | 振幅 `(max-min)/mean` |
| --- | --- | --- | --- | --- |
| `SteadyDraw/rows1000` | 2,623,522 | 2,785,716 | 3,008,576 | 13.8% |
| `SteadyDraw/rows1000000` | 2,564,962 | 2,986,888 | 3,338,176 | 25.9% |
| `LongLineScroll` | 1,111,970 | 1,166,619 | 1,270,037 | 13.5% |
| `BoundedAppend/cap1k_lines_bytes2MiB` | 474 | 495 | 512 | 7.8% |
| `BoundedAppend/cap20k_lines_bytes16MiB` | 456 | 520 | 564 | 20.9% |
| `ColdSearch/lines10000` | 431,331 | 452,360 | 489,488 | 12.9% |
| `ColdSearch/lines200000` | 8,991,859 | 9,664,830 | 10,793,600 | 18.6% |
| `HotNavigation/cached100` | 99 | 109 | 129 | 27.8%（绝对差 30 ns） |
| `HotNavigation/cached500` | 121 | 128 | 138 | 13.0% |

冷索引/首次搜索成本说明：冷搜索 `lines10000` 均值约 0.45 ms、`lines200000` 均值约 9.66 ms（每查询扫 10k/200k 行）；首次长行 `Draw` 若 `OffsetX` 跳变到远离上次 hint 的位置，需要一次从前缀 rune 扫描定位（纯 Go 无分配解码），随后横向平滑滚动由 hint 缓存接管只扫增量。冷启动平均分配在 `TestP21TextViewEviction...` 中记录（短行 Draw 与 1 MiB 行 Draw 分配次数同量级，1 MiB 行不更高）。

---

### 7.4 正式验收命令实测退出码与日志位置（`$logDir = D:\Builds\WinUI\P20-P22-339c204b\logs\P21`）

| 验收命令 | 真实退出码 | 日志文件 |
| --- | --- | --- |
| `go test -count=1 -run '^TestPublicReference$' ./uitest -args -write-public-reference` + `git diff -- docs/REFERENCE.md` | `0` / `0` | `accept-01-public-reference.log`、`accept-01-reference-diff.log`、`accept-01-02-exitcodes.txt` |
| 双架构定向 `go test -count=1 -v -run '^(TestP21\|TestLogView\|TestDiffView\|TestComputeDiff\|TestP15DiffView\|TestScroll\|TestPublicReference\|TestWinUISourceGate)' ./widget ./examples/textviewer ./uitest` | amd64 `0`、386 `0`（两架构均 `TestP21` 实跑 15 / 通过 15，`FAIL=0`） | `accept-02-targeted-amd64.log`、`accept-02-targeted-386.log` |
| 双架构基准 `go test -count=1 -run '^$' -bench '^BenchmarkP21' -benchmem -benchtime=300ms ./widget` | amd64 `0`、386 `0`（各输出 9 个叶子基准行） | `accept-02-bench-amd64.log`、`accept-02-bench-386.log` |
| `.\scripts\test-winui.ps1`（正式第 1 轮） | `0` | `accept-03-test-winui.log`、`accept-03-exitcode.txt`（双架构全量通过，`TestP21` 两架构合计 30 次运行 / 30 次通过） |
| 根目录 `go vet ./...` | `0` | `accept-04-root-go-vet.log` |
| `.\scripts\run-test-hidden.ps1 -run '^(TestUIIsolation\|TestUISpecGate\|TestWinUIModal\|TestAPIEnvBulk\|TestRowDetailModal\|TestDynamicDPI)'` | `0` | `accept-05-run-test-hidden.log` |
| `git diff --check` | `0` | `accept-06-git-diff-check.log`、`accept-04-06-and-whitelist.txt`（含受保护文件 0 改动审计） |
| 示例 `go build` 与 `-smoke`（私有桌面） | build `0`、smoke `0` | 构建与 `-smoke` 实测记录于本轮命令输出（临时 exe 在 `$logDir` 构建验证后已删除） |

另注：开发首轮过程中曾出现若干测试自身期望/变量类型写错及两处真实实现缺陷（worker 快照切片下标偏移、同一行多命中共享 `LineID` 导致游标回跳），全部在正式验收前修复并通过无缓存 `-count=1` 复验；开发中间失败输出保留在本会话运行记录中；正式验收日志（`accept-*`）与预检无缓存通过日志（`pre-accept-targeted-*.log`）均为最终代码的真实全绿退出码。本轮未跳过任何测试（Select-String -Pattern '^--- SKIP:' 计数为 0）。

---

## 8. 支持表、边界与未实测场景

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| `LogSource`、`LogView`、旧 `SelectedText`、DiffView 兼容 | ✅ 保持原样 | `logview_windows.go` 与既有测试零改动；既有定向与全量测试通过 |
| 有界源行/字节双上限、行追加、分块流式与 `Flush`、CRLF/孤立 CR/UTF-8 规则、超长截断可观察、行 ID 与代次 | ✅ 已交付并测试 | 全部切分位置性质测试与字节守恒/容量不变量测试 |
| `TextView` 只读等宽无折行、行号、水平/竖向滚动及滚动条拖动、高亮、Next/Prev、选区淘汰规则 | ✅ 已交付并测试 | 真实窗口键盘与鼠标消息、`WM_DPICHANGED` 合成 DPI（96/120/144/192）、浅深主题 |
| 1 千与 100 万行 `At` 比例与 1 MiB 单行不整行分配 | ✅ 已验证 | 稳态与滚动 `At` 均为 30 次；1 MiB 行 `B/op` ~3.5 KB、最大可见切片百字节级 |
| 字面量大小写选项、原始 UTF-8 字节坐标、跨块/跨行命中（行内字面量跨块尾行：尾行重扫覆盖尾行内命中） | ✅ 已交付 | **注意**：搜索为**行内字面量**匹配，不跨行匹配多行连续串（工单明确为“行内字面量搜索”）；“跨块命中”对分块输入指同一行被分到多个 `AppendChunk` 块时，行完整成行后才参与搜索，因此跨块拼接出的完整行内命中可正确找到（已在 CRLF/切分测试中验证完整行还原一致） |
| 外部 `LogSource` UI 有界批、后台 worker 只处理不可变快照、`Window.Post`/`Done` 取消与代次守卫 | ✅ 已交付并测试 | 换源/清空/改词/Reset/关窗旧结果不回写、任务退出 `ActiveWorkers=0` |
| 短选择字节上限与 `io.Writer` 流式分块、短写/错误/取消处理 | ✅ 已交付并测试 | 不改旧 `SelectedText` |
| 预热后 30 轮切换/开关/搜索取消 GDI 与 USER 净增长 ≤ 0、任务全部退出 | ✅ 已验证 | 实测 GDI `8 -> 8`、USER `3 -> 3`，`ActiveWorkers = 0` |
| 自动文件监控 / tail -f 真实日志文件读取、自动后台接管外部 `LogSource` 轮询 | ❌ 不在范围 | 工单明确勿引入文件监控服务；外部 `LogSource` 变更时机由调用方决定（追加后调用 `NotifySourceUpdated` 或显式 `SetSearch`） |
| 多行正则表达式、正则语法、语法高亮解析、跨行整段匹配 | ❌ 不在范围 | 仅行内字面量搜索与简单大小写折叠；命中高亮显示当前保留窗口内可见行命中 |
| Win7 SP1 实机、真实百万行外部文件磁盘 I/O 吞吐、真实第三方屏幕阅读器 | ❌ 未实机覆盖 | 纯 Go 实现零新 API/零 Win32 扩展依赖（仅使用标准 `gfx`/`host` 已有绘制），跨 `amd64`/`386` 编译与测试通过；Win7 实机需 XTLS/go-win7 工具链回归 |

## 9. P27 扩展：超长单行、字符选区、折行与按需文件入口

P27 在保留上述第 1–8 节默认行为的前提下增加可选能力。`TextView` 默认仍是无折行、
行选区的只读视图；不调用新方法时既有测试与调用方行为不变。

### 9.1 字节预算搜索与逻辑行跳转

- 搜索每回合仍有 `SearchOptions.BatchLines` 行数上限，默认按 **64 KiB** 源字节分批。
  余量无法覆盖下行匹配窗口时，下一批再读该行。对极长查询词，若单个匹配所需的
  重叠区已达到预算，窗口会扩大到重叠区再加一个字节。超长行用 `lineSearchSpansBudget` 分窗扫描，
  跨批通过现有 `scanByte`/`nextByte` 行内游标续查。窗口重叠覆盖跨窗匹配边界，
  非重叠、大小写折叠后的原始 UTF-8 字节位置与整行扫描一致。
- 后台 `BoundedLogSource` worker 与 UI 外部源批次都按同一字节预算让出消息线程；
  每批记录实际扫描字节数，供 P27 测试断言单批不超过预算。反向导航对超长前缀按窗口
  扫描并记住最近命中，只有确实跨过文档首尾才回绕。`MaxMatches` 达到上限时
  `Partial=true`，`CachedMatches` 永远只是缓存数量，不是未扫描完时的全局总数。
- 新增 `TextView.JumpToLine(line int) bool`（1 起算逻辑行，越界不改位置）与
  `TextView.CurrentMatchPosition(src) (line, column, ok)`（1 起算逻辑行/Unicode
  码点列）。OpsTool 只读弹窗 `largeTextView` 增加 Ctrl+G（复用原生查找 EDIT，
  IME/Enter/Esc 保持原路径），越界或非数字保留原滚动位置并反馈合法范围；状态栏
  显示当前命中行列与“已扫描行数/局部缓存”进度。Ctrl+F、F3、Shift+F3、Esc 及原生
  EDIT 的输入法组合继续由同一控件路径处理。
- 保留的失败/兼容验证：P21 的 MaxMatches 1/2/1024、15,000 空行、队列满、快速换词、
  取消、换源、关窗，以及 P25 的稀疏 `Next/Prev` 回绕都在双架构定向回归内。

### 9.2 字符选区与原始字节复制/保存

- `TextView.SetCharacterSelectionEnabled(true)` 显式选择加入字符选择（默认 false）；
  `SetCharacterSelection(anchorRow, anchorByte, activeRow, activeByte)` /
  `CharacterSelection()` 使用逻辑行稳定 `LineID`（源支持时）和原始 UTF-8 半开字节
  区间，字节偏移落在有效 rune 边界，反向选择保留 anchor/active 方向、复制按文档顺序。
  头部淘汰时按稳定行 ID 收缩，全部淘汰/代次变更/换源则清空，不落到错误行。
- `PointerDown(id, pt, shift)` / `PointerDrag(pt)` 支持真实鼠标点击与拖动：命中来自
  当前帧可视布局，中文/emoji/Tab 边界按物理字形宽度映射，行号区点击/拖动选择整逻辑
  行，跨行可选择空行；越出视口时按行/横向小步滚动。OpsTool 的 `DragPressView` 先
  判断竖向/横向滚动条再认领字符拖动，滚动条与选区互不抢占；行模式仍走原 `Click`。
- `CharacterRange(src)` 给出有序范围；`WriteCharacterRangeTo` 流式写出，
  `CharacterRangeTextBounded` 提供带 UTF-8 边界的短复制上限；`TextView` 的
  `SelectedTextBounded` / `WriteSelectedTo` 在字符选区激活时自动走该路径，否则保持
  原有行模式（默认 LF 连接）。源可实现可选 `TextRangeWriter` 保留原始
  CRLF/LF、末尾空行及多段消息间的换行；`cmd/opstool.largeTextSource` 已实现，
  OpsTool 的字符复制/导出因此逐字节保留原始终结符。P25 行选区与全量复制契约不变。

### 9.3 软折行与视口惰性布局

- `SetWrap(bool)` / `WrapEnabled()` 切换软折行，默认关。折行按 rune 宽度（Tab 4 格、
  CJK/emoji 等宽规则）切片，不写回或修改 `LogSource` 原文；行号、搜索、命中行列、
  字符选区与 `JumpToLine` 全部按逻辑行。关/开折行、宽度和 DPI 变化保留逻辑行锚点，
  字符选区/命中按稳定身份重解析；`SetWrap` 关闭时保存逻辑行锚点并在重新开启时恢复
  （非折行视口无法把末行置于顶部时只要求锚点仍可见）。
- 布局只从当前逻辑行/顶部字节偏移开始，按视口行数惰性解码所需视觉片段，视觉行切片
  上限为可见行数，不构建全文件视觉行表；16 MiB 单行固定视口的 Draw 仅扫描视口宽度
  所需的约 1.3 KiB 折行字节（见 9.6）。折行模式禁用横向滚动与水平滚动条；滚轮/上下
  键/翻页在折行内按视觉行推进，上滚优先使用有界锚点历史。搜索跳转或尺寸变化后，
  没有历史时按视口宽度向前回读。End 和跟底从末尾反推一屏，包含最后一个字符。

### 9.4 `examples/textviewer` 本地文件按需入口

- 工具栏明确增加“打开本地文本…”按钮（经 `host.Window.ChooseFile` 由用户主动选择，
  不访问真实日志路径或默认目录；测试注入选择回调）。也可由“关闭本地文件”返回本地
  生成日志。示例文件视图只使用公开运行时 API 与标准库。
- `fileTextSource` 用单个可取消后台任务打开文件、建立稀疏索引和读取页面。每页最多
  64 行，累计达到 2 MiB 时在行尾提前分页。单行超过 8 MiB 或索引超过 1,048,576 页时
  明确报错。缓存最多保留 6 页、16 MiB 原文，同时最多排队 6 页。以上限额仅用于文件示例。
  `At(row)` 在 UI 线程只读缓存或返回
  “正在按需读取分页”占位并调度一次页面加载，加载完成回调经 `Window.Post` 重绘。
  初始 `Len()` 在索引完成前为 0，UI 不阻塞。
- 规则与现有文本一致：UTF-8 跨块校验、NUL 按二进制拒绝、非法 UTF-8 报错、CRLF/LF/
  孤立 CR 分行、文件末尾换行产生末尾空行；全部文件偏移使用 int64，行数/页索引在
  386 上检查整数范围。读取前后校验路径同一文件、大小与 mtime；文件被截短、改写或
  替换时页面读取返回变化错误，示例关闭旧源并显示失败，不呈现错位页。
- 空文件、非法 UTF-8、NUL、真实 1,169,671 字节含 512 KiB 单行的 11 页夹具、截短、
  原地替换、30 轮打开/取消/关闭/重开均测试；每轮 `Close` 先取消并立即关闭文件句柄，
  再等待后台退出，测试随后 `os.Remove` 必须成功；GDI/USER 净增长 ≤0（进程句柄读数
  另记，含 Go runtime 线程池，不作为文件泄漏门禁）。
- 文件按需视图支持本地只读查看、软折行、滚动和行选择。每帧首次缺页时请求一页，
  避免按占位文字的高度预取多页长行。全文搜索和复制导出按钮
  保持保守提示，不把未加载占位行当作搜索结果或导出内容。OpsTool 三个只读入口仍
  使用已冻结的 `largeTextSource`，完整搜索/复制/导出可用；按需文件能力未扩展到其它
  业务模块。

### 9.5 OpsTool 三个只读入口的新交互

- SQL 单元格、执行消息、API 响应弹窗默认启用 `TextView` 字符选择；新增底部
  “字符选择:开/关”“自动折行:关/开”“跳转行 (Ctrl+G)”按钮。字符选择和原始字节
  导出走 `largeTextSource.WriteTextRange`；未启用字符选择时行选择保持旧 LF 拼接。
- 查找状态文案始终区分“仅缓存/缓存不完整”和完整结果，并显示当前命中 `第 X 行第 Y 列`
  与已扫描行数；`Copy` 字符/行/全部继续遵守 4 MiB 限制和原错误反馈，API 截断正文
  的“仅限截断预览”范围语义保持不变。
- P27 测试覆盖三条入口的字符模式、折行切换、跳转行、状态栏局部缓存文案、真实
  Ctrl+G/Enter 消息、Ctrl+F、真实鼠标拖动、原始 CRLF/多段消息字符复制保存；
  P25 原有快照、二进制拒绝、原子导出、取消重开和 90 次生命周期句柄回归继续执行。

### 9.6 P27 测试、基准与实测记录（本机）

环境：Windows 隔离桌面，`go1.26.1`、`CGO_ENABLED=0`、`GOWORK=off`；同一机器
Intel i7-12700H。正式双架构命令与日志保存在
`D:\Builds\WinUI\P26-P28-ffb7e66c\logs\P27`。

新增测试：
- `widget`: `TestP27ChunkedLineFixtures`（1/8/32 MiB 单行 JSON/XML/SQL/中文 UTF-8，
  稀疏命中与跨 64 KiB 窗口匹配、大小写折叠原始字节位置对比、非重叠密集命中）、
  `TestP27ChunkBoundaryCrossMatchesNonOverlapAndCaseFold`、
  `TestP27SearchBudgetLongLineEmptyLinesCapsAndNavigation`（15,000 空行 + 4 MiB 行、
  MaxMatches 1/2/1024、`JumpToLine`/位置、反向跨批回填与边界回绕）、
  `TestP27LongLineWorkerYieldsAndCancels`、
  `TestP27CharacterSelectionRangesCopyAndEviction`、
  `TestP27CharacterPointerDragWrapGutterAndTabs`、
  `TestP27WrapLazyLayoutLogicalAnchorSearchAndJump`、
  `TestP27FixedViewportAllocationsNotProportionalToTotal`。
- `examples/textviewer`: `TestP27FileSourceEmptyInvalidBinaryAndLongLine`、
  `TestP27FileThirtyRoundCloseCancelAndReopen`、`TestP27ExampleOpenFileButtonOnDemand`。
- `cmd/opstool`: `TestP27LargeTextRawCharacterRangesCopyAndSave`、
  `TestP27LargeTextViewGotoStatusWrapCharacterState`、
  `TestP27PartialSearchStatusNeverReportsCachedAsGlobal`、
  `TestP27ThreeRoutesUseNewViewerControls`。

新增基准（`./widget`）：`BenchmarkP27ChunkedLineSearch`（1/8/32 MiB ASCII 与 8 MiB
中文不区分大小写）、`BenchmarkP27WrappedViewport`、`BenchmarkP27CharacterRangeCopy`、
`BenchmarkP27PointerLookup`。基准在计时前构建夹具并预热；报告 `batches/op`、
`max-batch-bytes`、`wrap-bytes/op`、`visual-rows/op` 与标准 `ns/op,B/op,allocs/op`。

自审实测（amd64 代表性值）：64 KiB 单批扫描 1/8/32 MiB ASCII 单行分别约 17/129/513
批、最大批 65536 字节、约 16 B/1 alloc/op；8 MiB 中文不区分大小写最大批 65534 字节；
16 MiB 单行折行固定视口 `wrap-bytes/op≈1274`、视觉行 16 行；指针字形查表约 70 ns/op、
0 alloc；固定视口 Draw 在源总量 1,000 与 1,000,000 行时均为 334 allocs/op、21 次
`At`/帧（总量无关）。真实文件夹具 1,169,671 字节、641 逻辑行、11 页（每页 64 行），
缓存峰值 6 页/387,840 字节，未整文件驻留；空/非法/NUL/截短/替换均按错误关闭，30 轮
取消/关闭/重开后文件均可立即移除，GDI/USER 净增长 ≤0（最终双架构日志 GDI 1→1、
USER 1→1），进程句柄含 Go 线程池另记。
初次失败保留在 `logs/P27`，例如 `c-p27-stdout.log` 的原始区间/查询夹具失败随后修正；
不设绝对耗时阈值，门禁使用批字节上限、缓存页/字节上限、匹配位置、像素/文本等价和
句柄净增长。
