<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { Events } from "@wailsio/runtime";
import MIcon from "./MIcon.vue";
import { CloudService } from "../../bindings/aboxapp";
import { distroBrand } from "../distroBrand";
import { distroLogos, type DistroLogo } from "../distroLogos";
import { toast, useDialogBack } from "../store";

const brand = distroBrand;
const logo = (name: string): DistroLogo | null => distroLogos[name.toLowerCase()] || null;

const emit = defineEmits<{ (e: "downloaded", path: string): void }>();

const open = ref(false);
useDialogBack(open, () => (open.value = false));
const step = ref<"distro" | "series" | "detail">("distro");
const loading = ref(false);

const distros = ref<string[]>([]);
const series = ref<string[]>([]);
const selDistro = ref("");
const selSeries = ref("");
const image = ref<any>(null);

const dlPhase = ref("");
const dlDone = ref(0);
const dlTotal = ref(0);
const dlPath = ref("");
let offProgress: (() => void) | null = null;

function fmtSize(n: number): string {
  if (!n) return "-";
  if (n > 1 << 30) return (n / (1 << 30)).toFixed(1) + " GB";
  if (n > 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
  return Math.round(n / 1024) + " KB";
}

function openRepo() {
  open.value = true;
  if (!distros.value.length) loadDistros();
}

async function loadDistros() {
  loading.value = true;
  step.value = "distro";
  try {
    const res = await CloudService.Distros();
    distros.value = Array.isArray(res.data) ? res.data : [];
    if (res.error) toast(res.error, "error");
  } catch (e: any) {
    toast(e?.message || "加载发行版失败（需联网）", "error");
  } finally {
    loading.value = false;
  }
}

async function pickDistro(d: string) {
  selDistro.value = d;
  selSeries.value = "";
  image.value = null;
  loading.value = true;
  step.value = "series";
  try {
    const res = await CloudService.Series(d);
    series.value = Array.isArray(res.data) ? res.data : [];
    if (res.error) toast(res.error, "error");
  } finally {
    loading.value = false;
  }
}

async function pickSeries(s: string) {
  selSeries.value = s;
  image.value = null;
  dlPhase.value = "";
  loading.value = true;
  step.value = "detail";
  try {
    const res = await CloudService.Latest(selDistro.value, s);
    if (res.ok) image.value = res.data;
    else toast(res.error || "无可用 arm 镜像", "error");
  } catch (e: any) {
    toast(e?.message || "解析失败", "error");
  } finally {
    loading.value = false;
  }
}

async function download() {
  dlPhase.value = "fetching";
  dlDone.value = 0;
  dlTotal.value = image.value?.size || 0;
  try {
    const res = await CloudService.Download(selDistro.value, selSeries.value, "");
    if (!res.ok) toast(res.error || "下载失败", "error");
  } catch (e: any) {
    dlPhase.value = "error";
    toast(e?.message || "下载失败", "error");
  }
}

function eventPayload(ev: any) {
  const d = ev?.data;
  return Array.isArray(d) ? d[0] : d;
}

function useAsRootfs() {
  if (dlPath.value) emit("downloaded", dlPath.value);
  open.value = false;
}

onMounted(() => {
  offProgress = Events.On("cloud:progress", (ev: any) => {
    const p = eventPayload(ev);
    if (!p) return;
    dlPhase.value = p.phase;
    dlDone.value = p.done || 0;
    dlTotal.value = p.total || 0;
    if (p.path) dlPath.value = p.path;
    if (p.phase === "done") toast(`rootfs 已下载：${p.path}`);
    if (p.phase === "error" && p.error) toast(p.error, "error");
  });
});
onBeforeUnmount(() => offProgress?.());

defineExpose({ open: openRepo });
</script>

<template>
  <div v-if="open" class="dialog-scrim">
    <div class="m3-dialog cloud-dialog">
      <div class="cloud-header">
        <div class="cloud-title-row">
          <button v-if="step !== 'distro'" class="icon-btn" style="margin-left: -8px"
            @click="step = step === 'detail' ? 'series' : 'distro'">
            <MIcon name="chevron" style="transform: rotate(180deg)" />
          </button>
          <span class="cloud-title">云仓库</span>
        </div>
        <div class="cloud-sub">images.linuxcontainers.org</div>
      </div>

      <div v-if="loading && step !== 'detail'" class="row" style="padding: 16px 0; justify-content: center">
        <span class="spinner" /> 加载中…
      </div>

      <!-- 发行版 -->
      <div v-else-if="step === 'distro'" class="cloud-list">
        <div v-for="d in distros" :key="d" class="list-item" @click="pickDistro(d)">
          <span class="brand-avatar" :class="{ 'has-logo': logo(d) }" :style="{ background: logo(d) ? '#ffffff' : brand(d).color, color: brand(d).fg }">
            <svg v-if="logo(d)" viewBox="0 0 24 24" width="24" height="24" xmlns="http://www.w3.org/2000/svg">
              <path :fill="logo(d)!.color" :d="logo(d)!.path" />
            </svg>
            <template v-else>{{ brand(d).short }}</template>
          </span>
          <span class="li-text"><span class="li-title">{{ d }}</span></span>
          <MIcon name="chevron" class="chev" />
        </div>
        <div v-if="!distros.length" class="muted" style="padding: 24px; text-align: center">没有列表（检查网络）</div>
      </div>

      <!-- 版本 -->
      <div v-else-if="step === 'series'" class="cloud-list">
        <div class="body-sm muted" style="padding: 4px 8px 8px">{{ selDistro }}</div>
        <div v-for="s in series" :key="s" class="list-item" @click="pickSeries(s)">
          <span class="li-text"><span class="li-title">{{ s }}</span></span>
          <MIcon name="chevron" class="chev" />
        </div>
        <div v-if="!series.length" class="muted" style="padding: 24px; text-align: center">没有版本</div>
      </div>

      <!-- 详情 / 下载 -->
      <div v-else class="detail">
        <div class="title-md">{{ selDistro }} {{ selSeries }}</div>
        <div v-if="image" class="meta">
          <div class="kv"><span class="k">架构</span><span class="v mono">{{ image.arch }}</span></div>
          <div class="kv"><span class="k">变体</span><span class="v mono">{{ image.variant }}</span></div>
          <div class="kv"><span class="k">构建</span><span class="v mono">{{ image.build }}</span></div>
          <div class="kv"><span class="k">大小</span><span class="v mono">{{ fmtSize(image.size) }}</span></div>
        </div>
        <div v-else-if="!loading" class="muted" style="padding: 16px 0">该发行版/版本没有可用的 arm rootfs。</div>

        <div v-if="dlPhase" class="dl">
          <div class="row-between body-sm">
            <span>{{ dlPhase === 'done' ? '完成' : dlPhase === 'error' ? '失败' : '下载中' }}</span>
            <span class="mono">{{ fmtSize(dlDone) }} / {{ fmtSize(dlTotal) }}</span>
          </div>
          <div class="progress" style="margin-top: 8px">
            <div class="bar" :style="{ width: dlTotal ? Math.min(100, dlDone / dlTotal * 100) + '%' : (dlPhase === 'done' ? '100%' : '0%') }"></div>
          </div>
          <div v-if="dlPath" class="mono muted" style="margin-top: 8px; word-break: break-all">{{ dlPath }}</div>
        </div>

        <div class="dlg-actions" style="margin-top: 16px">
          <button v-if="dlPhase === 'done'" class="btn btn-filled" @click="useAsRootfs">
            <MIcon name="check" :size="18" /> 用作 rootfs
          </button>
          <button v-else class="btn btn-filled" :disabled="!image || dlPhase === 'downloading' || dlPhase === 'fetching'" @click="download">
            <span v-if="dlPhase === 'downloading' || dlPhase === 'fetching'" class="spinner" />
            <MIcon v-else name="send" :size="18" /> 下载 rootfs
          </button>
          <button class="btn btn-text" @click="open = false">关闭</button>
        </div>
        <p class="body-sm muted" style="margin-top: 10px">下载到 /sdcard/Download/Abox/rootfs/，首次会请求 Root 授权。可用于「磁盘工具 → 注入」。</p>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cloud-dialog { max-height: 80vh; display: flex; flex-direction: column; }
.cloud-header { margin-bottom: 12px; }
.cloud-title-row { display: flex; align-items: center; gap: 4px; }
.cloud-title { font-size: 24px; font-weight: 500; white-space: nowrap; }
.cloud-sub { font-size: 12px; color: var(--m3-on-surface-variant); margin-top: 2px; padding-left: 2px; }
.grow { flex: 1; }
.chev { color: var(--m3-on-surface-variant); }
.cloud-list { overflow-y: auto; max-height: 55vh; margin: 0 -8px; }
.brand-avatar {
  width: 40px;
  height: 40px;
  flex-shrink: 0;
  border-radius: var(--m3-shape-full);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
  font-weight: 700;
  letter-spacing: .3px;
  box-shadow: 0 1px 2px rgba(0, 0, 0, .25);
}
.brand-avatar.has-logo svg { display: block; }
.detail { display: flex; flex-direction: column; }
.meta { margin: 12px 0; }
.dl { margin-top: 12px; }
</style>
