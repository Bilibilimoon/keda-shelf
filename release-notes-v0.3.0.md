## 可达书柜 0.3.0

首个开源版本。一个运行在飞牛 fnOS 上的 OPDS 1.2 漫画书柜服务端，配合 iOS 可达阅读器等 OPDS 客户端使用。

### 功能

- OPDS 1.2 订阅源：书架、系列、分页、最近添加、搜索，支持 HTTP Range 断点续传
- 多书库：可授权多个目录合并展示，或按书库分别浏览
- 格式支持：EPUB / CBZ / ZIP / PDF / 文件夹散图（JPG / PNG / WebP）
- 内嵌元数据：自动读取 EPUB OPF 元数据与 ComicInfo.xml
- 在线刮削：AniList（默认）/ Bangumi，手动确认与保守置信度批量匹配，封面缓存
- 用户权限：目录树粒度授权，勾选目录覆盖整个子树（含新增内容）
- 管理后台：扫描异常报告、刮削批量辅助、配置导入导出、日志查看
- 扫描缓存：增量扫描，二次打开秒级加载

### 安装

下载 `mangagate.fpk`，在飞牛 NAS「应用中心 → 手动安装」中选择该文件即可。包内同时包含 arm64 与 amd64 双架构二进制。

### 更新说明

- `ba78c73` feat: 可达书柜 (mangagate) 0.3.0 初始开源版本
- `c9ad2c1` docs: 补充 0.3.0 开发文档

**Full Changelog**: https://github.com/Bilibilimoon/keda-shelf/compare/v0.3.0

历史版本变更（0.1.x 起）见仓库根目录的 `CHANGELOG.md`。
