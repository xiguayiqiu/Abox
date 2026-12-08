<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { Events } from "@wailsio/runtime";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import { InstallService } from "../../bindings/aboxapp";
import { useDialogBack, useMsg } from "../store";
import { t } from "../i18n";

const { msg, setErr, setInfo, clear } = useMsg();

// abox 二进制在设备上的唯一落点，与 runner.go 的 aboxBin 一致。
const BIN = "/data/local/abox/bin/abox";

const status = ref<any>(null);
const lastError = ref("");
const showProbe = ref(false);
const loading = ref(false);
const busy = ref("");
const confirmReboot = ref(false);
const rebooting = ref(false);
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

const hasLegacy = computed(() => !!status.value?.legacyModulePresent || !!status.value?.systemBinPresent);
const nothingToClean = computed(
  () => !status.value?.installed && !status.value?.staleLinkDirs?.length && !hasLegacy.value
);

async function refresh() {
  loading.value = true;
  try {
    const res = await InstallService.Status();
    status.value = res.data;
    lastError.value = res.error || "";
    if (res.error) setErr(res.error);
  } catch (e: any) {
    setErr(e?.message || t("install.status_check_failed"));
  } finally {
    loading.value = false;
  }
}

// 落点和 PATH 链接都在 /data 上，装完当场可用：安装流程不再弹重启。
async function install() {
  busy.value = "install";
  startLog("install", t("install.log_install"));
  try {
    const res = await InstallService.Install();
    if (!res.ok) setErr(res.error || t("install.install_failed"));
    else if (res.message) setInfo(res.message);
    emit("changed");
    refresh();
  } finally {
    busy.value = "";
  }
}

// 清理后才需要追问重启：旧模块被 magic mount 挂出来的 /system/bin/abox
// 在本次开机内摘不掉，只有完整重启才彻底消失。
async function cleanup() {
  const mountViewLeft = !!status.value?.systemBinPresent;
  busy.value = "cleanup";
  startLog("cleanup", t("install.log_cleanup"));
  try {
    const res = await InstallService.Cleanup();
    if (!res.ok) setErr(res.error || t("install.cleanup_failed"));
    else if (res.message) setInfo(res.message);
    if (res.ok && mountViewLeft) confirmReboot.value = true;
    emit("changed");
    refresh();
  } finally {
    busy.value = "";
  }
}

