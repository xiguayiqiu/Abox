<script setup lang="ts">
import { inject, onMounted, ref } from "vue";
import type { Ref } from "vue";
import MIcon from "./MIcon.vue";
import PathPicker from "./PathPicker.vue";
import CloudRepo from "./CloudRepo.vue";
import { AboxService, ProfileService } from "../../bindings/aboxapp";
import { fmtTime, netLabel, state, stateChip, stateLabel, toast, useDialogBack } from "../store";

const openTerminal = inject<(name: string) => void>("openTerminal", () => {});
const terminalTarget = inject<Ref<string>>("terminalTarget", ref(""));

const loading = ref(false);
const showAll = ref(false);
const instances = ref<any[]>([]);

const detail = ref<any>(null);
const detailLoading = ref(false);

const startOpen = ref(false);
const starting = ref(false);
const form = ref({
  name: "",
  source: "",
  kind: "auto",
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
    kind: f.kind,
    net: f.net,
    dns: f.dns,
    shell: f.shell || "",
    shares: String(f.shares || "").split("\n").map((s: string) => s.trim()).filter(Boolean),
  };
}
async function startProfile(name: string) {
  const res = await ProfileService.Start(name);
  toast(res.ok ? res.message || `${name} 已启动` : res.error || "启动失败", res.ok ? "info" : "error");
  if (res.ok) refresh();
}
async function deleteProfile(name: string) {
  const res = await ProfileService.Delete(name);
  toast(res.ok ? `已删除方案 ${name}` : res.error || "删除失败", res.ok ? "info" : "error");
  loadProfiles();
}
function editProfile(pr: any) {
  form.value = {
    name: pr.name,
    source: pr.source,
    kind: pr.kind || "auto",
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
  disk.value.source = path;
  diskTab.value = "rootfs";
  diskOpen.value = true;
}

function browseTo(
  handler: (p: string, isDir: boolean) => void,
  opts: { filter: "ext4" | "rootfs" | "dir" | "any" | "image"; start?: string; title?: string },
) {
  pickHandler = handler;
  pathPicker.value?.open(opts);
}

function onPathPicked(p: string, isDir: boolean) {
  pickHandler?.(p, isDir);
  pickHandler = null;
}

// 磁盘工具（e2fsprogs + abox img）
const diskOpen = ref(false);
const diskTab = ref<"create" | "rootfs" | "resize" | "info">("create");
useDialogBack(diskOpen, () => (diskOpen.value = false));
useDialogBack(startOpen, () => (startOpen.value = false));
useDialogBack(detail, () => (detail.value = null));
const diskBusy = ref(false);
const diskOut = ref("");
const disk = ref({
  name: "",
  size: "",
  out: "/data/adb/abox",
  mkfs: true,
  force: false,
  source: "",
  target: "",
  reformat: false,
  newSize: "",
  infoPath: "",
});

async function runDisk(fn: () => Promise<any>, okMsg: string) {
  diskBusy.value = true;
  try {
    const res = await fn();
    if (res.ok) {
      toast(res.message || okMsg);
      if (res.message) diskOut.value = res.message;
    } else {
      toast(res.error || "操作失败", "error");
      diskOut.value = res.error || "";
    }
  } catch (e: any) {
    toast(e?.message || "执行失败", "error");
    diskOut.value = String(e?.message || e);
  } finally {
    diskBusy.value = false;
  }
}

function doImgCreate() {
  return runDisk(
    () => AboxService.ImgCreate(disk.value.name, disk.value.size, disk.value.out, disk.value.mkfs, disk.value.force),
    "磁盘已创建",
  );
}
function doImgRootfs() {
  return runDisk(
    () => AboxService.ImgRootfs(disk.value.source, disk.value.target, "", disk.value.reformat),
    "rootfs 已注入",
  );
}
function doImgResize() {
  return runDisk(() => AboxService.ImgResize(disk.value.target, disk.value.newSize), "磁盘已扩容");
}
function doImgInfo() {
  return runDisk(() => AboxService.ImgInfo(disk.value.infoPath), "读取完成");
}

async function refresh() {
  loading.value = true;
  try {
    const res = await AboxService.Instances(showAll.value);
    instances.value = Array.isArray(res.data) ? res.data : [];
    if (res.error) toast(res.error, "error");
  } catch (e: any) {
    toast(e?.message || "加载失败", "error");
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
    else toast(res.error || "读取详情失败", "error");
  } finally {
    detailLoading.value = false;
  }
}

async function doStop(name: string, force = false) {
  const res = await AboxService.Stop(name, force, false);
  toast(res.ok ? res.message || `已停止 ${name}` : res.error || "停止失败", res.ok ? "info" : "error");
  detail.value = null;
  refresh();
}

async function doUmount(name: string) {
  const res = await AboxService.Umount(name);
  toast(res.ok ? res.message || "已卸载" : res.error || "卸载失败", res.ok ? "info" : "error");
  refresh();
}

function openStart() {
  form.value = { name: "", source: "", kind: "auto", net: state.settings.defaultNet !== false, dns: state.settings.defaultDns || "", shares: "", shell: "", saveProfile: true };
  startOpen.value = true;
}

async function doStart() {
  if (!form.value.name || !form.value.source) {
    toast("别名与来源路径不能为空", "error");
    return;
  }
  starting.value = true;
  try {
    const res = await AboxService.Start(buildReq(form.value) as any);
    if (res.ok) {
      if (form.value.saveProfile) {
        await ProfileService.Save(buildReq(form.value) as any);
        loadProfiles();
      }
      toast(`容器 ${form.value.name} 已启动`);
      startOpen.value = false;
      refresh();
    } else {
      toast(res.error || "启动失败", "error");
    }
  } finally {
    starting.value = false;
  }
}


function gotoTerminal(name: string) {
  terminalTarget.value = name;
  detail.value = null;
  openTerminal(name);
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
        <button :class="{ on: !showAll }" @click="showAll = false; refresh()">活动</button>
        <button :class="{ on: showAll }" @click="showAll = true; refresh()">全部</button>
      </div>
      <span class="grow"></span>
      <button class="icon-btn" @click="cloudRepo?.open()" title="云仓库"><MIcon name="link" /></button>
      <button class="icon-btn" @click="diskOpen = true" title="磁盘工具"><MIcon name="disk" /></button>
      <button class="icon-btn" @click="refresh" :disabled="loading" title="刷新"><MIcon name="refresh" /></button>
    </div>

    <div v-if="loading && !instances.length" class="row" style="padding: 24px; justify-content: center"><span class="spinner" /></div>

    <div v-else-if="!instances.length" class="empty-card">
      <div class="empty-icon"><MIcon name="disk" :size="28" /></div>
      <div class="title-sm">还没有容器实例</div>
      <div class="body-sm muted">点击右下角 + 新建，或先用「磁盘工具」创建 ext4 磁盘</div>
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
        <span class="chip">{{ inst.source === "dir" ? "目录模式" : "磁盘模式" }}</span>
        <span class="chip">{{ netLabel(inst.net) }}</span>
        <span v-if="inst.loop_dev" class="chip mono">{{ inst.loop_dev }}</span>
        <span class="grow"></span>
        <MIcon name="chevron" class="inst-go" />
      </div>
    </div>

    <!-- 已保存方案：一键启动，无需重填 -->
    <template v-if="profiles.length">
      <div class="section-title">已保存方案</div>
      <div v-for="pr in profiles" :key="pr.name" class="card card-outlined profile-card">
        <div class="inst-head">
          <span class="inst-name">{{ pr.name }}</span>
          <span class="chip" :class="stateChip(instState(pr.name))" v-if="instState(pr.name)">
            <span class="dot" />{{ stateLabel(instState(pr.name)) }}
          </span>
          <span class="chip" v-else>{{ pr.source?.endsWith('.ext4') ? '磁盘' : '目录' }}</span>
        </div>
        <div class="inst-meta"><span class="ellipsis mono">{{ pr.source }}</span></div>
        <div class="row" style="margin-top: 10px; gap: 8px">
          <button v-if="instState(pr.name) === 'running'" class="btn btn-tonal btn-sm" @click="doStop(pr.name)">
            <MIcon name="stop" :size="16" /> 停止
          </button>
          <button v-else class="btn btn-filled btn-sm" @click="startProfile(pr.name)"><MIcon name="play" :size="16" /> 启动</button>
          <button class="btn btn-text btn-sm" @click="editProfile(pr)">编辑</button>
          <span class="grow"></span>
          <button class="icon-btn" @click="deleteProfile(pr.name)" title="删除方案"><MIcon name="delete" /></button>
        </div>
      </div>
    </template>

    <button class="fab" @click="openStart" title="新建容器"><MIcon name="add" /></button>

    <!-- 详情对话框 -->
    <div v-if="detail" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">{{ detail.name }}</div>
        <div v-if="detailLoading" class="row"><span class="spinner" /> 读取中…</div>
        <template v-else-if="detail.meta">
          <div class="kv"><span class="k">状态</span><span class="v"><span class="chip" :class="stateChip(detail.state)"><span class="dot" />{{ stateLabel(detail.state) }}</span></span></div>
          <div class="kv"><span class="k">来源</span><span class="v mono">{{ detail.meta.image }}</span></div>
          <div class="kv"><span class="k">网络</span><span class="v">{{ netLabel(detail.meta.net) }}</span></div>
          <div v-if="detail.meta.mount" class="kv"><span class="k">挂载点</span><span class="v mono">{{ detail.meta.mount }}</span></div>
          <div v-if="detail.meta.loop_dev" class="kv"><span class="k">块设备</span><span class="v mono">{{ detail.meta.loop_dev }}</span></div>
          <div v-if="detail.meta.dns?.length" class="kv"><span class="k">DNS</span><span class="v mono">{{ detail.meta.dns.join(", ") }}</span></div>
          <div v-if="detail.meta.shares?.length" class="kv"><span class="k">共享</span><span class="v mono">{{ detail.meta.shares.map((s: any) => s.host + " → " + s.guest).join("; ") }}</span></div>
          <div v-if="detail.meta.degrade_note" class="kv"><span class="k">退让</span><span class="v">{{ detail.meta.degrade_note }}</span></div>
          <div v-if="detail.meta.last_error" class="kv"><span class="k">最后错误</span><span class="v" style="color: var(--m3-error)">{{ detail.meta.last_error }}</span></div>

          <template v-if="detail.sessions?.length">
            <div class="section-title" style="margin-top: 12px">会话</div>
            <div v-for="s in detail.sessions" :key="s.id" class="kv">
              <span class="k mono">{{ s.id }}{{ s.tty ? " (tty)" : "" }}</span>
              <span class="v muted">{{ s.clients }} 客户端 · 缓冲 {{ s.buffered }}</span>
            </div>
          </template>
        </template>
        <div v-else class="dlg-body">{{ detail.error || "无详情（可能已被清除）" }}</div>
        <div class="dlg-actions" style="flex-wrap: wrap">
          <button class="btn btn-text" @click="detail = null">关闭</button>
          <span class="grow"></span>
          <button class="btn btn-text" style="color: var(--m3-error)" @click="doStop(detail.name, true)">强制停止</button>
          <button class="btn btn-text" @click="doUmount(detail.name)">卸载/释放loop</button>
          <button class="btn btn-outlined" @click="doStop(detail.name)">停止</button>
          <button class="btn btn-filled" :disabled="detail.state !== 'running' && detail?.meta?.state !== 'running'" @click="gotoTerminal(detail.name)">
            <MIcon name="terminal" :size="18" /> 进入终端
          </button>
        </div>
      </div>
    </div>

    <!-- 新建对话框 -->
    <div v-if="startOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">新建容器</div>
        <label class="field">
          <span class="field-label">别名（唯一标识）</span>
          <input type="text" v-model="form.name" placeholder="alpine" />
        </label>
        <label class="field">
          <span class="field-label">来源路径（ext4 磁盘或 rootfs 目录）</span>
          <div class="row">
            <input type="text" v-model="form.source" placeholder="/data/adb/abox/alpine.ext4" style="flex: 1" />
            <button class="icon-btn" @click="browseTo((p, isDir) => { form.source = p; form.kind = isDir ? 'dir' : 'image'; }, { filter: 'image', start: form.source || '/data/adb/abox', title: '选择来源' })"><MIcon name="folder" /></button>
          </div>
          <span class="help">目录模式不需要 loop 设备，原厂机型推荐</span>
        </label>
        <label class="field">
          <span class="field-label">来源类型</span>
          <select v-model="form.kind">
            <option value="auto">自动（按后缀判断）</option>
            <option value="image">ext4 磁盘 (-i)</option>
            <option value="dir">rootfs 目录 (-r)</option>
          </select>
        </label>
        <div class="switch-row">
          <div>
            <div class="title-sm">共享 Android 网络 (--net)</div>
            <div class="body-sm muted">推荐开启，否则容器内无法上网</div>
          </div>
          <div class="m3-switch" :class="{ on: form.net }" role="switch" @click="form.net = !form.net" />
        </div>
        <label class="field">
          <span class="field-label">DNS（可选，逗号分隔）</span>
          <input type="text" v-model="form.dns" placeholder="223.5.5.5,114.114.114.114" />
        </label>
        <label class="field">
          <span class="field-label">共享目录（每行一个：宿主 或 宿主:容器）</span>
          <input type="text" v-model="form.shares" placeholder="/sdcard/Download" />
        </label>
        <label class="field">
          <span class="field-label">交互 shell（可选）</span>
          <input type="text" v-model="form.shell" placeholder="bash / zsh / /bin/bash" />
        </label>
        <div class="switch-row">
          <div>
            <div class="title-sm">保存为方案</div>
            <div class="body-sm muted">下次可在列表里一键启动，无需重填</div>
          </div>
          <div class="m3-switch" :class="{ on: form.saveProfile }" role="switch" @click="form.saveProfile = !form.saveProfile" />
        </div>
        <div class="dlg-actions">
          <button class="btn btn-text" @click="startOpen = false">取消</button>
          <button class="btn btn-filled" :disabled="starting" @click="doStart">
            <span v-if="starting" class="spinner" />
            <MIcon v-else name="play" :size="18" /> 启动
          </button>
        </div>
      </div>
    </div>

    <!-- 磁盘工具对话框 -->
    <div v-if="diskOpen" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">磁盘工具</div>
        <div class="segmented disk-tabs">
          <button :class="{ on: diskTab === 'create' }" @click="diskTab = 'create'">创建</button>
          <button :class="{ on: diskTab === 'rootfs' }" @click="diskTab = 'rootfs'">注入</button>
          <button :class="{ on: diskTab === 'resize' }" @click="diskTab = 'resize'">扩容</button>
          <button :class="{ on: diskTab === 'info' }" @click="diskTab = 'info'">信息</button>
        </div>

        <template v-if="diskTab === 'create'">
          <label class="field"><span class="field-label">磁盘名称</span>
            <input type="text" v-model="disk.name" placeholder="alpine" />
            <span class="help">不带后缀自动补 .ext4</span></label>
          <label class="field"><span class="field-label">大小</span>
            <input type="text" v-model="disk.size" placeholder="800M" />
            <span class="help">如 800M / 2G，最小 50MB</span></label>
          <label class="field"><span class="field-label">输出目录</span>
            <div class="row">
              <input type="text" v-model="disk.out" placeholder="/data/adb/abox" style="flex: 1" />
              <button class="icon-btn" @click="browseTo((p) => { disk.out = p; }, { filter: 'dir', start: disk.out || '/data/adb/abox', title: '选择输出目录' })"><MIcon name="folder" /></button>
            </div></label>
          <div class="switch-row set-row">
            <div><div class="set-title">顺手格式化为 ext4</div><div class="set-sub mono">--mkfs</div></div>
            <div class="m3-switch" :class="{ on: disk.mkfs }" @click="disk.mkfs = !disk.mkfs" />
          </div>
          <div class="switch-row set-row">
            <div><div class="set-title">覆盖已存在</div><div class="set-sub mono">--force</div></div>
            <div class="m3-switch" :class="{ on: disk.force }" @click="disk.force = !disk.force" />
          </div>
          <div class="dlg-actions">
            <button class="btn btn-filled" :disabled="diskBusy" @click="doImgCreate">
              <span v-if="diskBusy" class="spinner" /><MIcon v-else name="add" :size="18" /> 创建磁盘
            </button>
          </div>
        </template>

        <template v-else-if="diskTab === 'rootfs'">
          <label class="field"><span class="field-label">rootfs 源</span>
            <div class="row">
              <input type="text" v-model="disk.source" placeholder="/data/adb/abox/alpine-minirootfs.tar.gz" style="flex: 1" />
              <button class="icon-btn" @click="browseTo((p) => { disk.source = p; }, { filter: 'rootfs', start: disk.source || '/data/adb/abox', title: '选择 rootfs 源' })"><MIcon name="folder" /></button>
            </div>
            <span class="help">目录或 .tar/.tar.gz/.tar.xz 压缩包</span></label>
          <label class="field"><span class="field-label">目标磁盘</span>
            <div class="row">
              <input type="text" v-model="disk.target" placeholder="/data/adb/abox/alpine.ext4" style="flex: 1" />
              <button class="icon-btn" @click="browseTo((p) => { disk.target = p; }, { filter: 'ext4', start: disk.target || '/data/adb/abox', title: '选择目标磁盘' })"><MIcon name="folder" /></button>
            </div>
            <span class="help">.ext4 文件</span></label>
          <div class="switch-row set-row">
            <div><div class="set-title">已有内容时重新格式化</div><div class="set-sub mono">--reformat</div></div>
            <div class="m3-switch" :class="{ on: disk.reformat }" @click="disk.reformat = !disk.reformat" />
          </div>
          <div class="dlg-actions">
            <button class="btn btn-filled" :disabled="diskBusy" @click="doImgRootfs">
              <span v-if="diskBusy" class="spinner" /><MIcon v-else name="play" :size="18" /> 注入 rootfs
            </button>
          </div>
        </template>

        <template v-else-if="diskTab === 'resize'">
          <label class="field"><span class="field-label">磁盘</span>
            <div class="row">
              <input type="text" v-model="disk.target" placeholder="/data/adb/abox/alpine.ext4" style="flex: 1" />
              <button class="icon-btn" @click="browseTo((p) => { disk.target = p; }, { filter: 'ext4', start: disk.target || '/data/adb/abox', title: '选择磁盘' })"><MIcon name="folder" /></button>
            </div>
            <span class="help">.ext4 文件</span></label>
          <label class="field"><span class="field-label">新大小</span>
            <input type="text" v-model="disk.newSize" placeholder="1600M" />
            <span class="help">只增不减，如 1600M</span></label>
          <div class="dlg-actions">
            <button class="btn btn-filled" :disabled="diskBusy" @click="doImgResize">
              <span v-if="diskBusy" class="spinner" /><MIcon v-else name="play" :size="18" /> 扩容
            </button>
          </div>
        </template>

        <template v-else>
          <label class="field"><span class="field-label">磁盘</span>
            <div class="row">
              <input type="text" v-model="disk.infoPath" placeholder="/data/adb/abox/alpine.ext4" style="flex: 1" />
              <button class="icon-btn" @click="browseTo((p) => { disk.infoPath = p; }, { filter: 'ext4', start: disk.infoPath || '/data/adb/abox', title: '选择磁盘' })"><MIcon name="folder" /></button>
            </div>
            <span class="help">.ext4 文件</span></label>
          <div class="dlg-actions">
            <button class="btn btn-filled" :disabled="diskBusy" @click="doImgInfo">
              <span v-if="diskBusy" class="spinner" /><MIcon v-else name="search" :size="18" /> 查看信息
            </button>
          </div>
        </template>

        <div v-if="diskOut" class="logbox mono" style="margin-top: 12px">{{ diskOut }}</div>
        <p class="body-sm muted" style="margin-top: 12px">需要 e2fsprogs（在「设置 → Abox 安装」安装）。创建后可在「新建容器」里选它作为来源。</p>
        <div class="dlg-actions" style="margin-top: 12px; border-top: 1px solid var(--m3-outline-variant); padding-top: 12px">
          <button class="btn btn-text" @click="diskOpen = false"><MIcon name="close" :size="18" /> 退出</button>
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
.disk-tabs { width: 100%; margin-bottom: 18px; }
.disk-tabs button { flex: 1; }
.set-row { border-radius: var(--m3-shape-sm); }
.logbox {
  background: var(--m3-surface-container-lowest);
  border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-sm);
  padding: 10px 12px;
  font-size: 11px;
  line-height: 16px;
  white-space: pre-wrap;
  word-break: break-all;
  max-height: 180px;
  overflow-y: auto;
}
</style>
