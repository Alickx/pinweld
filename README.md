# Snipaste（MyGo 复刻版）

用 [MyGo](https://github.com/egoist/mygo) 复刻 [Snipaste](https://zh.snipaste.com/) 的截图/贴图工具：
纯 Go，原生 GPU 界面（`ui` 包），单文件可执行程序，目前只做 macOS。

![截图界面](docs/screenshot.png)

悬停高亮窗口；缩进窗口里再悬停，会高亮里面的控件，单击就选中它：

![窗口与控件拾取](docs/window-hover.png)

一次拖动可以跨过两块屏幕，导出的是一张完整的图：

![跨屏框选](docs/cross-display.png)

> 这三张图由 `docs_render_test.go` 用 App 自己的绘制代码画在合成的桌面上：
> `go test -tags docs -run TestRenderDocs .`，与真实截图只差背景里的内容。

## 功能

**截图（冻结屏幕）**

- 全局快捷键 `⌘⇧A` 或菜单「文件 → 截图」：抓取每个显示器的像素，在每块屏幕上铺一层冻结画面（`Panel` 窗口，压过所有 App、所有桌面/Space，且不激活原 App）。
- **拖动框选区域**；不按鼠标时，光标下的窗口会被高亮（取「最前 App 的最小窗口」，避开透明浮层），**单击即选中整个窗口**。
- **控件级识别**：窗口里再往细分，用 macOS 的辅助功能接口（`AXUIElementCopyElementAtPosition`）找到光标下的按钮、输入框、文字、列表项，高亮它并显示「按钮 保存」这样的说明，单击选中的是控件而不是整窗。需要「辅助功能」权限：菜单「文件 → 控件级识别」或设置里可开启并去授权；没授权时安静地退回整窗拾取。
- **跨屏一次框选**：选区是一块屏幕坐标里的区域，所有显示器的截图窗口共享它。从一块屏幕拖到另一块，两块屏幕上的画面同步显示同一选区；四角/四边把手、键盘移动、尺寸标签照常。导出时把各显示器上的那部分像素按屏幕位置拼成一张图（同倍率时逐像素拷贝，混合 Retina/非 Retina 时重采样对齐）。
- 四角与四边把手调整选区、选区内部拖动移动；方向键扩选（`⇧` 一次 10 点），`⌘` + 方向键整体移动。
- 拖动时按 `⇧` 画正方形、按 `⌥` 以按下点为中心向外扩；拖把手时按 `⇧` 保持原选区宽高比。
- 十字参考线、像素级放大镜（8×，显示光标所在像素的十六进制颜色与坐标）、选区尺寸（点与像素两行）。
- 截图时逐像素与屏幕对齐：窗口被系统挤到菜单栏下方时自动补偿偏移，导出即所见。

**标注**（同一套绘制代码画在屏幕上，也画进导出的图片）

| 工具 | 键 | 工具 | 键 |
| --- | --- | --- | --- |
| 选择（移动/旋转已有标注） | `Esc` | 文字（可换行、支持输入法） | `T` |
| 矩形（可圆角） | `R` | 马赛克（像素块取自原图） | `M` |
| 椭圆 | `O` | 序号徽章（1、2、3…） | `N` |
| 箭头 | `A` | 橡皮擦（点掉某一条标注） | `E` |
| 画笔 | `P` | 撤销 / 重做 | `⌘Z` / `⇧⌘Z` |
| 记号笔（半透明高亮） | `H` |  |  |

- **圆角矩形**：矩形的选项行里有「直角 / 圆角」两档，圆角半径 14 点（短边更短时取一半），画出来的角与导出一致。
- **旋转**：用「选择」工具时，鼠标移到一条标注上会出现它上方的圆形旋转把手，拖它绕中心旋转；也可以按住 `⌥` 直接拖动标注来转。按住 `⇧` 以 15° 为一步。文字、马赛克、序号都会跟着转（画的时候用 `ui.Rotation` 变换，命中测试反向旋转）。
- **吸附与对齐参考线**：拖动选区、缩放选区、画矩形/椭圆/箭头、移动标注时，边缘与中心会吸附到选区边界、其它标注的边缘/中心、显示器边缘，并画出洋红色的对齐线；工具栏的磁铁按钮可以关掉。
- 颜色 8 色、线宽 3 档、文字字号 3 档、马赛克块 3 档、圆角 2 档，标注被裁剪在选区内。
- 画完之后用「选择」工具**拖动已有标注即可移动它**；矩形/椭圆只认边框，所以拖选区内空白仍是移动选区。
- **双击文字标注**就地改字（清空则删除）；双击别处仍是「复制并退出」。
- `C` 复制光标处颜色（`#RRGGBB`）。
- **工具栏**：Lucide 图标（ISC 许可，路径数据内嵌在 `icons.go`），悬停有快捷键提示，分组分隔线、圆角浮层、阴影；第二行是该工具的选项（颜色、线宽/字号/马赛克块、圆角、吸附）。
- **`⌘R` / 工具栏「识别」→ 文字识别**：用系统自带的 Vision 框架（`VNRecognizeTextRequest`）读选区里的文字，中文/繁中/英文/日文/韩文，结果按阅读顺序拼好直接进剪贴板，底部提示识别了多少行（截图窗口不会关，图片还能继续复制/保存/贴图）。
- **识别表格**：同一行的字按列聚成格子，用制表符分开（TSV）；空着的格子留空位，粘进 Excel/Numbers 仍是原来的列。列是启发式判断：按行分组、按横坐标区间合并列，标题行不会被当成一列。

**输出**

- `Enter`、`⌘C`、双击选区、工具栏「复制」→ 以显示器像素分辨率放进剪贴板（Retina 2 倍即 2 倍像素；跨屏时按起始屏的倍率拼图），并交给系统，退出 App 也不丢。
- `⌘S` / 工具栏「保存」→ 另存 PNG（默认 `~/Screenshots` 或 `~/Pictures`）。
- `⌘T` / 工具栏「贴图」→ 选区变成桌面贴图窗口，出现在它原来的位置。
- `Esc` 分步退出：先退出工具、再退出选区、最后关掉截图。

**贴图窗口**

- 无边框、置顶、浮于所有 App 与桌面之上，可拖到任意位置。
- 滚轮缩放（0.1×–8×），`⌃` + 滚轮调整不透明度（0.2–1），`⌘0` 回到原始大小。
- 悬停时高亮边框；双击关闭；`Esc` / `⌘W` 关闭。
- 右键菜单：复制图片、保存图片、置顶开关、原始大小、放大、缩小、关闭。

**设置**

- 菜单「文件 → 设置…」（`⌘,`）：截图/贴图两个全局快捷键（按系统加速器写法，如 `CmdOrCtrl+Shift+A`、`F3`）、保存目录（可选目录或恢复默认）、控件级识别开关与「辅助功能」授权入口、恢复默认。
- 保存后立刻重注册全局快捷键；支持截图/贴图两个键互换，写错或冲突会就地报错（如 `unknown key "NotAKey"`），恢复原快捷键。设置写盘失败也会恢复，菜单与托盘显示同步更新。设置用原子替换写入 `PathUserData/prefs.json`。
- 截图历史可保留 20 / 100 / 500 张（默认 100）；选择 0 暂停记录新截图，已有图片仍可查看或清空。

**本地截图历史**

![截图历史](docs/history.png)

- 菜单「文件 → 截图历史…」（`⌘⇧H`）或托盘菜单打开；按时间倒序显示缩略图，支持鼠标和方向键选择。
- 成功复制、保存或贴图后，自动记录最终带标注的选区；取消截图或取消保存不记录。从历史再次使用图片不会重复增加记录。
- 查看原图预览、复制到剪贴板、再次贴到桌面、另存 PNG、删除单张；清空全部图片有确认步骤。
- 仅保存在本机 `PathUserData/history/`；容量上限 256 MiB（含缩略图），超限淘汰最旧图片。重启可恢复，暂停记录不会删除已有图片。
- 图片读写和解码在后台执行，快速切换选项或关闭窗口会拒绝过期结果。索引与图片完整写入后再发布记录，索引损坏会显示错误并保留原文件。

**其它**

- 菜单栏托盘图标（截图 / 粘贴为贴图 / 关闭所有贴图 / 设置… / 退出），应用菜单与「文件 / 编辑 / 窗口」菜单。
- `F3` 把剪贴板里的图片贴成贴图（Snipaste 的贴图快捷键）。
- 缺少「屏幕录制」权限时，用 `permissionflow` 直接把系统设置打开并引导拖入 App，授权后自动重启以生效。

## 运行

需要 Go 1.27+（本仓库 `go.mod` 声明）。

```sh
go run .                       # 直接跑（终端窗口需要「屏幕录制」权限）
go tool mygo dev               # 热重载开发
go tool mygo build             # 打包出 build/darwin-arm64/Snipaste.app 与 dmg
go test ./...                  # 无窗口单元测试（几何、标注、吸附、跨屏拼图、OCR 排表、贴图尺寸）
go test -tags docs -run TestRenderDocs .  # 重画 docs/ 里的三张图
go test -race ./...             # 共享状态与本地历史并发读写
go tool mygo vet .              # MyGo 界面生命周期检查
python3 scripts/qa_history.py   # 真实原生窗口自动化，使用合成桌面与隔离的数据目录
```

首次截图需要授权：**系统设置 → 隐私与安全性 → 屏幕录制 → 允许 Snipaste**，然后重新打开 App。
（用 `go run .` 时权限属于运行它的终端。）

控件级识别另需 **系统设置 → 隐私与安全性 → 辅助功能**；App 里点「去授权…」会直接打开那一页，
授权后重启 App 生效。

开发辅助环境变量：

```sh
SNIPASTE_CAPTURE_ON_START=1 go run .   # 启动即截一次，方便看界面
SNIPASTE_DEMO=1 SNIPASTE_CAPTURE_ON_START=1 go run .  # 预置选区与每种标注各一个
SNIPASTE_HISTORY_ON_START=1 go run .  # 启动直接打开历史窗口
SNIPASTE_DATA_DIR=/tmp/snipaste-dev go run .  # 隔离开发时的设置与历史数据
```

`qa_history.py` 自动编译 `e2e` 测试版本，测试无效快捷键与成功保存设置、框选后复制/贴图、
历史重启恢复、预览、再次复制/贴图、删除和确认清空，并生成 `docs/history.png`。
只有 `e2e` 构建接受 `SNIPASTE_QA_FIXTURE`；正式 App 不包含这个输入或自动化 socket。
这套验收使用合成桌面，不代替真实屏幕录制权限、物理多屏和系统保存对话框的手工验收。

## 结构

```
main.go                 启动
app.go                  应用状态、菜单、托盘、全局快捷键、截图会话（多屏共享一个 editor）、权限引导
overlay.go              每块屏幕的截图窗口、共享的选区与标注状态、框选/把手/放大镜/十字线/旋转把手
toolbar.go              工具栏布局、绘制与点击（图标 + 悬停提示 + 选项行）
icons.go                Lucide 图标的路径数据与绘制
annot.go                标注模型、旋转/圆角的绘制、命中测试、撤销栈、马赛克栅格化
snap.go                 吸附：边/中心对齐、参考线
compose.go              跨屏拼图：按屏幕位置把各显示器的像素拼成一张
export.go               导出：离屏渲染选区、复制、保存、贴图
pin.go                  贴图窗口：缩放、透明度、右键菜单、复制/保存
settings.go             设置窗口与 prefs.json
history.go              原生历史窗口、异步预览与再次使用图片
internal/history/       有数量/容量上限的本地历史、缩略图、原子索引
internal/fileutil/      文件的完整写入与原子替换
recognize.go            文字识别（选区 → 剪贴板，表格成 TSV）
internal/ocr/           Vision 文字识别、按行列排表
internal/ax/            辅助功能接口（控件级识别的纯 Go 绑定）
internal/bridge/        objc_msgSend / CoreFoundation 的纯 Go 绑定（AppKit、Vision、AX 共用）
geom.go                 点/矩形、旋转、裁剪、缩放像素换算、箭头与椭圆
internal/screen/        屏幕捕获与窗口列表（macOS：纯 Go 调 CoreGraphics / CoreFoundation / objc_msgSend，无 cgo）
snipaste_test.go        无窗口测试
docs_render_test.go     用 App 的绘制代码生成 docs/ 图片（//go:build docs）
```

几个 MyGo 用法值得一看：

- **原生界面**：`ui.View` + `ui.Box(...).Draw(...)` 自绘全部内容；`HandleInput` 收指针与按键，`ui.Handle` 管理键盘焦点（文字标注时把焦点让给 `ui.TextArea`）。
- **一个编辑器、多个窗口**：`session` 里一份 `editor`（屏幕坐标的选区、标注、工具、参考线），每块屏幕的 `overlay` 都嵌同一个指针；一次拖动的移动事件只落在一个窗口上，但改的是共享状态，别的窗口 `Invalidate()` 跟上，所以跨屏框选就是普通的一次拖动。
- **图标**：`ui.ParsePath` 解析 Lucide 的 `d` 数据，`Painter.Transform` 缩放后 `StrokePath`，没有图片资源，任何倍率都清晰。
- **放大镜与马赛克**：`ui.Bitmap` + `Painter.ImageRegion`，`Bitmap.Pixelated()` 让放大镜成为硬边像素块。
- **导出**：`compose` 先在内存里拼出各屏像素（同倍率直接 `copy`，混合倍率双线性重采样），再交给 `ui.Render` 用同一套 `paintAnnots` 画标注，得到 Retina 分辨率的 `*image.RGBA`。
- **冻结屏幕**：`internal/screen` 用 `github.com/ebitengine/purego` 调 `CGDisplayCreateImage`，画进 sRGB `CGBitmapContext`，无需 cgo、无需 Swift。
- **窗口拾取**：`CGWindowListCopyWindowInfo` 走 CFArray/CFDictionary/CFNumber/CFString 读出每个窗口的 PID、标题、层级与 bounds；`NSWorkspace.frontmostApplication` 用 `objc_msgSend` 取得最前 App。截图窗口是 `Panel`，不会激活自己，所以「最前 App」始终是用户原来的 App。
- **控件拾取**：`internal/ax` 调 `AXUIElementCreateSystemWide` / `AXUIElementCopyElementAtPosition`，读 `AXRole`、`AXRoleDescription`、`AXTitle`、`AXPosition`、`AXSize`；查询放在后台 goroutine 里，并用 `AXUIElementSetMessagingTimeout` 限制卡住的 App 的等待，结果回到主线程才改画面。
- **文字识别**：`internal/bridge` 用纯 Go 调 `objc_msgSend`，`internal/ocr` 用 `VNImageRequestHandler` + `VNRecognizeTextRequest`（同步 `performRequests:error:`，不需要回调）把 `boundingBox` 读回来，按 y 分行、按 x 分列。
- **端到端测试**：`//go:build e2e` 引入 `plugins/automation`，可用 `mygo-automation` 真鼠标事件驱动整个截图流程（本项目的验收入口）。

## 与 Snipaste 的差距

- 控件级识别靠 macOS 的辅助功能树：原生控件很准，但网页、Electron 或自绘界面暴露得少，常常只能到窗口或整块区域（Snipaste 在 Windows 上用 UIA，覆盖更细）。
- 没有滚动截图（长截图）、录屏转 GIF、固定尺寸与比例预设。截图历史已支持基础本地图库；暂不支持搜索、收藏、标注源文件或再次编辑。
- 吸附是「边/中心」对齐到选区、标注和显示器边缘；没有等间距分布、智能参考线学习之类更复杂的布局辅助。
- 文字识别的表格列是启发式：合并单元格、跨列表头可能落到某一列，粘进表格软件后需要手动挪一下；不做版面还原（不输出 HTML/Excel）。
- 贴图窗口没有再编辑、取色、分组成面板或跨屏缩放同步。

当前开发与验收状态见 [docs/PROGRESS.md](docs/PROGRESS.md)。
