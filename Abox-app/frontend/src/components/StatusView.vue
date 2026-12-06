<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import MIcon from "./MIcon.vue";
import InstallCard from "./InstallCard.vue";
import { AboxService } from "../../bindings/aboxapp";
import { fmtTime, stateChip, stateLabel, toast, useDialogBack } from "../store";

const emit = defineEmits<{ (e: "goto", tab: string): void }>();

// 从 "abox version v0.1-beta (2026-...)" 里只取版本号 v0.1-beta
const versionShort = computed(() => {
  const raw = String(info.value?.version || "");
  const m = raw.match(/v?\d+\.\d+[.\d\w-]*[^\s)]*/);
  return m ? m[0] : raw.replace(/^abox version\s*/i, "").replace(/\s*\(.*$/, "").trim() || "-";
});

const sourceLabel = (s: string) =>
  ({ ext4: "ext4 磁盘", rootfs: "rootfs 目录", dir: "rootfs 目录", image: "ext4 磁盘" }[s] || s);
const networkLabel = (n: string) =>
  ({ none: "无网络（仅 lo）", shared: "共享 Android 网络", isolated: "已移除" }[n] || n);

const loading = ref(false);
const info = ref<any>(null);
const check = ref<any>(null);
const instances = ref<any[]>([]);
const doctorOpen = ref(false);
useDialogBack(doctorOpen, () => (doctorOpen.value = false));
const doctor = ref<any>(null);
const doctorLoading = ref(false);

async function refresh() {
  loading.value = true;
  try {
    const [infoRes, psRes] = await Promise.all([AboxService.Info(), AboxService.Instances(false)]);
    info.value = infoRes.data;
    instances.value = Array.isArray(psRes.data) ? psRes.data : [];
    const chk = await AboxService.Check();
    check.value = chk.data ?? null;
    if (chk.error) toast(chk.error, "error");
  } catch (e: any) {
    toast(e?.message || "刷新失败", "error");
  } finally {
    loading.value = false;
  }
}

async function runDoctor() {
  doctorOpen.value = true;
  if (doctor.value) return;
  doctorLoading.value = true;
  try {
    const res = await AboxService.Doctor();
    doctor.value = res.data;
    if (res.error) toast(res.error, "error");
  } finally {
    doctorLoading.value = false;
  }
}

async function stopAll() {
  const res = await AboxService.StopAll();
  toast(res.ok ? res.message || "已停止全部实例" : res.error || "停止失败", res.ok ? "info" : "error");
  refresh();
}

const running = () => instances.value.filter((i) => i.state === "running");

onMounted(refresh);
</script>