// 发出重启后 App 自己会随框架一起被带走，正常路径看不到返回；只有失败才需要报出来。
// 失败时不关弹窗：软重启在这台机器上被拒（Magisk / KernelSU 给的上下文不同），
// 让用户当场改选硬件级重启，而不是回到卡片里再走一遍流程。
async function chooseReboot(kind: "soft" | "hard") {
  if (rebooting.value) return;
  rebooting.value = true;
  try {
    const res = await InstallService.Reboot(kind);
    if (res.ok) confirmReboot.value = false;
    else setErr(res.error || t("install.reboot_send_failed"));
  } finally {
    rebooting.value = false;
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
      <span class="title-md">{{ t("install.title") }}</span>
      <button class="icon-btn" @click="refresh" :disabled="loading"><MIcon name="refresh" /></button>
    </div>
    <div v-if="loading && !status" class="row" style="padding: 8px 0"><span class="spinner" /> {{ t("install.checking_device") }}</div>
    <template v-else-if="status">
      <div v-if="!status.suOk" class="body-sm" style="color: var(--m3-error); margin: 8px 0">
        {{ t("install.no_root", { detail: lastError || t("install.su_unavailable") }) }}
        <button class="btn btn-text btn-sm" @click="showProbe = !showProbe">{{ showProbe ? t("install.diagnostics_hide") : t("install.diagnostics_show") }}</button>
      </div>
      <div v-else class="kv"><span class="k">Root</span><span class="v">
        <span class="chip chip-running"><span class="dot" />{{ t("install.root_granted") }}</span>
        <span v-if="status.suResolved" class="mono muted" style="margin-left: 6px">{{ status.suResolved }}</span>
      </span></div>
      <div v-if="showProbe" class="probe mono">{{ status.suProbeLog || lastError || t("install.probe_empty") }}</div>
      <div class="kv"><span class="k">{{ t("install.bin_landing") }}</span><span class="v">
        <span v-if="status.installed" class="chip chip-running"><span class="dot" />{{ t("install.bin_exists") }}</span>
        <span v-else class="chip chip-stopped"><span class="dot" />{{ t("install.bin_absent") }}</span>
        <div class="mono muted">{{ BIN }}</div>
      </span></div>
      <div v-if="status.aboxVersion" class="kv"><span class="k">{{ t("install.installed_version") }}</span><span class="v mono">{{ status.aboxVersion }}</span></div>
      <div class="kv"><span class="k">{{ t("install.path_links") }}</span><span class="v">
        <span v-if="status.linkDirs?.length" class="chip chip-running"><span class="dot" />{{ status.linkDirs.join(", ") }}</span>
        <span v-else class="chip chip-stopped"><span class="dot" />{{ t("install.path_links_none") }}</span>
        <span v-if="status.staleLinkDirs?.length" class="chip chip-stale" style="margin-left: 6px"><span class="dot" />{{ t("install.path_links_stale") }}</span>
      </span></div>
      <!-- 旧模块只读探测：项目不再提供模块，装过就该清一次，不然管理器列表里多一个空转模块。 -->
      <div class="kv"><span class="k">{{ t("install.legacy_module") }}</span><span class="v">
        <span v-if="status.legacyModulePresent" class="chip chip-stale"><span class="dot" />{{ t("install.legacy_present") }}</span>
        <span v-else class="chip chip-running"><span class="dot" />{{ t("install.legacy_absent") }}</span>
        <span v-if="status.systemBinPresent" class="chip chip-stale" style="margin-left: 6px"><span class="dot" />{{ t("install.systembin_view") }} · {{ t("install.systembin_present") }}</span>
      </span></div>
      <div v-if="status.managers?.length" class="kv"><span class="k">{{ t("install.root_managers") }}</span><span class="v mono">{{ status.managers.join(", ") }}</span></div>
      <div v-if="!status.hasEmbedded" class="body-sm" style="color: var(--m3-error); margin: 8px 0">
        {{ t("install.embedded_missing") }}
      </div>

      <InlineError v-if="msg" :text="msg.text" :kind="msg.kind" @dismiss="clear()" />

      <div class="row" style="margin-top: 12px; flex-wrap: wrap; gap: 8px">
        <button class="btn btn-filled btn-sm" :disabled="busy !== '' || !status.suOk || !status.hasEmbedded" @click="install">
          <span v-if="busy === 'install'" class="spinner" /><MIcon v-else name="box" :size="16" />
          {{ status.installed ? t("install.reinstall") : t("install.install") }}
        </button>
        <button v-if="!nothingToClean" class="btn btn-text btn-sm" style="color: var(--m3-error)" :disabled="busy !== ''" @click="cleanup">
          <MIcon name="delete" :size="16" /> {{ t("install.cleanup") }}
        </button>
        <button v-if="logLines.length" class="btn btn-text btn-sm" @click="logOpen = true">
          <MIcon name="terminal" :size="16" /> {{ t("install.log_title") }}
        </button>
      </div>
      <p class="body-sm muted" style="margin-top: 8px">
        {{ t("install.hint_pre") }}<span class="mono">{{ BIN }}</span>{{ t("install.hint_post") }}
        {{ t("install.hint_rootfs") }}
      </p>
    </template>
    <template v-else>
      <div class="body-sm" style="margin: 8px 0">
        {{ lastError || t("install.state_unavailable") }}
      </div>
      <button class="btn btn-outlined btn-sm" @click="refresh" :disabled="loading">
        <MIcon name="refresh" :size="16" /> {{ t("install.recheck") }}
      </button>
    </template>

    <!-- 实时安装日志 -->
    <div v-if="logOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">
          {{ t("install.log_title") }}
          <span v-if="busy !== ''" class="spinner" style="margin-left: 8px; vertical-align: middle" />
        </div>
        <div ref="logBox" class="logbox mono">
          <div v-for="(l, idx) in logLines" :key="idx" class="log-line" :class="'k-' + l.kind">
            <span class="log-ts">{{ l.ts }}</span> {{ l.line }}
          </div>
          <div v-if="busy !== ''" class="muted" style="padding: 6px 0">{{ t("install.running_hint") }}</div>
        </div>
        <div class="dlg-actions">
          <button v-if="busy === ''" class="btn btn-text" @click="refresh(); startLog(logSession, t('install.retry_after_recheck'))">{{ t("common.retry") }}</button>
          <button class="btn btn-filled" @click="logOpen = false">{{ t("common.close") }}</button>
        </div>
      </div>
    </div>

    <!-- 仅清理旧模块残留后弹出：挂载视图只有完整重启才消失，所以不给「稍后再说」 -->
    <div v-if="confirmReboot" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">{{ t("install.reboot_title") }}</div>
        <div class="dlg-body">{{ t("install.reboot_body") }}</div>
        <div class="dlg-actions reboot-actions">
          <button class="btn btn-outlined" :disabled="rebooting" @click="chooseReboot('soft')">{{ t("install.reboot_soft") }}</button>
          <button class="btn btn-filled" :disabled="rebooting" @click="chooseReboot('hard')">{{ t("install.reboot_hard") }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 重启方式两个按钮都带取舍说明，横排会把左边挤到对话框外面；改成整宽竖排 */
.reboot-actions {
  flex-direction: column;
  align-items: stretch;
}
.reboot-actions .btn {
  width: 100%;
  justify-content: center;
  white-space: normal;
}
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
