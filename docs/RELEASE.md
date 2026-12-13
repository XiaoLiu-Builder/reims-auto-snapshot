# 上架与发布指南

本插件是 **L3 Sidecar** 类型（含一个 Windows 原生可执行程序），源码用 Go
标准库编写，无第三方依赖。以下步骤把仓库发到 Reims-Go 插件市场。

## 1. 替换占位信息

发布前把下面几处的 `your-name` / 占位仓库名改成你自己的 GitHub 用户名与仓库名：

| 文件 | 字段/位置 | 当前占位 |
| --- | --- | --- |
| `plugin.json` | `publisher` | `XiaoLiu-Builder` |
| `plugin.json` | `homepage` | `https://github.com/XiaoLiu-Builder/reims-auto-snapshot` |
| `go.mod` | `module` | `github.com/XiaoLiu-Builder/reims-auto-snapshot` |
| `docs/registry-entry.example.json` | `repo` | `XiaoLiu-Builder/reims-auto-snapshot` |

> 插件 `id`（`community.tool.auto-snapshot`）一旦上架就不要改动；若你希望用自己的
> 命名空间，可改成反向域名格式，例如 `你的用户名.auto-snapshot`，需全小写、点分段。

## 2. 本地构建与体检（可选，需 Go 1.25+）

```powershell
go vet ./...
go build -o bin/auto-snapshot.exe ./cmd/auto-snapshot
```

用 Reims-Go CLI 体检并打包（需能编译 Reims-Go 主仓库，或直接交给 CI）：

```powershell
reims-go plugin doctor ./staging
reims-go plugin pack -out community.tool.auto-snapshot-<version>.zip ./staging
```

## 3. 推送到 GitHub

1. 在 GitHub 新建公开仓库，例如 `reims-auto-snapshot`。
2. 把本目录内容推送上去（`bin/`、`dist/` 已在 `.gitignore` 中，不会入库）。
3. 仓库保持公开：含原生可执行程序的插件**必须开源**，市场会校验来源与哈希。

## 4. 打标签触发自动发布

推送一个 `v*` 标签，`.github/workflows/release.yml` 会自动：

1. `go vet` 并编译 `bin/auto-snapshot.exe`；
2. 组装 staging 目录，克隆 Reims-Go 主仓库；
3. 运行 `plugin pack` 生成标准 `.zip`（含 `SHA256SUMS`）；
4. 运行 `plugin doctor` 静态准入，未通过则失败；
5. 在对应 GitHub Release 上传 `.zip`。

```powershell
git tag v0.1.0-alpha.1
git push origin v0.1.0-alpha.1
```

标签含 `-alpha` / `-beta` / `-rc` 时自动标记为 **Pre-release**（对应 `alpha`
通道）；正式版本用普通标签（如 `v0.1.0`）。

## 5. 登记到插件市场仓库

确认 Release 里的 `.zip` 已上传后，到 [reims-go/plugins](https://github.com/reims-go/plugins)
仓库，在 `registry.json` 的 `plugins` 列表中新增一条（参考
`docs/registry-entry.example.json`）：

```json
{
  "id": "community.tool.auto-snapshot",
  "repo": "XiaoLiu-Builder/reims-auto-snapshot",
  "kind": "tool",
  "trust": "community",
  "channel": "alpha",
  "tags": ["snapshot", "backup", "restore-point", "automation"]
}
```

提交 Pull Request。后续你在自己仓库发新 Release，市场会自动同步版本与安全校验，
无需每次重复提 PR。稳定后把 `channel` 改为 `stable`。

## 已知限制

- 宿主接口暂未开放删除快照的方法，旧自动快照需在 Reims-Go 快照面板手动清理；
  超过保留份数时插件只发提醒，不自动删除。
- 本插件不提供一键回滚，回滚请使用 Reims-Go 内置的还原操作。
- 首次启用时，`vm:control` 与原生 Sidecar 属于高危能力，客户端会要求你二次确认。
