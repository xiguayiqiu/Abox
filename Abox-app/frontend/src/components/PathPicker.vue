<script setup lang="ts">
import { ref } from "vue";
import MIcon from "./MIcon.vue";
import { AboxService } from "../../bindings/aboxapp";
import { toast, useDialogBack } from "../store";

// 通用路径选择器：浏览设备目录，按 filter 选择文件/目录，emit select。
// filter: ext4（仅 .ext4）| rootfs（tar 包或目录）| dir（仅目录）| any（任意文件）
const emit = defineEmits<{ (e: "select", path: string, isDir: boolean): void }>();

const open = ref(false);
useDialogBack(open, () => (open.value = false));
const path = ref("/data/adb/abox");
const entries = ref<any[]>([]);
const loading = ref(false);
const filter = ref<"ext4" | "rootfs" | "dir" | "any" | "image">("any");
const title = ref("选择路径");

const ARCH_EXT = [".tar", ".tar.gz", ".tgz", ".tar.xz", ".tar.zst", ".gz", ".xz"];
const isArch = (n: string) => ARCH_EXT.some((e) => n.toLowerCase().endsWith(e));

function canPickFile(name: string): boolean {
  switch (filter.value) {
    case "ext4": return name.endsWith(".ext4");
    case "image": return name.endsWith(".ext4");
    case "rootfs": return isArch(name) || name.endsWith(".ext4");
    case "dir": return false;
    default: return true;
  }
}
// 目录类过滤允许「选择当前目录」
const allowDirSelect = () => filter.value === "dir" || filter.value === "rootfs" || filter.value === "any" || filter.value === "image";

function parentOf(p: string): string {
  const i = p.lastIndexOf("/");
  return i <= 0 ? "/" : p.slice(0, i);
}

async function ls(dir?: string) {
  loading.value = true;
  try {
    const res = await AboxService.ListDir(dir ?? path.value);
    if (res.ok && res.data) {
      path.value = (res.data as any).path;
      entries.value = (res.data as any).entries ?? [];
    } else {
      toast(res.error || "无法读取目录", "error");
    }
  } finally {
    loading.value = false;
  }
}

function openPicker(opts: { filter?: "ext4" | "rootfs" | "dir" | "any" | "image"; start?: string; title?: string } = {}) {
  filter.value = opts.filter || "any";
  title.value = opts.title || "选择路径";
  open.value = true;
  ls(opts.start || "/data/adb/abox");
}

function pick(e: any) {
  const full = (path.value === "/" ? "" : path.value) + "/" + e.name;
  if (e.isDir) {
    ls(full);
    return;
  }
  if (canPickFile(e.name)) {
    emit("select", full, false);
    open.value = false;
  } else {
    toast("该类型不可选择", "error");
  }
}

function chooseCurrent() {
  emit("select", path.value, true);
  open.value = false;
}

defineExpose({ open: openPicker });
</script>

<template>
  <div v-if="open" class="dialog-scrim">
    <div class="m3-dialog">
      <div class="dlg-headline">{{ title }}</div>
      <div class="mono muted" style="margin-bottom: 8px; word-break: break-all">{{ path }}</div>
      <div v-if="loading" class="row"><span class="spinner" /></div>
      <div v-else>
        <div v-if="path !== '/'" class="list-item" @click="ls(parentOf(path))">
          <span class="li-graphic"><MIcon name="chevron" /></span><span class="li-text"><span class="li-title">..</span></span>
        </div>
        <div v-for="e in entries" :key="e.name" class="list-item" @click="pick(e)">
          <span class="li-graphic"><MIcon :name="e.isDir ? 'folder' : 'box'" /></span>
          <span class="li-text"><span class="li-title mono">{{ e.name }}</span></span>
        </div>
        <div v-if="path !== '/' && !loading && !entries.length" class="muted" style="padding: 16px">（空目录）</div>
      </div>
      <div class="dlg-actions">
        <button v-if="allowDirSelect()" class="btn btn-text" @click="chooseCurrent">选择当前目录</button>
        <button class="btn btn-filled" @click="open = false">关闭</button>
      </div>
    </div>
  </div>
</template>
