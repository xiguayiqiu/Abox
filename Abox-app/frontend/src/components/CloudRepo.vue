<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { Events } from "@wailsio/runtime";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import { CloudService } from "../../bindings/aboxapp";
import { distroBrand } from "../distroBrand";
import { distroLogos, type DistroLogo } from "../distroLogos";
import { t } from "../i18n";
import { useDialogBack, useMsg } from "../store";

const { msg, setErr, setInfo, clear } = useMsg();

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
    if (res.error) setErr(res.error);
  } catch (e: any) {
    setErr(e?.message || t("cloud.load_distros_failed"));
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
    if (res.error) setErr(res.error);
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
    else setErr(res.error || t("cloud.no_arm_image"));
  } catch (e: any) {
    setErr(e?.message || t("cloud.parse_failed"));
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
    if (!res.ok) setErr(res.error || t("cloud.download_failed"));
  } catch (e: any) {
    dlPhase.value = "error";
    setErr(e?.message || t("cloud.download_failed"));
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
    if (p.phase === "done") setInfo(t("cloud.downloaded", { path: p.path }));
    if (p.phase === "error" && p.error) setErr(p.error);
  });
});
onBeforeUnmount(() => offProgress?.());

defineExpose({ open: openRepo });
</script>

<template>
  <div v-if="open" class="dialog-scrim">
    <div class="m3-dialog cloud-dialog">
      <InlineError v-if="msg" :text="msg.text" :kind="msg.kind" @dismiss="clear()" />
      <div class="cloud-header">
        <div class="cloud-title-row">
          <button v-if="step !== 'distro'" class="icon-btn" style="margin-left: -8px"
            @click="step = step === 'detail' ? 'series' : 'distro'">
            <MIcon name="chevron" style="transform: rotate(180deg)" />
          </button>
          <span class="cloud-title">{{ t("cloud.title") }}</span>
        </div>
        <div class="cloud-sub">images.linuxcontainers.org</div>
      </div>

      <div v-if="loading && step !== 'detail'" class="row" style="padding: 16px 0; justify-content: center">
        <span class="spinner" /> {{ t("cloud.loading") }}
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
        <div v-if="!distros.length" class="muted" style="padding: 24px; text-align: center">{{ t("cloud.empty_distros") }}</div>
      </div>

      <!-- 版本 -->
      <div v-else-if="step === 'series'" class="cloud-list">
        <div class="body-sm muted" style="padding: 4px 8px 8px">{{ selDistro }}</div>
        <div v-for="s in series" :key="s" class="list-item" @click="pickSeries(s)">
          <span class="li-text"><span class="li-title">{{ s }}</span></span>
          <MIcon name="chevron" class="chev" />
        </div>
        <div v-if="!series.length" class="muted" style="padding: 24px; text-align: center">{{ t("cloud.empty_series") }}</div>
      </div>

      <!-- 详情 / 下载 -->
      <div v-else class="detail">
        <div class="title-md">{{ selDistro }} {{ selSeries }}</div>
        <div v-if="image" class="meta">
          <div class="kv"><span class="k">{{ t("cloud.k_arch") }}</span><span class="v mono">{{ image.arch }}</span></div>
          <div class="kv"><span class="k">{{ t("cloud.k_variant") }}</span><span class="v mono">{{ image.variant }}</span></div>
          <div class="kv"><span class="k">{{ t("cloud.k_build") }}</span><span class="v mono">{{ image.build }}</span></div>
          <div class="kv"><span class="k">{{ t("cloud.k_size") }}</span><span class="v mono">{{ fmtSize(image.size) }}</span></div>
        </div>
        <div v-else-if="!loading" class="muted" style="padding: 16px 0">{{ t("cloud.no_arm_rootfs") }}</div>

        <div v-if="dlPhase" class="dl">
          <div class="row-between body-sm">
            <span>{{ dlPhase === 'done' ? t("cloud.phase_done") : dlPhase === 'error' ? t("cloud.phase_failed") : t("cloud.phase_downloading") }}</span>
            <span class="mono">{{ fmtSize(dlDone) }} / {{ fmtSize(dlTotal) }}</span>
          </div>
          <div class="progress" style="margin-top: 8px">
            <div class="bar" :style="{ width: dlTotal ? Math.min(100, dlDone / dlTotal * 100) + '%' : (dlPhase === 'done' ? '100%' : '0%') }"></div>
          </div>
          <div v-if="dlPath" class="mono muted" style="margin-top: 8px; word-break: break-all">{{ dlPath }}</div>
        </div>

        <div class="dlg-actions" style="margin-top: 16px">
          <button v-if="dlPhase === 'done'" class="btn btn-filled" @click="useAsRootfs">
            <MIcon name="check" :size="18" /> {{ t("cloud.use_as_rootfs") }}
          </button>
          <button v-else class="btn btn-filled" :disabled="!image || dlPhase === 'downloading' || dlPhase === 'fetching'" @click="download">
            <span v-if="dlPhase === 'downloading' || dlPhase === 'fetching'" class="spinner" />
            <MIcon v-else name="send" :size="18" /> {{ t("cloud.download_rootfs") }}
          </button>
          <button class="btn btn-text" @click="open = false">{{ t("cloud.close") }}</button>
        </div>
        <p class="body-sm muted" style="margin-top: 10px">{{ t("cloud.download_hint") }}</p>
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
