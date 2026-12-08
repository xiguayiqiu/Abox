// welcome 命名空间的中文文案（欢迎向导 5 个组件）。键名与 locales/en/welcome.ts 保持一致。
export default {
  // —— WelcomeView：步骤编排与导航 ——
  "welcome.step_consent": "协议",
  "welcome.step_env": "环境",
  "welcome.step_install": "安装",
  "welcome.step_steps": "上手",
  "welcome.title": "欢迎使用 Abox",
  "welcome.subtitle": "在已 Root 的 Android 上运行标准 Linux 发行版",
  "welcome.stepper_aria": "欢迎步骤",
  "welcome.prev": "上一步",
  "welcome.next": "下一步",
  "welcome.start": "开始使用",
  "welcome.save_agreement_failed": "协议同意状态没能保存，下次启动会再问一次",
  "welcome.entered_save_failed": "已进入，但设置保存失败：",

  // —— WelcomeConsent：GPL-3.0 同意页 ——
  "welcome.license_load_failed": "协议文本读取失败：",
  "welcome.consent_headline": "开始之前",
  "welcome.consent_intro": "Abox 会以 Root 身份在设备上执行命令来管理容器，请先看完这几条。",
  "welcome.consent_license_title": "许可与担保",
  "welcome.consent_license_p1":
    "本应用是自由软件，你可以按 GNU GPL v3 再分发或修改它。程序按「现状」提供，",
  "welcome.consent_license_bold": "不含任何担保",
  "welcome.consent_license_p2": "；因使用本软件造成的损失由使用者自行承担。",
  "welcome.consent_view_license": "查看完整条款（{status}）",
  "welcome.consent_license_loaded": "已加载",
  "welcome.consent_license_bundled": "随应用分发",
  "welcome.consent_actions_title": "本应用会做什么",
  "welcome.consent_point1_a": "以 ",
  "welcome.consent_point1_b": "（Root）在设备上执行 ",
  "welcome.consent_point1_c": " 子命令：启停容器、解压 rootfs、进入终端。",
  "welcome.consent_point2_a": "读写状态目录 ",
  "welcome.consent_point2_b": "（实例登记与 rootfs 目录）。",
  "welcome.consent_point3": "不改动系统其它部分，不装内核模块，不常驻后台上传任何数据。",
  "welcome.consent_network_title": "网络",
  "welcome.consent_network_body":
    "默认不联网。只有你主动点「云仓库 → 下载 rootfs」或「版本更新 → 检查 / 下载」时，才会向 images.linuxcontainers.org 与 GitHub Releases 发起请求。",
  "welcome.consent_agree_check": "我已阅读并同意上述条款与说明",
  "welcome.consent_agree_btn": "同意并继续",
  "welcome.consent_disagree_btn": "不同意",
  "welcome.consent_refused":
    "不同意则不会探测设备、不会执行任何 abox / su 调用。你可以直接用系统的返回手势退出本应用。",
  "welcome.consent_reading": "正在读取…",
  "welcome.consent_close": "关闭",

  // —— WelcomeEnv：环境探测 ——
  "welcome.env_fetch_failed": "获取环境信息失败",
  "welcome.env_title": "环境状态",
  "welcome.env_probing": "正在探测…",
  "welcome.env_abox_binary": "abox 二进制",
  "welcome.env_not_found": "未找到",
  "welcome.env_version": "版本",
  "welcome.env_runnable": "可运行",
  "welcome.env_runnable_yes": "可以",
  "welcome.env_runnable_limited": "受限",
  "welcome.env_runnable_unknown": "未知",
  "welcome.env_deep_title": "深入检查",
  "welcome.env_deep_body_a": "跑一次 ",
  "welcome.env_deep_body_b": "：命名空间、状态目录、网络能力。",
  "welcome.env_run_check": "运行环境检查",
  "welcome.env_conclusion": "结论",
  "welcome.env_check_ok": "可运行",
  "welcome.env_check_ng": "不可运行",
  "welcome.env_sources": "来源",
  "welcome.env_network": "网络",
  "welcome.env_suggestion": "建议",

  // —— WelcomeInstall ——
  "welcome.install_continue": "已经装好了 / 稍后再装，继续",

  // —— WelcomeSteps：三步上手 ——
  "welcome.steps_title": "三步上手",
  "welcome.steps_item1_title": "安装 abox",
  "welcome.steps_item1_body_a": "用「Abox 安装」卡片一键完成：把 abox 二进制装进 ",
  "welcome.steps_item1_body_b": "，并把软链接补进 PATH，装完即用、不需要重启。",
  "welcome.steps_item2_title": "准备发行版",
  "welcome.steps_item2_cmd": "abox rootfs <压缩包> <目录>",
  "welcome.steps_item2_body_a": "用 ",
  "welcome.steps_item2_body_b": " 解压出 rootfs 目录，或从云仓库下载。",
  "welcome.steps_item3_title": "启动并使用",
  "welcome.steps_item3_body":
    "在「容器」页新建实例，进入 shell 请使用随装的应用 Abox-Terminal。首次执行会弹出 Root 授权。",
  "welcome.steps_guide_btn": "轻松使用指南（五步 + 命令速查）",
  "welcome.steps_note":
    "这些步骤之后都能重做：设置页 → 「安装」标签里有安装卡片与版本更新，「环境」标签里能改 abox 路径与 su。",
} as Record<string, string>;
