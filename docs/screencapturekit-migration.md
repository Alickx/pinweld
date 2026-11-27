# 屏幕采集迁移：CGDisplayCreateImage → ScreenCaptureKit

生产路径已接入 ScreenCaptureKit（SCK）。下面先记录当前行为和验收方法，再保留迁移前的交接方案供对照。

## 当前实现

- macOS 14+ 使用 `SCScreenshotManager`；通过运行时类和方法判断是否可用。无 cgo、无需 Swift 编译产物。
- `CaptureAll` 每轮仅取一次 `SCShareableContent`，通过 `displayID` 匹配，同一批并行采集并按原显示器顺序返回。图像宽高取 `SCDisplay` 的点数乘 `SCContentFilter.pointPixelScale`，可返回 Retina 像素。
- 只设置采集宽高和隐藏光标，保留系统默认色彩空间与动态范围。共享的 CoreGraphics 转换输出 8 位 sRGB RGBA，不做整图压暗。探针中右下角一个点从 `(48, 96, 132)` 变为 `(67, 130, 180)`；这是局部采样，不能用来推定全屏色差或哪条路径更接近肉眼。
- 使用 purego 自带的 `objc.NewBlock`。回调在返回前保留结果，采集协程负责释放；超时后迟到的结果由回调释放。Objective-C 对象的自动释放池限定在采集线程。
- 整批开始前用 `CGPreflightScreenCaptureAccess` 静默检查，未获授权不进入 SCK 或逐屏抓取，只显示一份 App 引导。SCK 的 `SCStreamErrorDomain/SCStreamErrorUserDeclined` 仍会处理预检后发生的拒绝，不回退重试。其他失败在权限仍有效且旧接口可用时整批回退，避免跨屏截图混用两条路径。SDK 将旧接口标为 macOS 14.4 弃用、15.0 起不可用，回退依赖实际运行时符号与返回结果。
- 历史诊断中，多份构建共用 App 标识但临时签名哈希不同。系统日志确认过两份副本分别触发提示，以及设置已允许但进程签名不匹配。正式包是 `Snipaste MyGo.app`（`dev.snipaste.mygo.app`），通过单实例锁避免新版本副本同时运行。授权引导显示当前的 App 路径；重编后可能仍需按本次签名重新授权。macOS 自身的隐私提醒由系统管理。

## 真实设备验收

为运行命令的终端打开「屏幕录制」权限，重启终端后执行：

```sh
SNIPASTE_TEST_LIVE_CAPTURE=1 CGO_ENABLED=0 go test -count=1 -v ./internal/screen -run TestLiveScreenCaptureKit
```

该测试在预检通过后直接调用 SCK，避免把成功回退当作迁移通过。它连续抓取三轮整屏和一张单屏图，检查显示器顺序、图像尺寸与中心像素的不透明度。普通单元测试包含预检拒绝、SCK 权限错误分类、回调、超时后的引用释放与混合倍率数据。

- 用实际打包的 App 重复授权拒绝、允许、重启、快捷键截图流程，同时确认命令行运行。
- 在单屏和物理多屏（不同缩放）验证轮廓对齐、跨屏框选与 PNG 像素尺寸。
- 使用静止桌面、无动画窗口，以同一 sRGB 口径对照 SCK、CG 和系统自带截图；分别检查窗口内容、裸露壁纸和半透明界面。另测 HDR 内容，确认导出的 SDR 图没有明显异常。

## 迁移前交接方案

### 当时的实现

- 采集入口：`internal/screen/screen_darwin.go`
  - `Capture(Display) (*image.RGBA, error)`：`CGDisplayCreateImage` 取 `CGImage`，
    再用 `CGBitmapContextCreate` + `CGContextDrawImage` 转成 RGBA。
  - `CaptureAll()`：`Displays()` 之后每个显示器一个 goroutine，结果按显示器顺序返回。
  - 像素转换这一段与采集方式无关，迁移后可以原样保留。
- 权限：`Authorized()`/`RequestAccess()` 走 `CGPreflightScreenCaptureAccess` /
  `CGRequestScreenCaptureAccess`；SCK 与它同属“屏幕录制”TCC 类别，权限流程不用重写。
- 纯 Go、无 cgo：ObjC/CoreFoundation 通过 `internal/bridge`（purego）调用。
- `CGDisplayCreateImage` 在 SDK 中标记为 macOS 14.4 弃用、15.0 起不可用，本机探针（macOS 27.2.1）仍可调用，
  所以迁移可以按“新旧并存 + 运行时选择”的方式落地，不必一次性删旧路径。

## 方案

