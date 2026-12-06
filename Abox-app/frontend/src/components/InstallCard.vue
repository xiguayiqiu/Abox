<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { Events } from "@wailsio/runtime";
import MIcon from "./MIcon.vue";
import { InstallService } from "../../bindings/aboxapp";
import { toast, useDialogBack, ver } from "../store";

const status = ref<any>(null);
const e2fs = ref<any>(null);
const lastError = ref("");
const showProbe = ref(false);
const loading = ref(false);
const busy = ref("");
const confirmReboot = ref(false);
useDialogBack(confirmReboot, () => (confirmReboot.value = false));

// 实时安装日志（install:log 事件）
const logOpen = ref(false);
useDialogBack(logOpen, () => (logOpen.value = false));
const logSession = ref("");
const logLines = ref<{ ts: string; kind: string; line: string }[]>([]);
const logBox = ref<HTMLElement | null>(null);
let offLog: (() => void) | null = null;

function startLog(session: string, title: string) {
  logSession.value = session;
  logLines.value = [{ ts: now(), kind: "info", line: `— ${title} —` }];
  logOpen.value = true;
}

function now() {
  return new Date().toLocaleTimeString("zh-CN", { hour12: false });
}

function appendLog(p: any) {
  if (!p || p.session !== logSession.value) return;
  logLines.value.push({ ts: p.ts, kind: p.kind, line: p.line });
  nextTick(() => {
    if (logBox.value) logBox.value.scrollTop = logBox.value.scrollHeight;
  });
}

// Go 端单参数 Emit 会把负载直接作为 ev.data（非数组），多参数才是数组。
function eventPayload(ev: any) {
  const d = ev?.data;
  return Array.isArray(d) ? d[0] : d;
}

const moduleInstalled = computed(() => (status.value?.modulePaths?.length ?? 0) > 0);
const versionMismatch = computed(() => {
  const s = status.value;
  return s?.moduleVersion && s?.embeddedVersion && s.moduleVersion !== s.embeddedVersion;
});

async function refresh() {
  loading.value = true;
  try {
    const [res, e2] = await Promise.all([InstallService.Status(), InstallService.E2fsStatus()]);
    status.value = res.data;
    e2fs.value = e2.data;
    lastError.value = res.error || "";
    if (res.error) toast(res.error, "error");
  } catch (e: any) {
    toast(e?.message || "检查安装状态失败", "error");
  } finally {
    loading.value = false;
  }
}

async function installE2fs() {
  busy.value = "e2fs";
  startLog("e2fs", "安装 e2fsprogs 工具集");
  try {
    const res = await InstallService.InstallE2fs();
    toast(res.ok ? res.message || "e2fsprogs 已安装" : res.error || "安装失败", res.ok ? "info" : "error");
    if (res.ok) emit("changed");
    refresh();
  } finally {
    busy.value = "";
  }
}

async function uninstallE2fs() {
  busy.value = "e2fs";
  startLog("e2fs", "卸载 e2fsprogs 工具集");
  try {
    const res = await InstallService.UninstallE2fs();
    toast(res.ok ? res.message || "e2fsprogs 已卸载" : res.error || "卸载失败", res.ok ? "info" : "error");
    refresh();
  } finally {
    busy.value = "";
  }
}

async function quickInstall() {
  busy.value = "quick";
  startLog("quick", "快速安装 abox 到 /data/adb/abox/bin");
  try {
    const res = await InstallService.QuickInstall();
    toast(res.ok ? res.message || "已安装" : res.error || "安装失败", res.ok ? "info" : "error");
    if (res.ok) emit("changed");
    refresh();
  } finally {
    busy.value = "";
  }
}

async function installModule() {
  busy.value = "module";
  startLog("module", "安装 Magisk 模块（需 root 授权）");
  try {
    const res = await InstallService.InstallModule();
    toast(res.ok ? res.message || "模块已安装，请重启生效" : res.error || "安装失败", res.ok ? "info" : "error");
    if (res.ok) {
      confirmReboot.value = true;
      emit("changed");
    }
    refresh();
  } finally {
    busy.value = "";
  }
}

async function uninstallModule() {
  busy.value = "uninstall";
  try {
    const res = await InstallService.UninstallModule();
    toast(res.ok ? res.message || "已移除" : res.error || "卸载失败", res.ok ? "info" : "error");
    refresh();
  } finally {
    busy.value = "";
  }
}

const emit = defineEmits<{ (e: "changed"): void }>();

onMounted(() => {
  refresh();
  offLog = Events.On("install:log", (ev: any) => {
    appendLog(eventPayload(ev));
  });
});

onBeforeUnmount(() => offLog?.());

