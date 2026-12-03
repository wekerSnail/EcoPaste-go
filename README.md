# EcoPaste Go

使用 [MyGo](https://github.com/egoist/mygo) 原生 UI 重写的 [EcoPaste](https://github.com/EcoPasteHub/EcoPaste)。

界面与交互尽量对齐 EcoPaste，但整个桌面端不再使用 Tauri + WebView：窗口由 Go 直接绘制到 GPU，
应用是单个约 15 MB 的可执行文件，启动快、内存占用低。

## 功能

- 自动采集文本、HTML、RTF、图片与文件，按内容哈希去重并记录来源应用
- 链接 / 邮箱 / 颜色 / 路径等文本子类型识别
- 搜索、全部 / 收藏 / 文本 / 图片 / 文件 / 自定义分组筛选、分页加载
- 收藏、置顶、备注、移动分组、右键菜单、删除确认、清空历史
- 粘贴、纯文本粘贴、复制、文件按路径粘贴、图片另存、打开链接、定位文件
- 空格预览窗口，Alt+C 全局唤起，Alt+X 打开偏好设置
- 快捷键支持直接按键录制、清除绑定，并可选择接管 Win+V 替代系统剪贴板面板
- 键盘操作：Enter 粘贴、Ctrl+1-0 快速粘贴、Ctrl+F/D/T/M/Q/P/K、方向键切换分类等
- 偏好设置（通用 / 外观 / 剪切板 / 快捷键 / 存储 / 关于）、浅色 / 深色 / 跟随系统、中英文
- 首次启动引导、托盘菜单、开机自启、单实例、历史保留策略（保留期 / 最大条数）
- 偏好设置 → 存储：占用分布环形图与分类明细，支持按类型清理、压缩数据库（VACUUM）与容量上限自动清理
- 数据备份与恢复：导出 / 导入剪贴板历史、图片、原始格式与设置
- 托盘支持打开剪贴板、偏好设置、暂停 / 恢复监听、开源地址、版本、重启与退出

## 技术栈

- [MyGo](https://github.com/egoist/mygo) v0.10：GPU 原生 UI、窗口、托盘、全局快捷键、剪贴板
- Go 1.27
- SQLite（[modernc.org/sqlite](https://modernc.org/sqlite)，纯 Go，无 cgo）

## 开发与构建

需要 Go 1.27 或更高版本。

```sh
# 开发运行（热重载）
go tool mygo dev

# 运行测试
go test ./...

# 打包（Windows 下生成 exe 与 NSIS 安装包）
go tool mygo build
```

产物位于 `build/windows-amd64/`。

## 数据目录

- Windows：`%AppData%\EcoPasteGo`
- macOS：`~/Library/Application Support/EcoPasteGo`

历史记录、图片缓存与 `settings.json` 全部保存在本地，不会上传。

## 说明

- 本项目是 EcoPaste 的 Go / MyGo 重写版本，与 EcoPaste 官方无隶属关系
- 界面设计、图标资产与功能定义来自 EcoPaste，遵循 Apache-2.0 协议
- 尚未实现：自动更新、拖拽拖出、复制提示音、悬停自动预览

## 致谢

首先要感谢 [EcoPaste](https://github.com/EcoPasteHub/EcoPaste) 的作者与社区。本项目的产品设计、
界面布局、图标资产和多数交互细节都来自这个优秀的开源项目；这里只是把 Tauri + WebView 的
实现换成 Go 与 MyGo 原生 UI，功能定义仍以 EcoPaste 为准。没有 EcoPaste，就没有 EcoPaste Go。

也感谢 [MyGo](https://github.com/egoist/mygo) 提供的原生 UI 框架，以及
[modernc.org/sqlite](https://modernc.org/sqlite) 提供的纯 Go SQLite 驱动。

## 许可

[Apache-2.0](./LICENSE)
