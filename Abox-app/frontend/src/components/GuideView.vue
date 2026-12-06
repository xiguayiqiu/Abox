<script setup lang="ts">
import { ref } from "vue";
import MIcon from "./MIcon.vue";

defineEmits<{ (e: "back"): void }>();

const tab = ref<"steps" | "ref">("steps");

interface Step {
  n: number;
  icon: string;
  title: string;
  desc: string;
  entry: string;
  cmd: string;
  note?: string;
}

const steps: Step[] = [
  {
    n: 1, icon: "disk", title: "创建 rootfs.ext4",
    desc: "「磁盘工具 → 创建」新建 ext4 稀疏磁盘（用多少占多少，不预分配）。填名称与大小，输出目录默认 /data/adb/abox（重启保留；/data/local/tmp 会被系统清理）。",
    entry: "容器 → 磁盘工具 → 创建",
    cmd: "abox img create alpine 800M -o /data/adb/abox",
    note: "磁盘模式需要 loop 设备 + e2fsprogs；也可跳过本步直接用解包好的 rootfs 目录（见第 5 步 -r）。",
  },
  {
    n: 2, icon: "refresh", title: "格式化 ext4",
    desc: "创建时勾选「顺手格式化为 ext4」即一步完成；也可对已有磁盘单独格式化。",
    entry: "磁盘工具 → 创建(--mkfs) / 格式化",
    cmd: "abox img mkfs /data/adb/abox/alpine.ext4",
  },
  {
    n: 3, icon: "box", title: "注入系统",
    desc: "把发行版 rootfs 灌进磁盘。源可为本地目录 / tar 压缩包（.tar/.tar.gz/.tgz/.tar.xz/.tar.zst），或从「云仓库」下载 arm64 rootfs。",
    entry: "磁盘工具 → 注入（源选本地或云仓库）",
    cmd: "abox img rootfs <目录或.tar.gz> /data/adb/abox/alpine.ext4 -o /data/adb/abox",
    note: "走 mke2fs -d，可在 PC 做好再 adb push；磁盘已有内容需 --reformat。",
  },
  {
    n: 4, icon: "settings", title: "创建容器配置",
    desc: "「新建容器」填别名、选来源（.ext4 或 rootfs 目录）、按需开网络/共享目录/DNS/shell，勾选「保存为方案」后可反复一键启动。",
    entry: "容器 → 新建（+）",
    cmd: "别名 alpine · 来源 alpine.ext4 · --net · -s /sdcard/Download",
  },
  {
    n: 5, icon: "play", title: "启动容器",
    desc: "在「已保存方案」点启动，或直接启动新建的容器。首次会请求 Root 授权（挂载/unshare 需特权）。",
    entry: "容器 → 已保存方案 → 启动",
    cmd: "abox start /data/adb/abox/alpine.ext4 -n alpine --net",
    note: "目录模式：abox start -r /data/adb/abox/alpine-rootfs -n alpine --net（不占 loop、不需要 e2fsprogs）。",
  },
  {
    n: 6, icon: "terminal", title: "连接 Terminal",
    desc: "到「终端」选运行中的容器、填会话号，点连接进入交互式 shell；断开后可再接回并回放。",
    entry: "终端 → 选容器 → 连接",
    cmd: "abox -n alpine shell        # 主会话(0)；abox -n alpine shell 1 另开会话",
    note: "一次性命令用 exec：abox -n alpine exec='uname -a' -j（-j 输出 JSON，给 App 用）。",
  },
];

