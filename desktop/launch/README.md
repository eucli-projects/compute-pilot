> 归属：[桌面客户端说明](../README.md)

# launch：本地多实例启动配置

用于在同一台机器上隔离运行多个桌面实例或自定义开发服务器端口。

## 文件说明

- `launch.example.json`：提交到仓库的示例模板。
- `launch.local.json`：本机生效配置（已被 `.gitignore` 忽略，不进入正式产物）。

## 配置项

| 项 | 作用 | 默认值 |
| --- | --- | --- |
| `instance` | 实例名，追加到单实例标识后实现隔离 | 默认标识 |
| `dataDir` | 隔离实例根目录（绝对路径），承载 `data` 与 `webview2` | 程序本体同级目录 |
| `devServerPort` | Vite 前端开发服务器端口 | `1448` |
