# PixelScope

Windows x64 原生悬浮屏幕取色工具，采用纯 Go（Win32 API）+ [BUI](https://github.com/ppmpreetham/BUI) 设置界面，专为调色、合成、3D 灯光与界面设计场景打造。

## 下载与安装

前往 [Releases](https://github.com/jlllaaa/PixelScope/releases/latest) 下载最新的 Windows x64 安装程序 `PixelScope-Setup-x64-*.exe` 安装即可（免管理员权限，自动创建桌面快捷方式，支持覆盖升级与卸载）。

安装后软件支持 **自动检查更新**：
- 启动 5 秒后在后台静默检查新版本；
- 托盘 / 悬浮条右键菜单及设置页均提供当前版本显示与手动「检查更新」；
- 自动读取环境变量及 Windows 系统代理，下载安装包并校验 SHA256 后静默覆盖升级并自动重启。

## 主要功能与默认手势

- **固定参考色 A（点）**：`Ctrl + Alt` + 左键单击（行首显示 `A`）
- **固定参考色 A（区域平均色）**：`Ctrl + Alt` + 左键拖动（行首显示 `A□`，拖动中按 `Esc` 取消）
- **固定采样位置 B（单点实时取色）**：`Shift + Alt` + 左键单击（锁定屏幕坐标并持续实时读取最新颜色，行首显示 `B·`）
- **固定采样区域 B（区域实时平均色）**：`Shift + Alt` + 左键拖动（锁定矩形区域并持续实时刷新区域平均色，行首显示 `B□`）
- **取消固定 B（恢复跟随鼠标）**：`Shift + Alt` + 右键单击，或右键菜单点「取消固定 B」
- **隐藏 / 显示悬浮条**：默认 `Shift + Alt + F10`（可自定义或清除）
- **悬浮条交互**：始终置顶，左键直接拖动；鼠标移入右上角显示图钉（锁定位置并开启鼠标穿透）、最小化（收进托盘）与关闭按钮。
- **数据显示**：左侧默认显示归一化 `R / G / B / Alpha`（可关闭），右侧默认显示 `HSV`，可切换 `HSVL / RGBA / 8-bit / 8-bit Hex / Log / Spotmeter`；小数位数 0–6 位可选（默认 3 位），文字颜色、加粗、底色不透明度及开机自启均可在设置中实时调整并保存。

## 从源码构建（Windows x64）

依赖：Go 1.24+、Inno Setup 6（打包安装程序）、以及与 EXE 同目录的 BUI v0.6.0 `bui_kit.dll`（来自 [BUI v0.6.0](https://github.com/ppmpreetham/BUI/archive/refs/tags/v0.6.0.zip) / BlenderUI 0.6.0 NuGet 包 `runtimes/win-x64/native`）。

```powershell
cd overlay/windows
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-s -w -H=windowsgui" -o ../../dist/PixelScope-Float.exe .
```

打包安装包与发布 Release 可参考 `scripts/release.ps1`。

## 许可证与第三方声明

设置界面使用了 [BUI v0.6.0](https://github.com/ppmpreetham/BUI)（GNU GPL v3.0），完整许可证与第三方声明见 `licenses/` 目录。
