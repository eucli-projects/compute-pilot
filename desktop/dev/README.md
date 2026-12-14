> 归属：[桌面客户端说明](../README.md)

# dev：本机开发输出配置

用于按本机需要重定向 Rust 编译目录与发版装配输出目录。

## 文件说明

- `dev.example.json`：提交到仓库的示例模板。
- `dev.local.json`：本机生效配置（已被 `.gitignore` 忽略，不进入正式产物）。

## 配置项（`outputs`）

| 项 | 作用 | 默认值 |
| --- | --- | --- |
| `outputs.rustTargetDir` | Rust / Tauri 编译输出目录 | `src-tauri/target` |
| `outputs.packageOutDir` | 发版 ZIP 输出目录 | `.tmp/dist-v5-apps` |
| `outputs.packageStageDir` | 发版暂存目录 | `dist-app/v5-windows` |
