<script setup lang="ts">
import { onMounted, ref } from "vue";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import PathPicker from "./PathPicker.vue";
import CloudRepo from "./CloudRepo.vue";
import { AboxService, ProfileService } from "../../bindings/aboxapp";
import { t } from "../i18n";
import { fmtTime, netLabel, state, stateChip, stateLabel, useDialogBack } from "../store";

// App 内不显示浮动气泡，启停/卸载的失败就落在页面顶部这条里。
const actionError = ref("");

const loading = ref(false);
const showAll = ref(false);
const instances = ref<any[]>([]);

const detail = ref<any>(null);
const detailLoading = ref(false);

const startOpen = ref(false);
const starting = ref(false);
const unpacking = ref(false);
const form = ref({
  name: "",
  source: "",
  net: true,
  dns: "",
  shares: "",
  shell: "",
  saveProfile: true,
});

const profiles = ref<any[]>([]);
async function loadProfiles() {
  const res = await ProfileService.List();
  profiles.value = Array.isArray(res.data) ? res.data : [];
}
function instState(name: string): string {
  const it = instances.value.find((i) => i.name === name);
  return it ? it.state : "";
}
function buildReq(f: any) {
  return {
    name: f.name,
    source: f.source,
    net: f.net,
    dns: f.dns,
    shell: f.shell || "",
    shares: String(f.shares || "").split("\n").map((s: string) => s.trim()).filter(Boolean),
  };
}
async function startProfile(name: string) {
  const res = await ProfileService.Start(name);
  actionError.value = res.ok ? "" : res.error || t("containers.start_failed", { name });
  if (res.ok) refresh();
}
async function deleteProfile(name: string) {
  const res = await ProfileService.Delete(name);
  if (!res.ok) actionError.value = res.error || t("containers.delete_profile_failed", { name });
  loadProfiles();
}
function editProfile(pr: any) {
  form.value = {
    name: pr.name,
    source: pr.source,
    net: pr.net !== false,
    dns: pr.dns || "",
    shares: (pr.shares || []).join("\n"),
    shell: pr.shell || "",
    saveProfile: true,
  };
  startOpen.value = true;
}

const pathPicker = ref<any>(null);
const cloudRepo = ref<any>(null);
let pickHandler: ((p: string, isDir: boolean) => void) | null = null;

function onCloudDownloaded(path: string) {
  // 云仓库下载完的 rootfs 压缩包直接回填到新建容器表单
  openStart();
  form.value.source = path;
}

function browseTo(
  handler: (p: string, isDir: boolean) => void,
  opts: { filter: "rootfs" | "dir" | "any"; start?: string; title?: string },
) {
  pickHandler = handler;
  pathPicker.value?.open(opts);
}

function onPathPicked(p: string, isDir: boolean) {
  pickHandler?.(p, isDir);
  pickHandler = null;
}

useDialogBack(startOpen, () => (startOpen.value = false));
useDialogBack(detail, () => (detail.value = null));

async function refresh() {
  loading.value = true;
  try {
    const res = await AboxService.Instances(showAll.value);
    instances.value = Array.isArray(res.data) ? res.data : [];
    actionError.value = res.error || "";
  } catch (e: any) {
    actionError.value = e?.message || t("containers.load_instances_failed");
  } finally {
    loading.value = false;
  }
}

async function openDetail(name: string) {
  detailLoading.value = true;
  detail.value = { name };
  try {
    const res = await AboxService.InstanceDetail(name);
    if (res.ok) detail.value = { name, ...(res.data as any) };
    else actionError.value = res.error || t("containers.detail_failed", { name });
  } finally {
    detailLoading.value = false;
  }
}

async function doStop(name: string, force = false) {
  const res = await AboxService.Stop(name, force, false);
  actionError.value = res.ok ? "" : res.error || t("containers.stop_failed", { name });
  detail.value = null;
  refresh();
}

function openStart() {
  form.value = { name: "", source: "", net: state.settings.defaultNet !== false, dns: state.settings.defaultDns || "", shares: "", shell: "", saveProfile: true };
  startOpen.value = true;
}

const ARCH_EXT = [".tar", ".tar.gz", ".tgz", ".tar.xz", ".txz", ".tar.zst", ".tzst"];
function isArchive(p: string) {
  const l = p.toLowerCase();
  return ARCH_EXT.some((e) => l.endsWith(e));
}

async function doStart() {
  if (!form.value.name || !form.value.source) {
    actionError.value = t("containers.form_required");
    return;
  }
  starting.value = true;
  try {
    let req = buildReq(form.value);
    // 容器安装：压缩包来源先解到 /data/local/Abox/Roofs/<别名>，再以目录模式启动
    if (isArchive(req.source)) {
      unpacking.value = true;
      const up = await AboxService.UnpackRootfs(req.source, req.name);
      unpacking.value = false;
      if (!up.ok) {
        actionError.value = up.error || t("containers.unpack_failed", { source: req.source });
        return;
      }
      req = { ...req, source: String(up.data) };
      form.value.source = req.source;
    }
    const res = await AboxService.Start(req as any);
    if (res.ok) {
      actionError.value = "";
      if (form.value.saveProfile) {
        await ProfileService.Save(req as any);
        loadProfiles();
      }
      startOpen.value = false;
      refresh();
    } else {
      actionError.value = res.error || t("containers.start_failed", { name: form.value.name });
    }
  } finally {
    starting.value = false;
    unpacking.value = false;
  }
}


