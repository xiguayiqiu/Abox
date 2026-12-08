// guide 命名空间的中文文案（命令指南页）。键名与 locales/en/guide.ts 一一对应。
// 命令词、子命令、flag、路径不进词典：这里只放说明性文案与占位符名称。
export default {
  "guide.title": "轻松使用指南",
  "guide.tab_steps": "五步上手",
  "guide.tab_ref": "命令速查",
  "guide.intro_steps":
    "在已 Root 的 Android 上跑起一个标准 Linux 发行版容器。每步标注对应 App 入口与底层命令。",
  "guide.intro_ref_a": "与 ",
  "guide.intro_ref_b": " 一致的命令分组。",

  "guide.step1_title": "获取 rootfs",
  "guide.step1_desc":
    "两种来源任选其一：「云仓库」直接下载 arm64 rootfs 压缩包（.tar.xz，存到 /sdcard/Download/Abox/rootfs/）；或用本地已有的 tar/tar.gz/tar.xz/tar.zst 压缩包、已经解包好的 rootfs 目录。",
  "guide.step1_entry": "容器 → 云仓库 / 本地文件",
  "guide.step1_note": "rootfs 命令纯 Go 解包，不需要 root、不依赖 loop 与 e2fsprogs。",

  "guide.step2_title": "安装并启动",
  "guide.step2_desc":
    "「新建容器」填别名、来源选压缩包：启动前自动完整解压到 /data/local/Abox/Roofs/<别名>/，然后按目录模式启动。首次执行会请求 Root 授权（unshare 需特权）。",
  "guide.step2_entry": "容器 → 新建（+）→ 安装并启动",
  "guide.step2_note": "来源直接选已解包的目录时跳过解压，按原有方式启动。",

  "guide.step3_title": "保存为方案",
  "guide.step3_desc":
    "新建时勾选「保存为方案」：方案里记录的是解压后的目录路径，之后一键启动不会重复解压，秒开。",
  "guide.step3_entry": "容器 → 已保存方案 → 启动",

  "guide.step4_title": "管理容器",
  "guide.step4_desc":
    "「容器」页看运行状态与详情，支持停止 / 强制停止；崩溃或断电留下的挂载由 abox stop 回收。",
  "guide.step4_entry": "容器 → 实例卡片 / 详情",

  "guide.step5_title": "进入容器",
  "guide.step5_desc":
    "终端功能已拆到独立应用 Abox-Terminal（单独安装）：打开它选择运行中的容器即可进入交互式 shell；也可在 adb shell 里直接用 abox 命令。",
  "guide.step5_entry": "Abox-Terminal → 选容器 → 连接",
  "guide.step5_cmd_note": "主会话(0)；abox -n alpine shell 1 另开会话",
  "guide.step5_note": "一次性命令用 exec：{cmd}（-j 输出 JSON，给 App 用）。",

  "guide.tip_net_label": "网络模式",
  "guide.tip_net_omit": "：省略 ",
  "guide.tip_net_only_lo": " 只有 lo（出不去）；裸写 ",
  "guide.tip_net_shares":
    " 共享 Android 网络栈（能看到宿主网卡，容器缺 nameserver 时 abox 会补）。网络隔离（veth+NAT）已移除。",
  "guide.label_source": "来源",
  "guide.tip_src_only": "：只有 ",
  "guide.tip_src_one":
    " 一种，直接 chroot，不占 loop、不需要 e2fsprogs；还没有目录就先 ",
  "guide.tip_src_then": " 解压一个。ext4 磁盘模式已整体移除。",

  "guide.arg_alias": "别名",
  "guide.arg_archive_or_dir": "压缩包或目录",
  "guide.arg_extract_path": "解压路径",
  "guide.arg_rootfs_dir": "rootfs 目录",
  "guide.arg_bind": "宿主[:容器]",
  "guide.arg_command": "命令",
  "guide.arg_session": "会话号",
  "guide.arg_archive": "压缩包",
  "guide.arg_dir": "目录",

  "guide.grp_rootfs": "rootfs 制作（无需 root）",
  "guide.grp_lifecycle": "实例生命周期（需 root）",
  "guide.grp_enter": "进入实例",
  "guide.grp_other": "其它",

  "guide.cmd_rootfs_desc": "把发行版解压成目录模式来源",
  "guide.cmd_start_desc": "启动实例并常驻",
  "guide.cmd_ps_desc": "列出实例与状态",
  "guide.cmd_status_desc": "实例详情与会话列表",
  "guide.cmd_stop_desc": "停止并回收挂载",
  "guide.cmd_enter_desc": "接回主会话(0)",
  "guide.cmd_shell_desc": "建立/接回交互会话",
  "guide.cmd_exec_desc": "执行命令并拿输出",
  "guide.cmd_check_desc": "能否跑、以什么方式跑",
  "guide.cmd_doctor_desc": "逐项环境自检",
  "guide.cmd_version_desc": "打印版本",
} as Record<string, string>;
