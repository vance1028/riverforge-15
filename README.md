# museum-archivist

面向数字美术馆馆藏归档场景的可重复执行自动化整理工具。扫描混放高清影像与扫描件的馆藏目录，按命名规则解析届次、作者与作品编号，与艺术家/会员学术资料清单比对，识别缺失、重复、无主文件，对校验通过的文件按命名模板归入规范目录。

## 用途

- 输入：馆藏目录（历届美展子目录下混放的影像/扫描件）+ 学术资料清单（CSV）。
- 处理：扫描 → 解析命名 → 与清单比对 → 分类（可归档/跳过/异常/缺失）→ 按模板归档。
- 输出：结构化核对报告（已处理、跳过、异常及原因）、审计日志、状态文件。

默认运行 **预演（dry-run）**，只产出核对报告，不落盘；确认后用 `-commit` 落盘。

## 主要命令

```bash
# 预演：只产出报告
archivist -config config.example.json

# 落盘归档
archivist -config config.example.json -commit

# 按错误类型重试（只重试 ParseError 与 IOError）
archivist -config config.example.json -commit -retry ParseError,IOError

# 回滚已归档文件（使用状态映射删除归档副本，保留原始文件）
archivist -config config.example.json -rollback

# 指定报告输出路径
archivist -config config.example.json -report ./out/report.json
```

## 输入输出

- 配置文件（JSON）：`config.example.json`，字段说明：
  - `source_dir` 待整理馆藏目录
  - `manifest_path` 学术资料清单 CSV（表头 `edition,author,work_number,member_id,title`）
  - `naming_template` 命名模板（Go text/template，字段 `Edition/Author/WorkNumber/Ext`）
  - `allowed_formats` 允许的格式，如 `["jpg","png","tif"]`
  - `min_width`/`min_height` 最小分辨率
  - `overwrite` 是否覆盖已存在目标
  - `report_path` 报告输出路径
  - `state_path` 状态文件（幂等与回滚用）
  - `audit_log_path` 审计日志（JSONL）
  - `concurrency` 并发数
  - `retry_errors` 按错误类型重试的集合
- 命名约定：`<届次>[届]<sep><作者><sep><作品编号>.<扩展名>`，`<sep>` 为 `_` 或 `-`，作者可含中文与 `·`。示例：`5届_张三_001.jpg`。
- 输出报告（JSON）：`processed`、`skipped`、`anomalies`、`missing` 四类及汇总 `summary`。

## 幂等与失败恢复

- 状态文件记录每个文件的处理结果。重复执行时，已成功归档的文件自动跳过，只处理增量与仍异常文件。
- 单文件失败不中断整体；异常按错误类型分类（`ParseError/FormatError/ResolutionError/ProbeError/UnownedError/DuplicateError/ConflictError/IOError`）。
- `-retry` 指定只重试某些错误类型的失败文件；不在集合内的失败文件本轮跳过。
- 默认采用拷贝（保留原始文件），状态保存源→目标映射，`-rollback` 可删除归档副本回滚。

## 测试方法

```bash
go fmt ./...
go mod tidy
go mod verify
go list -mod=readonly -m all
go build ./...
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移、取消行为与失败恢复，不依赖外部服务。

## Docker

```bash
# amd64
docker build --platform linux/amd64 -t museum-archivist:amd64 .

# arm64
docker build --platform linux/arm64 -t museum-archivist:arm64 .

# 多架构
docker buildx build --platform linux/amd64,linux/arm64 -t museum-archivist:multi .

# 运行（挂载配置与数据目录）
docker run --rm \
  -v "$PWD/config.json:/config.json:ro" \
  -v "$PWD/collections:/collections:ro" \
  -v "$PWD/archive:/archive" \
  -v "$PWD/work:/work" \
  museum-archivist:amd64 -config /config.json -commit
```
