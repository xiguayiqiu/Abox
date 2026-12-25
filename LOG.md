# 更新日志
**此文件是个用户看到不是开发日志**
# 2026-12-25

## 新增
- 新增UML模式即User Model Linux 在此模式下实现了完整的隔离不需要像Droidspaces一样配置Android内核配置
- 在UML模式下可以使用`arun`和`发行版自己的服务管理器`；但是在使用原版服务管理系统时无法使用arun（原因是服务管理会冲突）

### 缺点
- 在`UML`模式下会存在性能下降问题，并且无法硬件直通

## 优化
- 优化软键盘策略，在使用物理键盘时不在弹出软键盘
- 服务页加载时显示「正在加载服务」与进度条
- 暴露端口字段标注 `宿主:容器` 映射规则
- 详情页在 UML 模式下统计显示容器运行时间（类 chroot 不统计）
- 创建/编辑 UML 容器可自由调节内存，为 Android 预留内存并限制总内存上限
- `abox start --uml --uml-kernel <路径>` 支持用户指定自定义 UML 内核
- abox 二进制支持 i18n，按 Android 系统语言自动切换中文/英文输出（可用 `ABOX_LANG` 覆盖）

## 删除
- 彻底移除了虚拟机功能

## 获取 UML 内核源码
- 源码仓库：`https://github.com/liudaoziwa/linux-um-arm64`（分支 `um-arm64`，GPL-2.0）
- 直接获取：`git clone -b um-arm64 https://github.com/liudaoziwa/linux-um-arm64.git`，
  或下载源码包 `https://codeload.github.com/liudaoziwa/linux-um-arm64/tar.gz/refs/heads/um-arm64`
- 一键获取并编译：`make uml`（下载到 `uml-src/_dl/linux-um-arm64.tar.gz`、解压到 `uml-src/_src/`，
  再用 Android NDK 交叉编译出 `dist/linux.uml`）；只下载源码可执行 `cd uml-src && ./build.sh fetch`
- 源码包已通过 Git LFS 随本项目入库：clone 后执行 `git lfs pull`（安装 git-lfs 时通常自动下载）
  即得完整源码，无需另去上游下载；`make uml` / `make app` 可完全离线重编
- 源码包与解压树常驻本地，`make clean` 不会删除，断网也能离线重编
