# 自动快照备份（`community.tool.auto-snapshot`）

面向 [Reims-Go](https://github.com/Nwflower/Reims-Go) 的 L3 Sidecar 插件：在
macOS 虚拟机关机后自动创建还原点，并提供手动命令按需快照、查看快照列表。

## 功能

- **关机后自动快照**：虚拟机正常关机后，自动创建一份命名为
  `<前缀>-YYYYMMDD-HHMMSS` 的还原点（默认前缀 `auto`）。
- **手动命令**
  - `snapshot-now`：为指定虚拟机立即创建还原点。
  - `list`：列出指定虚拟机的全部还原点。
  - `status`：查看保留份数、命名前缀与自动快照开关。
- **保留提醒**：当本插件创建的自动快照数量超过设定份数时，弹出通知提醒
  手动清理。

## 权限

| 权限          | 级别 | 用途                                   |
| ------------- | ---- | -------------------------------------- |
| `vm:read`     | 低   | 列出虚拟机、读取现有快照。             |
| `vm:control`  | 高   | 创建还原点。                           |
| `ui:notify`   | 低   | 弹出成功 / 失败 / 保留提醒通知。       |

插件不申请 QMP、进程启动、文件系统或网络权限。

## 当前限制

- Reims-Go 宿主接口暂未开放删除快照的方法，旧快照无法自动删除，需在
  Reims-Go 虚拟机快照面板手动清理。
- 本插件不提供一键回滚；回滚请使用 Reims-Go 内置的还原操作。

## 配置

设置在 `plugin.json` 中声明（`app` 作用域）。Sidecar 在自身数据目录的
`config.json` 保留一份本地副本，默认值如下：

| 字段              | 类型    | 默认值  | 含义                                   |
| ----------------- | ------- | ------- | -------------------------------------- |
| `afterStop`       | 布尔    | `true`  | 关机后自动创建快照。                   |
| `keepCount`       | 整数    | `5`     | 自动快照超过该份数时提醒清理。         |
| `prefix`          | 字符串  | `auto`  | 自动快照名称前缀。                     |
| `notifyOnSuccess` | 布尔    | `true`  | 快照成功或失败时发送通知。             |

## 构建与打包

Sidecar 仅依赖 Go 标准库。

```powershell
go build -o bin/auto-snapshot.exe ./cmd/auto-snapshot
```

再用 Reims-Go CLI 体检与打包：

```powershell
reims-go plugin doctor ./staging
reims-go plugin pack -out community.tool.auto-snapshot-<version>.zip ./staging
```

仓库自带的 GitHub Actions 工作流会编译 Windows sidecar、打包插件、运行
doctor 校验，并在推送 `v*` 标签时把 `.zip` 发布到 GitHub Release。

## 许可证

Apache-2.0。
