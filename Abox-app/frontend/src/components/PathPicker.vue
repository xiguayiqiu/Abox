<script setup lang="ts">
import { computed, ref } from "vue";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import { AboxService } from "../../bindings/aboxapp";
import { useDialogBack, useMsg } from "../store";
import { t } from "../i18n";

const { msg, setErr, clear } = useMsg();

// 通用路径选择器：浏览设备目录，按 filter 选择文件/目录，emit select。
// filter: rootfs（tar 压缩包，也可停在目录）| dir（仅目录）| any（任意文件）
const emit = defineEmits<{ (e: "select", path: string, isDir: boolean): void }>();

const open = ref(false);
useDialogBack(open, () => (open.value = false));
const path = ref("/data/adb/abox");
const entries = ref<any[]>([]);
const loading = ref(false);
const filter = ref<"rootfs" | "dir" | "any">("any");
const title = ref("");
// 未指定标题时用当前语言的默认文案，切换语言后对话框标题跟随变化。
const pickerTitle = computed(() => title.value || t("common.picker_title"));

const ARCH_EXT = [".tar", ".tar.gz", ".tgz", ".tar.xz", ".txz", ".tar.zst", ".tzst", ".gz", ".xz"];
const isArch = (n: string) => ARCH_EXT.some((e) => n.toLowerCase().endsWith(e));

function canPickFile(name: string): boolean {
  switch (filter.value) {
    case "rootfs": return isArch(name);
    case "dir": return false;
    default: return true;
  }
}
// 目录类过滤允许「选择当前目录」
const allowDirSelect = () => filter.value === "dir" || filter.value === "rootfs" || filter.value === "any";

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
      setErr(res.error || t("common.picker_read_dir_failed"));
    }
  } finally {
    loading.value = false;
  }
}

function openPicker(opts: { filter?: "rootfs" | "dir" | "any"; start?: string; title?: string } = {}) {
  filter.value = opts.filter || "any";
  title.value = opts.title || "";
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
    setErr(t("common.picker_not_selectable"));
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
      <div class="dlg-headline">{{ pickerTitle }}</div>
      <InlineError v-if="msg" :text="msg.text" :kind="msg.kind" @dismiss="clear()" />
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
        <div v-if="path !== '/' && !loading && !entries.length" class="muted" style="padding: 16px">{{ t("common.picker_empty_dir") }}</div>
      </div>
      <div class="dlg-actions">
        <button v-if="allowDirSelect()" class="btn btn-text" @click="chooseCurrent">{{ t("common.picker_choose_dir") }}</button>
        <button class="btn btn-filled" @click="open = false">{{ t("common.close") }}</button>
      </div>
    </div>
  </div>
</template>