### 首选：SCScreenshotManager（macOS 14+）

`+[SCScreenshotManager captureImageWithFilter:configuration:completionHandler:]`
一次返回一张 `CGImage`，正好对上现在的 `Capture` 返回类型：

1. `SCShareableContent` 拿到显示器列表（按 `SCDisplay.displayID` 与
   `screen.Display.ID` 对应）。
2. 每个显示器建 `SCContentFilter`（display + 空的窗口排除列表）和
   `SCStreamConfiguration`：
   - `width`/`height` 用显示器像素尺寸，保持现有 `Scale` 语义；
   - `showsCursor = NO`（现在的 CG 路径不含光标）；
   - 色彩空间与现在一致（sRGB），或确认 SCK 默认输出后再决定是否设置。
3. 回调里拿 `CGImage`，走现有 RGBA 转换。

### 回退顺序

1. `SCScreenshotManager`（14+）
2. `SCStream` 抓一帧（12.3+）——只在需要支持 12/13 时才做，成本高（CMSampleBuffer、
   CVPixelBuffer），不建议第一轮实现。
3. `CGDisplayCreateImage`：符号仍存在且 SCK 失败时使用，记一条日志。

### 主要未知：block 桥接

SCK 的入口全是 completion handler（block）。无 cgo 下要自己构造 block literal：
`isa = _NSConcreteGlobalBlock`/`_NSConcreteStackBlock`、flags、invoke、descriptor，
invoke 用 `purego.NewCallback`（v0.11.1 的 darwin 实现已有）。要点：

- Go 侧用一个 `sync.Map` 把请求 ID 映射到 channel/结果，block 里只放 uintptr ID，
  不要把 Go 指针写进 C 内存。
- 回调可能不在主线程、可能在 block 返回后到达；用 channel 等待，并保证 block
  内存在回调前有效（必要时实现 copy/dispose）。
- `+[SCShareableContent getShareableContentWithCompletionHandler:]` 也是 block，
  同样需要这个桥。先把桥做成一个可复用的小工具（比如
  `internal/bridge/block.go`，或 screen 包内私有）。

## 落地步骤

0. **可行性探针（先做，不改生产代码）**
   - 写一个 `go run` 小程序（purego + bridge），只做：
     `getShareableContent` → 打印显示器 `displayID`/尺寸 → 对主屏
     `captureImageWithFilter` → 保存 PNG。
   - 验证：block 回调能收到、返回的 `CGImage` 尺寸与 `Displays()` 一致、
     像素与 `CGDisplayCreateImage` 同屏同点抽样一致（颜色/方向/缩放）。
   - 同时验证：无权限时的错误路径（应映射到 `ErrDenied`）。
1. 封装 block 工具，放在 `internal/bridge` 或 `internal/screen` 内部；附单元测试
   （能测的部分：block 内存布局构造、ID 映射并发安全）。
2. 在 `internal/screen` 增加 `screencapturekit_darwin.go`：
   `captureSC(d Display) (*image.RGBA, error)`，复用现有 RGBA 转换；
   运行时按“SCK 可用且成功 → 否则 CG”选择。
3. `CaptureAll` 保持“按显示器顺序返回”的契约；SCK 的 shareable content 每轮只取一次，
   不要在每屏 goroutine 里各取一次。
4. 保持 `Authorized`/`RequestAccess` 不变；确认 SCK 失败时能被判定为权限问题而不是
   当成普通错误弹“截图失败”。
5. 文档：README 的运行要求（若最低系统版本变化）、`docs/PROGRESS.md` 记录取舍。

## 验证

```sh
CGO_ENABLED=0 go test ./...
go test -race ./...
go vet ./...
go vet -tags e2e ./...
python3 scripts/qa_history.py          # 真实输入链路；会改 docs/history.png，跑完还原
go test -tags docs -run TestRenderDocs .   # docs/*.png 应无变化
```

补充手工验证：

- 单屏 / 双屏（不同缩放）各截一次，与旧路径逐点抽样对比；
- 全屏 app、有菜单栏/Dock、有光标在屏幕上的情况；
- 权限被拒 → 允许 → app 重启后的流程；
- 打包后的 app（`go tool mygo build`）也能采集：SCK 在无 bundle 与有 bundle 下
  的行为要分别确认。

## 约束

- 不引入 cgo；不引入第三方 Swift/ObjC 编译产物。
- 不改导出的 `screen` API（`Displays`/`Capture`/`CaptureAll`/`Authorized` 等）。
- 旧路径在确认 SCK 稳定前保留；删除是单独一步。
- 发现的问题记下来另开一轮，不在迁移里顺手改别的。