interface Cmd { group: string; name: string; usage: string; desc: string }
const cmdRef: Cmd[] = [
  { group: "磁盘与 rootfs（无需 root）", name: "img create", usage: "abox img create <名称> <大小> [-o 目录] [--mkfs] [--force]", desc: "创建 ext4 稀疏磁盘" },
  { group: "磁盘与 rootfs（无需 root）", name: "img mkfs", usage: "abox img mkfs <磁盘> [--label 卷标]", desc: "在磁盘上建立 ext4" },
  { group: "磁盘与 rootfs（无需 root）", name: "img rootfs", usage: "abox img rootfs <目录或压缩包> <磁盘> [-o 目录] [--reformat]", desc: "把发行版灌进磁盘" },
  { group: "磁盘与 rootfs（无需 root）", name: "img resize", usage: "abox img resize <磁盘> <新大小>", desc: "扩容（只增不减）" },
  { group: "磁盘与 rootfs（无需 root）", name: "img info", usage: "abox img info <磁盘>", desc: "看容量与已用" },

  { group: "实例生命周期（需 root）", name: "start", usage: "abox start <.ext4 或 -r 目录> -n <别名> [--net] [-s 宿主[:容器]] [--dns IP] [--shell bash] [--wait 1m15s]", desc: "启动实例并常驻" },
  { group: "实例生命周期（需 root）", name: "ps", usage: "abox ps [-a] [-j]", desc: "列出实例与状态" },
  { group: "实例生命周期（需 root）", name: "status", usage: "abox status -n <别名> [-j]", desc: "实例详情与会话列表" },
  { group: "实例生命周期（需 root）", name: "stop", usage: "abox stop -n <别名> | stop all [--force] [--keep] [--wait 20s]", desc: "停止并回收挂载/loop" },
  { group: "实例生命周期（需 root）", name: "umount", usage: "abox umount [-n <别名>] [--force] [-j]", desc: "只卸载挂载、释放 loop（残留兜底）" },

  { group: "进入实例", name: "enter", usage: "abox -n <别名> enter [--session 0] [--shell bash]", desc: "接回主会话(0)" },
  { group: "进入实例", name: "shell", usage: "abox -n <别名> shell [会话号]", desc: "建立/接回交互会话" },
  { group: "进入实例", name: "exec", usage: "abox -n <别名> exec='命令' [-j]", desc: "执行命令并拿输出" },

  { group: "其它", name: "check", usage: "abox check [-j]", desc: "能否跑、以什么方式跑" },
  { group: "其它", name: "doctor", usage: "abox doctor [-j]", desc: "逐项环境自检" },
  { group: "其它", name: "version", usage: "abox version", desc: "打印版本" },
];

const groups = Array.from(new Set(cmdRef.map((r) => r.group)));
</script>

<template>
  <div class="guide">
    <header class="guide-bar">
      <button class="icon-btn" @click="$emit('back')"><MIcon name="chevron" style="transform: rotate(180deg)" /></button>
      <img src="/logo.svg" alt="Abox" class="guide-logo" />
      <span class="title-lg">轻松使用指南</span>
    </header>

    <div class="seg-bar">
      <div class="segmented">
        <button :class="{ on: tab === 'steps' }" @click="tab = 'steps'">六步上手</button>
        <button :class="{ on: tab === 'ref' }" @click="tab = 'ref'">命令速查</button>
      </div>
    </div>

    <div class="guide-body">
      <!-- 六步 -->
      <template v-if="tab === 'steps'">
        <p class="guide-intro body-md muted">
          在已 Root 的 Android 上跑起一个标准 Linux 发行版容器。每步标注对应 App 入口与底层命令。
        </p>
        <div v-for="s in steps" :key="s.n" class="step-card">
          <div class="step-no">{{ s.n }}</div>
          <div class="step-main">
            <div class="step-title-row">
              <MIcon :name="s.icon" :size="18" class="step-icon" />
              <span class="title-md">{{ s.title }}</span>
            </div>
            <p class="step-desc body-sm">{{ s.desc }}</p>
            <div class="step-entry"><MIcon name="chevron" :size="14" /> {{ s.entry }}</div>
            <code class="step-cmd mono">{{ s.cmd }}</code>
            <p v-if="s.note" class="step-note body-sm">※ {{ s.note }}</p>
          </div>
        </div>
        <div class="guide-tip card card-tonal">
          <b>网络模式</b>：省略 <span class="mono">--net</span> 只有 lo（出不去）；裸写
          <span class="mono">--net</span> 共享 Android 网络栈（能看到宿主网卡，容器缺 nameserver 时 abox 会补）。
          网络隔离（veth+NAT）已移除。<br />
          <b>两种来源</b>：<span class="mono">-i/.ext4</span> 走 loop（需 root+e2fsprogs）；
          <span class="mono">-r 目录</span> 直接 chroot（不占 loop、不需要 e2fsprogs）。
          创建/注入 ext4 前请先在「设置 → Abox 安装」装好 e2fsprogs。
        </div>
      </template>

      <!-- 命令速查 -->
      <template v-else>
        <p class="guide-intro body-md muted">与 <span class="mono">abox --help</span> 一致的命令分组。</p>
        <div v-for="g in groups" :key="g" class="ref-group">
          <div class="ref-ghead">{{ g }}</div>
          <div v-for="c in cmdRef.filter((x) => x.group === g)" :key="c.name" class="ref-item">
            <div class="ref-top">
              <span class="ref-name mono">{{ c.name }}</span>
              <span class="ref-desc">{{ c.desc }}</span>
            </div>
            <code class="ref-usage mono">{{ c.usage }}</code>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.guide { position: fixed; inset: 0; background: var(--m3-background); display: flex; flex-direction: column; z-index: 60; }