<template>
  <div>
    <!-- 运行概览 -->
    <div class="hero">
      <div class="hero-head">
        <span class="hero-name">Abox</span>
        <span class="hero-ver mono">{{ versionShort }}</span>
      </div>
      <div class="hero-stats">
        <div class="stat">
          <div class="stat-num">{{ running().length }}</div>
          <div class="stat-cap">
            <span class="stat-dot run"></span>运行中
          </div>
        </div>
        <div class="stat-sep"></div>
        <div class="stat">
          <div class="stat-num">{{ instances.length }}</div>
          <div class="stat-cap">
            <span class="stat-dot reg"></span>已登记
          </div>
        </div>
        <div class="stat-sep"></div>
        <div class="stat">
          <div class="stat-num" :class="{ dim: !check?.runnable && check }">
            {{ check ? (check.runnable ? "✓" : "!") : "–" }}
          </div>
          <div class="stat-cap">
            <span class="stat-dot" :class="check?.runnable ? 'ok' : check ? 'warn' : 'na'"></span>可运行
          </div>
        </div>
      </div>
    </div>

    <!-- 未安装 abox 时给出安装入口 -->
    <InstallCard v-if="info && !info.found" @changed="refresh" />

    <!-- 环境 -->
    <div class="card card-filled env-card">
      <div class="card-head">
        <span class="title-md">环境</span>
        <button class="icon-btn" @click="refresh" :disabled="loading"><MIcon name="refresh" /></button>
      </div>
      <div v-if="loading" class="row" style="padding: 8px 0"><span class="spinner" /> 正在检查…</div>
      <template v-else>
        <div class="env-row">
          <span class="env-k">二进制</span>
          <span class="env-v mono">{{ info?.aboxPath || "未找到" }}</span>
        </div>
        <div class="env-row">
          <span class="env-k">可运行性</span>
          <span class="env-v">
            <span v-if="check?.runnable" class="chip chip-running"><span class="dot" />可运行</span>
            <span v-else-if="check" class="chip chip-error"><span class="dot" />不可运行</span>
            <span v-else class="chip chip-stopped">未知</span>
          </span>
        </div>
        <div v-if="check?.sources?.length" class="env-row">
          <span class="env-k">支持来源</span>
          <span class="env-v chip-row">
            <span v-for="s in check.sources" :key="s" class="chip">{{ sourceLabel(s) }}</span>
          </span>
        </div>
        <div v-if="check?.network?.length" class="env-row">
          <span class="env-k">网络模式</span>
          <span class="env-v chip-row">
            <span v-for="n in check.network" :key="n" class="chip">{{ networkLabel(n) }}</span>
          </span>
        </div>
        <div v-if="check?.suggest" class="env-suggest">
          <div class="env-k">建议</div>
          <code class="cmd mono">{{ check.suggest }}</code>
        </div>
        <button class="btn btn-outlined btn-sm doctor-btn" @click="runDoctor"><MIcon name="search" :size="16" /> 详细自检 (doctor)</button>
      </template>
    </div>

    <!-- 实例列表摘要 -->
    <div class="section-title">实例</div>
    <div v-if="!instances.length" class="empty-card">
      <div class="empty-icon"><MIcon name="disk" :size="28" /></div>
      <div class="title-sm">还没有容器实例</div>
      <div class="body-sm muted">创建一个 ext4 磁盘或指定 rootfs 目录即可启动</div>
      <button class="btn btn-filled" style="margin-top: 16px" @click="emit('goto', 'containers')">
        <MIcon name="add" :size="18" /> 去创建一个
      </button>
    </div>
    <div v-else>
      <div
        v-for="inst in instances.slice(0, 3)"
        :key="inst.name"
        class="card card-outlined clickable"
        @click="emit('goto', 'containers')"
      >
        <div class="row-between">
          <span class="title-md">{{ inst.name }}</span>
          <span class="chip" :class="stateChip(inst.state)"><span class="dot" />{{ stateLabel(inst.state) }}</span>
        </div>
        <div class="body-sm muted mono" style="margin-top: 4px">{{ inst.image }}</div>
        <div class="body-sm muted" style="margin-top: 2px">创建 {{ fmtTime(inst.created_at) }}</div>
      </div>
      <button v-if="instances.length > 3" class="btn btn-text" @click="emit('goto', 'containers')">
        查看全部 {{ instances.length }} 个 <MIcon name="chevron" :size="16" />
      </button>
    </div>

    <!-- 快捷操作 -->
    <div class="section-title">快捷操作</div>
    <div class="card card-filled quick">
      <button class="list-item qa-item" @click="emit('goto', 'containers')">
        <span class="li-graphic"><MIcon name="play" /></span>
        <span class="li-text"><span class="li-title">管理容器</span><span class="li-support">新建、启动、停止实例</span></span>
        <MIcon name="chevron" class="qa-chev" />
      </button>
      <button class="list-item qa-item" @click="emit('goto', 'terminal')">
        <span class="li-graphic"><MIcon name="terminal" /></span>
        <span class="li-text"><span class="li-title">打开终端</span><span class="li-support">进入容器执行命令</span></span>
        <MIcon name="chevron" class="qa-chev" />
      </button>
      <button v-if="running().length" class="list-item qa-item danger" @click="stopAll">
        <span class="li-graphic"><MIcon name="power" /></span>
        <span class="li-text"><span class="li-title">停止全部实例</span><span class="li-support">abox stop all</span></span>
      </button>
    </div>

    <!-- doctor 对话框 -->
    <div v-if="doctorOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">环境自检</div>
        <div v-if="doctorLoading" class="row"><span class="spinner" /> abox doctor 执行中…</div>
        <template v-else-if="doctor">
          <div class="row" style="margin-bottom: 12px">
            <span class="chip" :class="doctor.fail ? 'chip-error' : 'chip-running'"><span class="dot" />失败 {{ doctor.fail ?? 0 }}</span>
            <span class="chip" :class="doctor.warn ? 'chip-stale' : 'chip-stopped'"><span class="dot" />警告 {{ doctor.warn ?? 0 }}</span>
            <span class="chip chip-stopped">版本 {{ doctor.version || info?.version || "-" }}</span>
          </div>
          <div v-for="(c, i) in doctor.checks" :key="i" class="check-row">
            <span class="check-icon" :class="c.level === 'ok' ? 'check-ok' : c.level === 'warn' ? 'check-warn' : 'check-fail'">
              {{ c.level === "ok" ? "✓" : c.level === "warn" ? "!" : "×" }}
            </span>
            <div style="min-width: 0">
              <div class="title-sm">{{ c.name }}</div>
              <div v-if="c.info" class="body-sm muted">{{ c.info }}</div>
              <div v-if="c.fix" class="body-sm" style="color: var(--m3-primary)">修复：{{ c.fix }}</div>
            </div>
          </div>
        </template>
        <div v-else class="dlg-body">无法获取自检结果</div>
        <div class="dlg-actions">
          <button class="btn btn-text" @click="doctor = null; runDoctor()">重新运行</button>
          <button class="btn btn-filled" @click="doctorOpen = false">关闭</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.hero {
  border-radius: var(--m3-shape-lg);
  background: linear-gradient(135deg, var(--m3-primary-container), var(--m3-secondary-container));
  color: var(--m3-on-primary-container);
  padding: 20px 20px 18px;
  margin-bottom: 16px;
  box-shadow: 0 1px 2px rgba(0, 0, 0, .2), 0 2px 6px 2px rgba(0, 0, 0, .1);
}
.hero-head { display: flex; align-items: baseline; gap: 10px; margin-bottom: 18px; }
.hero-name { font-size: 24px; font-weight: 500; letter-spacing: .2px; }
.hero-ver {
  font-size: 12px;
  padding: 2px 10px;
  border-radius: var(--m3-shape-full);
  background: rgba(0, 0, 0, .08);
  align-self: center;
}
.hero-stats { display: flex; align-items: stretch; }
.stat { flex: 1; text-align: center; min-width: 0; }
.stat-num {
  font-size: 30px;
  line-height: 1.1;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
}
.stat-num.dim { opacity: .55; }
.stat-cap {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  margin-top: 6px;
  font-size: 12px;
  font-weight: 500;
  opacity: .82;
  white-space: nowrap;
}
.stat-dot { width: 7px; height: 7px; border-radius: 50%; flex-shrink: 0; }
.stat-dot.run { background: var(--m3-success); }
.stat-dot.reg { background: var(--m3-primary); }
.stat-dot.ok { background: var(--m3-success); }
.stat-dot.warn { background: var(--m3-warning); }
.stat-dot.na { background: var(--m3-outline); }
.stat-sep { width: 1px; background: rgba(0, 0, 0, .12); margin: 2px 0; }
.clickable { cursor: pointer; }

