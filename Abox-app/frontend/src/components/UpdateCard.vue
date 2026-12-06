<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { Events } from "@wailsio/runtime";
import MIcon from "./MIcon.vue";
import { UpdateService } from "../../bindings/aboxapp";
import { toast, useDialogBack, ver } from "../store";

const checking = ref(false);
const result = ref<any>(null);
const err = ref("");

// 发布说明对话框
const logOpen = ref(false);
const logTitle = ref("");
const logContent = ref("");
const logLoading = ref(false);
useDialogBack(logOpen, () => (logOpen.value = false));

// 下载对话框
const dlOpen = ref(false);
const dlTag = ref("");
const dlLines = ref<{ ts: string; kind: string; line: string }[]>([]);
const dlDone = ref(0);
const dlTotal = ref(0);
const dlPhase = ref(""); // idle/downloading/done/error
const dlPath = ref("");
const dlIsApk = ref(false);
useDialogBack(dlOpen, () => (dlOpen.value = false));

function fmtSize(n: number): string {
  if (!n) return "-";
  if (n > 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
  if (n > 1 << 10) return Math.round(n / 1024) + " KB";
  return n + " B";
}
function eventPayload(ev: any) {
  const d = ev?.data;
  return Array.isArray(d) ? d[0] : d;
}

async function check() {
  checking.value = true;
  err.value = "";
  try {
    const res = await UpdateService.Check();
    if (res.ok) result.value = res.data;
    else {
      err.value = res.error || "检查失败";
      toast(err.value, "error");
    }
  } catch (e: any) {
    err.value = "检查更新失败";
    toast(err.value, "error");
  } finally {
    checking.value = false;
  }
}

async function showChangelog(tag: string) {
  logTitle.value = `发布说明 · ${ver(tag)}`;
  logContent.value = "";
  logLoading.value = true;
  logOpen.value = true;
  try {
    const res = await UpdateService.Changelog(tag);
    if (res.ok && res.data) logContent.value = (res.data as any).content || "";
    else toast(res.error || "读取失败", "error");
  } catch {
    toast("读取发布说明失败", "error");
  } finally {
    logLoading.value = false;
  }
}

function startDownload(tag: string, assetName: string) {
  dlTag.value = tag;
  dlLines.value = [];
  dlDone.value = 0;
  dlTotal.value = 0;
  dlPhase.value = "downloading";
  dlPath.value = "";
  dlIsApk.value = false;
  dlOpen.value = true;
  UpdateService.Download(tag, assetName)
    .then((res: any) => {
      if (res.ok) {
        dlPhase.value = "done";
        dlPath.value = res.data?.path || "";
        dlIsApk.value = !!res.data?.isApk;
        toast(dlIsApk.value ? "APK 已下载，可在通知/文件里安装" : "已下载到 Download/Abox", "info");
      } else {
        dlPhase.value = "error";
        toast(res.error || "下载失败", "error");
      }
    })
    .catch(() => {
      dlPhase.value = "error";
      toast("下载失败", "error");
    });
}

let offUpd: (() => void) | null = null;
onMounted(() => {
  offUpd = Events.On("update:log", (ev: any) => {
    const p = eventPayload(ev);
    if (!p) return;
    if (p.kind === "progress") {
      dlDone.value = p.done || 0;
      dlTotal.value = p.total || 0;
      if (p.path) dlPath.value = p.path;
    } else {
      dlLines.value.push({ ts: p.ts, kind: p.kind, line: p.line });
    }
  });
});
onBeforeUnmount(() => offUpd?.());
</script>

<template>
  <div class="card card-filled set-card">
    <div class="set-row switch-row">
      <div>
        <div class="set-title">检查更新</div>
        <div class="set-sub">github.com/xiguayiqiu/Abox · Releases</div>
      </div>
      <button class="btn btn-tonal btn-sm" :disabled="checking" @click="check">
        <span v-if="checking" class="spinner" /><MIcon v-else name="refresh" :size="16" /> 检查
      </button>
    </div>

    <template v-if="result">
      <div class="set-row">
        <div class="kv" style="padding:0"><span class="k">当前版本</span><span class="v mono">{{ ver(result.current) }}</span></div>
      </div>
      <div class="set-row">
        <div class="kv" style="padding:0">
          <span class="k">最新版本</span>
          <span class="v mono">
            {{ ver(result.latest) }}
            <span v-if="result.hasUpdate" class="chip chip-stale" style="margin-left: 6px"><span class="dot" />可更新</span>
            <span v-else class="chip chip-running" style="margin-left: 6px"><span class="dot" />已最新</span>
          </span>
        </div>
      </div>

      <div class="set-row" v-if="result.releases?.length">
        <div class="set-title" style="margin-bottom: 8px">发布版本</div>
        <div v-for="r in result.releases" :key="r.tag" class="rel-row">
          <div class="rel-info">
            <span class="rel-tag mono">{{ ver(r.tag) }}</span>
            <span class="rel-date muted">{{ r.date }}</span>
          </div>
          <div class="row" style="gap: 6px">
            <button class="btn btn-text btn-sm" @click="showChangelog(r.tag)">日志</button>
            <button class="btn btn-filled btn-sm" @click="startDownload(r.tag, '')">
              <MIcon name="send" :size="14" /> {{ r.hasApk ? '更新' : '下载' }}
            </button>
          </div>
        </div>
      </div>
    </template>
    <div v-else-if="err" class="set-row body-sm" style="color: var(--m3-error)">{{ err }}</div>

    <!-- 发布说明对话框 -->
    <div v-if="logOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">{{ logTitle }}</div>
        <div v-if="logLoading" class="row"><span class="spinner" /> 加载中…</div>
        <pre v-else class="changelog mono">{{ logContent || "（空）" }}</pre>
        <div class="dlg-actions"><button class="btn btn-filled" @click="logOpen = false">关闭</button></div>
      </div>
    </div>

    <!-- 下载对话框 -->
    <div v-if="dlOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">下载 {{ ver(dlTag) }}</div>
        <div class="dl-progress">
          <div class="row-between body-sm">
            <span>{{ dlPhase === 'done' ? '完成' : dlPhase === 'error' ? '失败' : '下载中' }}</span>
            <span class="mono">{{ fmtSize(dlDone) }} / {{ fmtSize(dlTotal) }}</span>
          </div>
          <div class="progress" style="margin-top: 8px">
            <div class="bar" :style="{ width: dlTotal ? Math.min(100, dlDone / dlTotal * 100) + '%' : (dlPhase === 'done' ? '100%' : '0%') }"></div>
          </div>
        </div>
        <div class="dl-log mono">
          <div v-for="(l, i) in dlLines" :key="i" class="dl-line" :class="'k-' + l.kind">
            <span class="dl-ts">{{ l.ts }}</span> {{ l.line }}
          </div>
        </div>
        <div v-if="dlPhase === 'done' && dlIsApk" class="body-sm" style="color: var(--m3-success); margin-top: 8px">
          APK 已下载到 Download/Abox，请在文件管理器点开安装（或允许"安装未知应用"）。
        </div>
        <div class="dlg-actions" style="margin-top: 12px">
          <button v-if="dlPhase === 'error'" class="btn btn-text" @click="startDownload(dlTag, '')">重试</button>
          <button class="btn btn-filled" @click="dlOpen = false">关闭</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.rel-row { display: flex; align-items: center; justify-content: space-between; padding: 8px 0; border-bottom: 1px solid var(--m3-outline-variant); }
.rel-row:last-child { border-bottom: none; }
.rel-info { display: flex; flex-direction: column; gap: 2px; }
.rel-tag { font-size: 14px; font-weight: 500; }
.rel-date { font-size: 11px; }
.changelog {
  white-space: pre-wrap; word-break: break-word; max-height: 55vh; overflow-y: auto;
  background: var(--m3-surface-container-lowest); border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-sm); padding: 12px; font-size: 12px; line-height: 18px; margin-bottom: 12px;
}
.dl-progress { margin-bottom: 12px; }
.dl-log {
  background: var(--m3-surface-container-lowest); border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-sm); padding: 10px 12px; font-size: 11px; line-height: 16px;
  max-height: 200px; overflow-y: auto; word-break: break-all;
}
.dl-ts { color: var(--m3-on-surface-variant); margin-right: 4px; }
.k-fail { color: var(--m3-error); }
.k-ok { color: var(--m3-success); }
.k-fetching, .k-cmd { color: var(--m3-primary); }
</style>