.guide-bar {
  display: flex; align-items: center; gap: 8px;
  height: calc(56px + env(safe-area-inset-top));
  padding: env(safe-area-inset-top) 12px 0;
  background: var(--m3-surface);
  box-shadow: 0 1px 3px 1px rgba(0, 0, 0, .08);
  flex-shrink: 0;
}
.guide-logo { width: 32px; height: 32px; border-radius: var(--m3-shape-md); flex-shrink: 0; box-shadow: 0 1px 2px rgba(0, 0, 0, .25); }
.seg-bar { padding: 12px 16px 0; flex-shrink: 0; }
.guide-body { flex: 1; overflow-y: auto; padding: 12px 16px calc(24px + env(safe-area-inset-bottom)); }
.guide-intro { margin-bottom: 14px; }
.step-card {
  display: flex; gap: 14px;
  background: var(--m3-surface-container-low);
  border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-lg);
  padding: 16px; margin-bottom: 12px;
}
.step-no {
  width: 32px; height: 32px; flex-shrink: 0; border-radius: 50%;
  background: var(--m3-primary); color: var(--m3-on-primary);
  display: flex; align-items: center; justify-content: center;
  font-size: 15px; font-weight: 700;
}
.step-main { flex: 1; min-width: 0; }
.step-title-row { display: flex; align-items: center; gap: 8px; margin-bottom: 6px; }
.step-icon { color: var(--m3-primary); }
.step-desc { color: var(--m3-on-surface-variant); margin-bottom: 10px; }
.step-entry {
  display: inline-flex; align-items: center; gap: 4px;
  font-size: 12px; font-weight: 500; color: var(--m3-primary);
  background: var(--m3-primary-container);
  padding: 4px 10px; border-radius: var(--m3-shape-full); margin-bottom: 10px;
}
.step-cmd {
  display: block; background: var(--m3-surface-container-highest); color: var(--m3-on-surface);
  border-radius: var(--m3-shape-sm); padding: 10px 12px; font-size: 12px; line-height: 17px; word-break: break-all;
}
.step-note { color: var(--m3-on-surface-variant); margin-top: 8px; font-size: 12px; }
.guide-tip { margin-top: 8px; line-height: 20px; }
.guide-tip .mono { font-size: 12px; }
.ref-group { margin-bottom: 16px; }
.ref-ghead { font-size: 13px; font-weight: 500; color: var(--m3-primary); margin-bottom: 8px; }
.ref-item {
  background: var(--m3-surface-container-low); border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-md); padding: 10px 12px; margin-bottom: 8px;
}
.ref-top { display: flex; align-items: baseline; gap: 8px; margin-bottom: 6px; }
.ref-name { font-size: 13px; font-weight: 700; color: var(--m3-on-surface); }
.ref-desc { font-size: 12px; color: var(--m3-on-surface-variant); }
.ref-usage {
  display: block; background: var(--m3-surface-container-highest); color: var(--m3-on-surface);
  border-radius: var(--m3-shape-xs); padding: 8px 10px; font-size: 11px; line-height: 16px; word-break: break-all;
}
</style>
