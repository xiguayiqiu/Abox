<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import InstallCard from "./InstallCard.vue";
import { AboxService } from "../../bindings/aboxapp";
import { fmtTime, stateChip, stateLabel, useDialogBack, useMsg } from "../store";
import { t } from "../i18n";

const { msg, setErr, clear } = useMsg();

const emit = defineEmits<{ (e: "goto", tab: string): void }>();

// 从 "abox version v0.1-beta (2026-...)" 里只取版本号 v0.1-beta
const versionShort = computed(() => {
  const raw = String(info.value?.version || "");
  const m = raw.match(/v?\d+\.\d+[.\d\w-]*[^\s)]*/);
  return m ? m[0] : raw.replace(/^abox version\s*/i, "").replace(/\s*\(.*$/, "").trim() || "-";
});

const sourceLabel = (s: string) =>
  ({ ext4: t("status.source_ext4"), rootfs: t("status.source_rootfs"), dir: t("status.source_rootfs"), image: t("status.source_ext4") }[s] || s);
const networkLabel = (n: string) =>
  ({ none: t("status.net_none"), shared: t("status.net_shared"), isolated: t("status.net_isolated") }[n] || n);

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
    if (chk.error) setErr(chk.error);
  } catch (e: any) {
    setErr(e?.message || t("status.refresh_failed"));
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
    if (res.error) setErr(res.error);
  } finally {
    doctorLoading.value = false;
  }
}

async function stopAll() {
  const res = await AboxService.StopAll();
  if (!res.ok) setErr(res.error || t("status.stop_all_failed"));
  refresh();
}

const running = () => instances.value.filter((i) => i.state === "running");

onMounted(refresh);
</script>