defineExpose({ refresh });
</script>

<template>
  <div class="card card-filled">
    <div class="row-between">
      <span class="title-md">Abox 安装</span>
      <button class="icon-btn" @click="refresh" :disabled="loading"><MIcon name="refresh" /></button>
    </div>
    <div v-if="loading && !status" class="row" style="padding: 8px 0"><span class="spinner" /> 正在检查设备状态…</div>
    <template v-else-if="status">
      <div v-if="!status.suOk" class="body-sm" style="color: var(--m3-error); margin: 8px 0">
        未获得 Root：{{ lastError || "su 不可用或未授权" }}
        <button class="btn btn-text btn-sm" @click="showProbe = !showProbe">{{ showProbe ? "收起诊断" : "查看诊断" }}</button>
      </div>
      <div v-else class="kv"><span class="k">Root</span><span class="v">
        <span class="chip chip-running"><span class="dot" />已授权</span>
        <span v-if="status.suResolved" class="mono muted" style="margin-left: 6px">{{ status.suResolved }}</span>
      </span></div>
      <div v-if="showProbe" class="probe mono">{{ status.suProbeLog || lastError || "（无探测记录：su 已就绪或使用了手动配置的路径）" }}</div>
      <div class="kv"><span class="k">Magisk 模块</span><span class="v">
        <template v-if="moduleInstalled">
          <span class="chip" :class="status.moduleDisabled ? 'chip-stale' : 'chip-running'">
            <span class="dot" />{{ status.moduleDisabled ? "已禁用/待移除" : "已安装" }}
          </span>
          <span v-if="status.moduleVersion" class="mono muted"> {{ ver(status.moduleVersion) }}</span>
          <span v-if="versionMismatch" class="chip chip-stale" style="margin-left: 6px"><span class="dot" />App 内置 {{ ver(status.embeddedVersion) }}</span>
        </template>
        <span v-else class="chip chip-stopped"><span class="dot" />未安装</span>
        <span v-if="!moduleInstalled && status.embeddedVersion" class="muted mono"> App 内置 {{ ver(status.embeddedVersion) }}</span>
      </span></div>
      <div class="kv"><span class="k">/system/bin/abox</span><span class="v">
        <span v-if="status.systemInstalled" class="chip chip-running"><span class="dot" />存在</span>
        <span v-else class="chip chip-stopped">不存在</span>
      </span></div>
      <div class="kv"><span class="k">/data/adb/abox/bin/abox</span><span class="v">
        <span v-if="status.persistentInstalled" class="chip chip-running"><span class="dot" />存在</span>
        <span v-else class="chip chip-stopped">不存在</span>
      </span></div>
      <div class="kv"><span class="k">/data/local/tmp/abox<span class="muted">（旧位置）</span></span><span class="v">
        <span v-if="status.tmpInstalled" class="chip chip-stale"><span class="dot" />重启会被清</span>
        <span v-else class="chip chip-stopped">不存在</span>
      </span></div>
      <div v-if="status.systemVersion" class="kv"><span class="k">已装版本</span><span class="v mono">{{ status.systemVersion }}</span></div>
      <div v-if="status.managers?.length" class="kv"><span class="k">Root 管理器</span><span class="v mono">{{ status.managers.join(", ") }}</span></div>

      <div class="row" style="margin-top: 12px; flex-wrap: wrap; gap: 8px">
        <button class="btn btn-filled btn-sm" :disabled="busy !== '' || !status.suOk" @click="quickInstall">
          <span v-if="busy === 'quick'" class="spinner" /><MIcon v-else name="play" :size="16" />
          {{ status.persistentInstalled ? "重新安装到 /data/adb/abox" : "快速安装 (root)" }}
        </button>
        <button class="btn btn-tonal btn-sm" :disabled="busy !== '' || !status.suOk || !status.hasEmbedded" @click="installModule">
          <span v-if="busy === 'module'" class="spinner" /><MIcon v-else name="box" :size="16" />
          {{ moduleInstalled ? (versionMismatch ? "更新 Magisk 模块" : "重装 Magisk 模块") : "安装 Magisk 模块 (root)" }}
        </button>
        <button v-if="moduleInstalled" class="btn btn-text btn-sm" style="color: var(--m3-error)" :disabled="busy !== ''" @click="uninstallModule">
          <MIcon name="delete" :size="16" /> 卸载模块
        </button>
        <button v-if="logLines.length" class="btn btn-text btn-sm" @click="logOpen = true">
          <MIcon name="terminal" :size="16" /> 安装日志
        </button>
      </div>
      <p class="body-sm muted" style="margin-top: 8px">
        快速安装免重启立即可用；模块安装把 abox 放进 /system/bin（进 PATH），需要重启。
      </p>

      <div class="divider"></div>

      <div class="row-between">
        <span class="title-sm">e2fsprogs 工具集</span>
        <span class="chip" :class="e2fs?.installed ? 'chip-running' : 'chip-stopped'">
          <span class="dot" />{{ e2fs?.installed ? "已安装" : "未安装" }}
        </span>
      </div>
      <div class="kv"><span class="k">版本</span><span class="v mono">
        {{ e2fs?.version || e2fs?.embeddedVersion || "-" }}
        <span v-if="e2fs?.embeddedVersion" class="muted">（内置 {{ ver(e2fs.embeddedVersion) }}）</span>
      </span></div>
      <div v-if="e2fs?.found?.length" class="kv"><span class="k">已检测到</span><span class="v mono">{{ e2fs.found.join(", ") }}</span></div>
      <div class="row" style="margin-top: 8px; flex-wrap: wrap; gap: 8px">
        <button class="btn btn-tonal btn-sm" :disabled="busy !== '' || !status.suOk || !e2fs?.hasEmbedded" @click="installE2fs">
          <span v-if="busy === 'e2fs'" class="spinner" /><MIcon v-else name="box" :size="16" />
          {{ e2fs?.installed ? "更新 e2fsprogs" : "安装 e2fsprogs (root)" }}
        </button>
        <button v-if="e2fs?.installed" class="btn btn-text btn-sm" style="color: var(--m3-error)" :disabled="busy !== '' || !status.suOk" @click="uninstallE2fs">
          <MIcon name="delete" :size="16" /> 卸载 e2fsprogs
        </button>
      </div>
      <p class="body-sm muted" style="margin-top: 6px">
        新版 abox 已内置 mke2fs/e2fsck/resize2fs/debugfs/dumpe2fs/tune2fs（首次用到时解包到
        ABOX_HOME/e2fs），磁盘工具不再依赖本行；这里只用于设备上还是旧版 abox，
        或希望容器内也能直接调用这些工具的场景。装到
        {{ e2fs?.dir || "/data/adb/abox/bin" }}。
      </p>
    </template>
    <template v-else>
      <div class="body-sm" style="margin: 8px 0">
        {{ lastError || "无法读取设备状态" }}
      </div>
      <button class="btn btn-outlined btn-sm" @click="refresh" :disabled="loading">
        <MIcon name="refresh" :size="16" /> 重新检查
      </button>
    </template>

    <!-- 实时安装日志 -->
    <div v-if="logOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">
          安装日志
          <span v-if="busy !== ''" class="spinner" style="margin-left: 8px; vertical-align: middle" />
        </div>
        <div ref="logBox" class="logbox mono">
          <div v-for="(l, idx) in logLines" :key="idx" class="log-line" :class="'k-' + l.kind">
            <span class="log-ts">{{ l.ts }}</span> {{ l.line }}
          </div>
          <div v-if="busy !== ''" class="muted" style="padding: 6px 0">执行中…（首次会弹 Root 授权，请允许）</div>
        </div>
        <div class="dlg-actions">
          <button v-if="busy === ''" class="btn btn-text" @click="refresh(); startLog(logSession, '重新检查后再次尝试')">重试</button>
          <button class="btn btn-filled" @click="logOpen = false">关闭</button>
        </div>
      </div>
    </div>

    <div v-if="confirmReboot" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">模块已安装</div>
        <div class="dlg-body">重启手机后 <span class="mono">/system/bin/abox</span> 才会生效。也可以先用“快速安装”免重启使用。</div>
        <div class="dlg-actions">
          <button class="btn btn-filled" @click="confirmReboot = false">知道了</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.divider { height: 1px; background: var(--m3-outline-variant); margin: 16px 0 12px; }
.logbox {
  background: var(--m3-surface-container-lowest);
  border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-sm);
  padding: 10px 12px;
  margin-bottom: 16px;
  font-size: 11px;
  line-height: 17px;
  max-height: 45vh;
  min-height: 120px;
  overflow-y: auto;
  white-space: pre-wrap;
  word-break: break-all;
}
.log-ts { color: var(--m3-on-surface-variant); margin-right: 4px; }
.k-fail { color: var(--m3-error); }
.k-ok { color: var(--m3-success); }
.k-cmd { color: var(--m3-primary); }
.k-out { color: var(--m3-on-surface-variant); }
.probe {
  background: var(--m3-surface-container-highest);
  border-radius: var(--m3-shape-sm);
  padding: 10px 12px;
  margin: 8px 0;
  font-size: 11px;
  line-height: 16px;
  word-break: break-all;
  max-height: 160px;
  overflow-y: auto;
}
</style>