/* 环境卡片 */
.card-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 6px; }
.env-card { padding: 16px 16px 18px; }
.env-row {
  display: flex;
  align-items: flex-start;
  gap: 16px;
  padding: 11px 0;
  border-bottom: 1px solid var(--m3-outline-variant);
}
.env-k {
  width: 72px;
  flex-shrink: 0;
  color: var(--m3-on-surface-variant);
  font-size: 13px;
  padding-top: 2px;
}
.env-v { flex: 1; min-width: 0; font-size: 14px; text-align: left; word-break: break-word; }
.chip-row { display: flex; flex-wrap: wrap; gap: 6px; }
.env-suggest { padding: 11px 0; }
.env-suggest .env-k { display: block; width: auto; margin-bottom: 6px; }
.cmd {
  display: block;
  background: var(--m3-surface-container-highest);
  color: var(--m3-on-surface);
  border-radius: var(--m3-shape-sm);
  padding: 10px 12px;
  font-size: 12px;
  line-height: 18px;
  word-break: break-all;
}
.doctor-btn { margin-top: 14px; }

/* 实例空状态 */
.empty-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 6px;
  padding: 32px 24px;
  border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-lg);
  background: var(--m3-surface-container-low);
}
.empty-icon {
  width: 56px;
  height: 56px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--m3-secondary-container);
  color: var(--m3-on-secondary-container);
  margin-bottom: 6px;
}

/* 快捷操作 */
.quick { padding: 4px; }
.qa-item {
  width: 100%;
  border: none;
  background: none;
  color: inherit;
  font-family: var(--m3-font);
  cursor: pointer;
  border-radius: var(--m3-shape-sm);
  text-align: left;
}
.qa-item:hover { background: var(--m3-state-hover); }
.qa-item .li-graphic {
  background: var(--m3-secondary-container);
  color: var(--m3-on-secondary-container);
}
.qa-chev { color: var(--m3-on-surface-variant); opacity: .9; }
.qa-item.danger .li-graphic { background: var(--m3-error-container); color: var(--m3-on-error-container); }
.qa-item.danger .li-title { color: var(--m3-error); }
.quick .li-support { display: block; }
.quick .li-text { display: flex; flex-direction: column; align-items: flex-start; }
</style>