<template>
  <div>
    <InlineError v-if="msg" :text="msg.text" :kind="msg.kind" @dismiss="clear()" />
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
            <span class="stat-dot run"></span>{{ t("status.running") }}
          </div>
        </div>
        <div class="stat-sep"></div>
        <div class="stat">
          <div class="stat-num">{{ instances.length }}</div>
          <div class="stat-cap">
            <span class="stat-dot reg"></span>{{ t("status.registered") }}
          </div>
        </div>
        <div class="stat-sep"></div>
        <div class="stat">
          <div class="stat-num" :class="{ dim: !check?.runnable && check }">
            {{ check ? (check.runnable ? "✓" : "!") : "–" }}
          </div>
          <div class="stat-cap">
            <span class="stat-dot" :class="check?.runnable ? 'ok' : check ? 'warn' : 'na'"></span>{{ t("status.runnable") }}
          </div>
        </div>
      </div>
    </div>

    <!-- 未安装 abox 时给出安装入口 -->
    <InstallCard v-if="info && !info.found" @changed="refresh" />

    <!-- 环境 -->
    <div class="card card-filled env-card">
      <div class="card-head">
        <span class="title-md">{{ t("status.env_title") }}</span>
        <button class="icon-btn" @click="refresh" :disabled="loading"><MIcon name="refresh" /></button>
      </div>
      <div v-if="loading" class="row" style="padding: 8px 0"><span class="spinner" /> {{ t("status.checking") }}</div>
      <template v-else>
        <div class="env-row">
          <span class="env-k">{{ t("status.env_binary") }}</span>
          <span class="env-v mono">{{ info?.aboxPath || t("status.env_not_found") }}</span>
        </div>
        <div class="env-row">
          <span class="env-k">{{ t("status.env_runnable") }}</span>
          <span class="env-v">
            <span v-if="check?.runnable" class="chip chip-running"><span class="dot" />{{ t("status.runnable") }}</span>
            <span v-else-if="check" class="chip chip-error"><span class="dot" />{{ t("status.not_runnable") }}</span>
            <span v-else class="chip chip-stopped">{{ t("status.unknown") }}</span>
          </span>
        </div>
        <div v-if="check?.sources?.length" class="env-row">
          <span class="env-k">{{ t("status.env_sources") }}</span>
          <span class="env-v chip-row">
            <span v-for="s in check.sources" :key="s" class="chip">{{ sourceLabel(s) }}</span>
          </span>
        </div>
        <div v-if="check?.network?.length" class="env-row">
          <span class="env-k">{{ t("status.env_network") }}</span>
          <span class="env-v chip-row">
            <span v-for="n in check.network" :key="n" class="chip">{{ networkLabel(n) }}</span>
          </span>
        </div>
        <div v-if="check?.suggest" class="env-suggest">
          <div class="env-k">{{ t("status.env_suggest") }}</div>
          <code class="cmd mono">{{ check.suggest }}</code>
        </div>
        <button class="btn btn-outlined btn-sm doctor-btn" @click="runDoctor"><MIcon name="search" :size="16" /> {{ t("status.doctor_btn") }}</button>
      </template>
    </div>

    <!-- 实例列表摘要 -->
    <div class="section-title">{{ t("status.instances_title") }}</div>
    <div v-if="!instances.length" class="empty-card">
      <div class="empty-icon"><MIcon name="disk" :size="28" /></div>
      <div class="title-sm">{{ t("status.empty_title") }}</div>
      <div class="body-sm muted">{{ t("status.empty_desc") }}</div>
      <button class="btn btn-filled" style="margin-top: 16px" @click="emit('goto', 'containers')">
        <MIcon name="add" :size="18" /> {{ t("status.empty_cta") }}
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
        <div class="body-sm muted" style="margin-top: 2px">{{ t("status.created_at", { time: fmtTime(inst.created_at) }) }}</div>
      </div>
      <button v-if="instances.length > 3" class="btn btn-text" @click="emit('goto', 'containers')">
        {{ t("status.view_all", { count: instances.length }) }} <MIcon name="chevron" :size="16" />
      </button>
    </div>

    <!-- 快捷操作 -->
    <div class="section-title">{{ t("status.quick_title") }}</div>
    <div class="card card-filled quick">
      <button class="list-item qa-item" @click="emit('goto', 'containers')">
        <span class="li-graphic"><MIcon name="play" /></span>
        <span class="li-text"><span class="li-title">{{ t("status.quick_manage") }}</span><span class="li-support">{{ t("status.quick_manage_desc") }}</span></span>
        <MIcon name="chevron" class="qa-chev" />
      </button>
      <button v-if="running().length" class="list-item qa-item danger" @click="stopAll">
        <span class="li-graphic"><MIcon name="power" /></span>
        <span class="li-text"><span class="li-title">{{ t("status.quick_stop_all") }}</span><span class="li-support">abox stop all</span></span>
      </button>
    </div>

    <!-- doctor 对话框 -->
    <div v-if="doctorOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">{{ t("status.doctor_title") }}</div>
        <div v-if="doctorLoading" class="row"><span class="spinner" /> {{ t("status.doctor_running") }}</div>
        <template v-else-if="doctor">
          <div class="row" style="margin-bottom: 12px">
            <span class="chip" :class="doctor.fail ? 'chip-error' : 'chip-running'"><span class="dot" />{{ t("status.doctor_fail_count", { count: doctor.fail ?? 0 }) }}</span>
            <span class="chip" :class="doctor.warn ? 'chip-stale' : 'chip-stopped'"><span class="dot" />{{ t("status.doctor_warn_count", { count: doctor.warn ?? 0 }) }}</span>
            <span class="chip chip-stopped">{{ t("status.doctor_version", { ver: doctor.version || info?.version || "-" }) }}</span>
          </div>
          <div v-for="(c, i) in doctor.checks" :key="i" class="check-row">
            <span class="check-icon" :class="c.level === 'ok' ? 'check-ok' : c.level === 'warn' ? 'check-warn' : 'check-fail'">
              {{ c.level === "ok" ? "✓" : c.level === "warn" ? "!" : "×" }}
            </span>
            <div style="min-width: 0">
              <div class="title-sm">{{ c.name }}</div>
              <div v-if="c.info" class="body-sm muted">{{ c.info }}</div>
              <div v-if="c.fix" class="body-sm" style="color: var(--m3-primary)">{{ t("status.doctor_fix", { fix: c.fix }) }}</div>
            </div>
          </div>
        </template>
        <div v-else class="dlg-body">{{ t("status.doctor_empty") }}</div>
        <div class="dlg-actions">
          <button class="btn btn-text" @click="doctor = null; runDoctor()">{{ t("status.doctor_rerun") }}</button>
          <button class="btn btn-filled" @click="doctorOpen = false">{{ t("status.close") }}</button>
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