onMounted(() => {
  refresh();
  loadProfiles();
});
</script>

<template>
  <div>
    <div class="page-toolbar">
      <div class="segmented">
        <button :class="{ on: !showAll }" @click="showAll = false; refresh()">{{ t("containers.tab_active") }}</button>
        <button :class="{ on: showAll }" @click="showAll = true; refresh()">{{ t("containers.tab_all") }}</button>
      </div>
      <span class="grow"></span>
      <button class="icon-btn" @click="cloudRepo?.open()" :title="t('containers.cloud_repo')"><MIcon name="link" /></button>
      <button class="icon-btn" @click="refresh" :disabled="loading" :title="t('containers.refresh')"><MIcon name="refresh" /></button>
    </div>

    <InlineError v-if="actionError" :text="actionError" @dismiss="actionError = ''" />

    <div v-if="loading && !instances.length" class="row" style="padding: 24px; justify-content: center"><span class="spinner" /></div>

    <div v-else-if="!instances.length" class="empty-card">
      <div class="empty-icon"><MIcon name="disk" :size="28" /></div>
      <div class="title-sm">{{ t("containers.empty_title") }}</div>
      <div class="body-sm muted">{{ t("containers.empty_hint") }}</div>
    </div>

    <div
      v-for="inst in instances"
      :key="inst.name"
      class="card card-filled inst-card"
      :class="'st-' + inst.state"
      @click="openDetail(inst.name)"
    >
      <div class="inst-head">
        <span class="inst-name">{{ inst.name }}</span>
        <span class="chip" :class="stateChip(inst.state)"><span class="dot" />{{ stateLabel(inst.state) }}</span>
      </div>
      <div class="inst-meta"><span class="ellipsis">{{ inst.image }}</span></div>
      <div class="inst-chips">
        <span class="chip">{{ inst.source === "dir" ? t("containers.mode_dir") : t("containers.mode_disk") }}</span>
        <span class="chip">{{ netLabel(inst.net) }}</span>
        <span v-if="inst.loop_dev" class="chip mono">{{ inst.loop_dev }}</span>
        <span class="grow"></span>
        <MIcon name="chevron" class="inst-go" />
      </div>
    </div>

    <!-- 已保存方案：一键启动，无需重填 -->
    <template v-if="profiles.length">
      <div class="section-title">{{ t("containers.profiles_title") }}</div>
      <div v-for="pr in profiles" :key="pr.name" class="card card-outlined profile-card">
        <div class="inst-head">
          <span class="inst-name">{{ pr.name }}</span>
          <span class="chip" :class="stateChip(instState(pr.name))" v-if="instState(pr.name)">
            <span class="dot" />{{ stateLabel(instState(pr.name)) }}
          </span>
          <span class="chip" v-else>{{ pr.source?.endsWith('.ext4') ? t('containers.short_disk') : t('containers.short_dir') }}</span>
        </div>
        <div class="inst-meta"><span class="ellipsis mono">{{ pr.source }}</span></div>
        <div class="row" style="margin-top: 10px; gap: 8px">
          <button v-if="instState(pr.name) === 'running'" class="btn btn-tonal btn-sm" @click="doStop(pr.name)">
            <MIcon name="stop" :size="16" /> {{ t("containers.stop") }}
          </button>
          <button v-else class="btn btn-filled btn-sm" @click="startProfile(pr.name)"><MIcon name="play" :size="16" /> {{ t("containers.start") }}</button>
          <button class="btn btn-text btn-sm" @click="editProfile(pr)">{{ t("containers.edit") }}</button>
          <span class="grow"></span>
          <button class="icon-btn" @click="deleteProfile(pr.name)" :title="t('containers.delete_profile')"><MIcon name="delete" /></button>
        </div>
      </div>
    </template>

    <button class="fab" @click="openStart" :title="t('containers.create_container')"><MIcon name="add" /></button>

    <!-- 详情对话框 -->
    <div v-if="detail" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">{{ detail.name }}</div>
        <div v-if="detailLoading" class="row"><span class="spinner" /> {{ t("containers.loading_detail") }}</div>
        <template v-else-if="detail.meta">
          <div class="kv"><span class="k">{{ t("containers.k_state") }}</span><span class="v"><span class="chip" :class="stateChip(detail.state)"><span class="dot" />{{ stateLabel(detail.state) }}</span></span></div>
          <div class="kv"><span class="k">{{ t("containers.k_source") }}</span><span class="v mono">{{ detail.meta.image }}</span></div>
          <div class="kv"><span class="k">{{ t("containers.k_net") }}</span><span class="v">{{ netLabel(detail.meta.net) }}</span></div>
          <div v-if="detail.meta.mount" class="kv"><span class="k">{{ t("containers.k_mount") }}</span><span class="v mono">{{ detail.meta.mount }}</span></div>
          <div v-if="detail.meta.loop_dev" class="kv"><span class="k">{{ t("containers.k_block") }}</span><span class="v mono">{{ detail.meta.loop_dev }}</span></div>
          <div v-if="detail.meta.dns?.length" class="kv"><span class="k">DNS</span><span class="v mono">{{ detail.meta.dns.join(", ") }}</span></div>
          <div v-if="detail.meta.shares?.length" class="kv"><span class="k">{{ t("containers.k_shares") }}</span><span class="v mono">{{ detail.meta.shares.map((s: any) => s.host + " → " + s.guest).join("; ") }}</span></div>
          <div v-if="detail.meta.degrade_note" class="kv"><span class="k">{{ t("containers.k_degrade") }}</span><span class="v">{{ detail.meta.degrade_note }}</span></div>
          <div v-if="detail.meta.last_error" class="kv"><span class="k">{{ t("containers.k_last_error") }}</span><span class="v" style="color: var(--m3-error)">{{ detail.meta.last_error }}</span></div>

          <template v-if="detail.sessions?.length">
            <div class="section-title" style="margin-top: 12px">{{ t("containers.k_sessions") }}</div>
            <div v-for="s in detail.sessions" :key="s.id" class="kv">
              <span class="k mono">{{ s.id }}{{ s.tty ? " (tty)" : "" }}</span>
              <span class="v muted">{{ t("containers.session_meta", { clients: s.clients, buffered: s.buffered, count: s.clients }) }}</span>
            </div>
          </template>
        </template>
        <div v-else class="dlg-body">{{ detail.error || t("containers.no_detail") }}</div>
        <div class="dlg-actions" style="flex-wrap: wrap">
          <button class="btn btn-text" @click="detail = null">{{ t("containers.close") }}</button>
          <span class="grow"></span>
          <button class="btn btn-text" style="color: var(--m3-error)" @click="doStop(detail.name, true)">{{ t("containers.force_stop") }}</button>
          <button class="btn btn-outlined" @click="doStop(detail.name)">{{ t("containers.stop") }}</button>
        </div>
      </div>
    </div>

    <!-- 新建对话框 -->
    <div v-if="startOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">{{ t("containers.create_container") }}</div>
        <label class="field">
          <span class="field-label">{{ t("containers.f_alias") }}</span>
          <input type="text" v-model="form.name" placeholder="alpine" />
        </label>
        <label class="field">
          <span class="field-label">{{ t("containers.f_source") }}</span>
          <div class="row">
            <input type="text" v-model="form.source" placeholder="/sdcard/Download/Abox/rootfs/alpine.rootfs.tar.xz" style="flex: 1" />
            <button class="icon-btn" @click="browseTo((p) => { form.source = p; }, { filter: 'rootfs', start: form.source || '/sdcard/Download', title: t('containers.pick_source') })"><MIcon name="folder" /></button>
          </div>
          <span class="help">{{ t("containers.f_source_help") }}</span>
        </label>
        <div class="switch-row">
          <div>
            <div class="title-sm">{{ t("containers.f_net_title") }}</div>
            <div class="body-sm muted">{{ t("containers.f_net_sub") }}</div>
          </div>
          <div class="m3-switch" :class="{ on: form.net }" role="switch" @click="form.net = !form.net" />
        </div>
        <label class="field">
          <span class="field-label">{{ t("containers.f_dns") }}</span>
          <input type="text" v-model="form.dns" placeholder="223.5.5.5,114.114.114.114" />
        </label>
        <label class="field">
          <span class="field-label">{{ t("containers.f_shares") }}</span>
          <input type="text" v-model="form.shares" placeholder="/sdcard/Download" />
        </label>
        <label class="field">
          <span class="field-label">{{ t("containers.f_shell") }}</span>
          <input type="text" v-model="form.shell" placeholder="bash / zsh / /bin/bash" />
        </label>
        <div class="switch-row">
          <div>
            <div class="title-sm">{{ t("containers.f_save_profile") }}</div>
            <div class="body-sm muted">{{ t("containers.f_save_profile_sub") }}</div>
          </div>
          <div class="m3-switch" :class="{ on: form.saveProfile }" role="switch" @click="form.saveProfile = !form.saveProfile" />
        </div>
        <div class="dlg-actions">
          <button class="btn btn-text" @click="startOpen = false">{{ t("containers.cancel") }}</button>
          <button class="btn btn-filled" :disabled="starting" @click="doStart">
            <span v-if="starting" class="spinner" />
            <MIcon v-else name="play" :size="18" /> {{ unpacking ? t("containers.unpacking") : t("containers.install_and_start") }}
          </button>
        </div>
      </div>
    </div>

    <!-- 通用路径选择器 -->
    <PathPicker ref="pathPicker" @select="onPathPicked" />

    <!-- 云仓库 -->
    <CloudRepo ref="cloudRepo" @downloaded="onCloudDownloaded" />
  </div>
</template>

<style scoped>
.profile-card { padding: 14px 16px; }
.set-row { border-radius: var(--m3-shape-sm); }
</style>
