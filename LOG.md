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
- 终端顶栏新增软键盘开关，可手动开/关，开启后触摸终端任意处即可弹出软键盘
- 服务页加载时显示「正在加载服务」与进度条
- 暴露端口字段标注 `宿主:容器` 映射规则
- 详情页在 UML 模式下统计显示容器运行时间（类 chroot 不统计）
- 创建/编辑 UML 容器可自由调节内存，为 Android 预留内存并限制总内存上限
- UML 内核启用 SMP（`CONFIG_SMP=y`、`CONFIG_NR_CPUS=8`），默认按设备可用核数自动分配多核；创建/编辑 UML 容器可调节 CPU 核数，`abox start --uml --cpus <N>` 传 `ncpus=`
- `abox start --uml --uml-kernel <路径>` 支持用户指定自定义 UML 内核
- abox 二进制支持 i18n，按 Android 系统语言自动切换中文/英文输出（可用 `ABOX_LANG` 覆盖）
- 修复 Rocky 系换源后 dnf/yum 报 404 的问题（`$contentdir` 变量被重复拼进镜像站地址），换源规则改为幂等且可修复已损坏的软件源配置

## 删除
- 彻底移除了虚拟机功能

## 获取 UML 内核源码
- 上游来源：`https://github.com/liudaoziwa/linux-um-arm64`（分支 `um-arm64`，GPL-2.0）
- 本项目已将打过补丁的源码重新打包为 `uml-src/_dl/linux-um-arm64.tar.gz`，通过 Git LFS 随仓库入库；
  补丁明文保存在 `uml-src/patches/um-arm64-bionic-smp.patch`（SMP 稳定性 + hostfs 属主修复）
- clone 后执行 `git lfs pull`（安装 git-lfs 时通常自动下载）即得打过补丁的源码包，
  `make uml` / `make app` 完全离线编译，不再联网下载；`cd uml-src && ./build.sh fetch` 仅校验本地源码包
- 构建脚本会自动校验补丁标记，万一换成未打补丁的上游源码也会自动应用补丁
- 源码包与解压树常驻本地，`make clean` 不会删除，断网也能离线重编
