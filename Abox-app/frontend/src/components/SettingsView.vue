<script setup lang="ts">
import { onMounted, ref } from "vue";
import MIcon from "./MIcon.vue";
import InstallCard from "./InstallCard.vue";
import PathPicker from "./PathPicker.vue";
import UpdateCard from "./UpdateCard.vue";
import { SettingsService } from "../../bindings/aboxapp";
import { saveSettings, state, toast } from "../store";

const form = ref<Record<string, any>>({});
const saving = ref(false);
const detecting = ref(false);

const pathPicker = ref<any>(null);
let pickHandler: ((p: string, isDir: boolean) => void) | null = null;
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

onMounted(() => {
  form.value = { ...state.settings };
});

async function save() {
  saving.value = true;
  try {
    await saveSettings(form.value);
    toast("设置已保存");
  } finally {
    saving.value = false;
  }
}

async function detect() {
  detecting.value = true;
  try {
    const res = await SettingsService.DetectBinary();
    if (res.ok) {
      form.value.aboxPath = res.data;
      toast(`找到 ${res.data}`);
    } else {
      toast(res.error || "未找到", "error");
    }
  } finally {
    detecting.value = false;
  }
}

async function checkSu() {
  const res = await SettingsService.CheckSu();
  toast(res.ok ? String(res.data) : res.error || "su 不可用", res.ok ? "info" : "error");
}

function setTheme(t: string) {
  form.value.theme = t;
}
</script>

<template>
  <div class="settings">
    <div class="section-title">Abox 安装</div>
    <InstallCard />

    <div class="section-title">Abox 二进制</div>
    <div class="card card-filled set-card">
      <div class="set-head">执行方式</div>
      <div class="set-row switch-row">
        <div>
          <div class="set-title">通过 su 提权执行</div>
          <div class="set-sub">mount/unshare 需要 root，关闭后仅调试可用</div>
        </div>
        <div class="m3-switch" :class="{ on: form.useSu }" role="switch" @click="form.useSu = !form.useSu" />
      </div>
      <div class="set-row">
        <label class="field" style="margin-bottom: 0">
          <span class="field-label">abox 路径（留空 = 自动探测）</span>
          <div class="row">
            <input type="text" v-model="form.aboxPath" placeholder="/system/bin/abox" style="flex: 1" />
            <button class="icon-btn" @click="browseTo((p) => { form.aboxPath = p; }, { filter: 'any', start: form.aboxPath || '/system/bin', title: '选择 abox 二进制' })" title="浏览"><MIcon name="folder" /></button>
            <button class="icon-btn" :disabled="detecting" @click="detect" title="自动探测">
              <span v-if="detecting" class="spinner" /><MIcon v-else name="search" />
            </button>
          </div>
          <span class="help">推荐通过 Magisk 模块安装：make module-install</span>
        </label>
      </div>
      <div v-if="form.useSu" class="set-row">
        <label class="field" style="margin-bottom: 0">
          <span class="field-label">su 路径（留空 = 自动探测 su、/system/bin/su、/data/adb/ap/bin/su 等）</span>
          <div class="row">
            <input type="text" v-model="form.suPath" placeholder="留空自动探测" style="flex: 1" />
            <button class="icon-btn" @click="browseTo((p) => { form.suPath = p; }, { filter: 'any', start: form.suPath || '/system/bin', title: '选择 su' })" title="浏览"><MIcon name="folder" /></button>
            <button class="btn btn-outlined btn-sm" @click="checkSu">测试授权</button>
          </div>
        </label>
      </div>
      <div class="set-row">
        <label class="field" style="margin-bottom: 0">
          <span class="field-label">ABOX_HOME（状态目录，留空用默认）</span>
          <div class="row">
            <input type="text" v-model="form.aboxHome" placeholder="/data/adb/abox" style="flex: 1" />
            <button class="icon-btn" @click="browseTo((p) => { form.aboxHome = p; }, { filter: 'dir', start: form.aboxHome || '/data/adb/abox', title: '选择 ABOX_HOME' })" title="浏览"><MIcon name="folder" /></button>
          </div>
        </label>
      </div>
    </div>

    <div class="section-title">外观</div>
    <div class="card card-filled set-card">
      <div class="set-row">
        <div class="set-title" style="margin-bottom: 10px">主题</div>
        <div class="segmented theme-seg">
          <button :class="{ on: form.theme === 'system' }" @click="setTheme('system')">跟随系统</button>
          <button :class="{ on: form.theme === 'light' }" @click="setTheme('light')">浅色</button>
          <button :class="{ on: form.theme === 'dark' }" @click="setTheme('dark')">深色</button>
        </div>
        <div class="set-sub" style="margin-top: 10px">Material 3 基线配色（Purple 40/80），明暗双方案。</div>
      </div>
    </div>

    <div class="section-title">容器默认值</div>
    <div class="card card-filled set-card">
      <div class="set-row switch-row">
        <div>
          <div class="set-title">默认共享网络 (--net)</div>
          <div class="set-sub">新建容器时默认勾选</div>
        </div>
        <div class="m3-switch" :class="{ on: form.defaultNet }" role="switch" @click="form.defaultNet = !form.defaultNet" />
      </div>
      <div class="set-row">
        <label class="field" style="margin-bottom: 0">
          <span class="field-label">默认 DNS（可选）</span>
          <input type="text" v-model="form.defaultDns" placeholder="223.5.5.5" />
        </label>
      </div>
    </div>

    <div class="section-title">终端</div>
    <div class="card card-filled set-card">
      <div class="set-row switch-row">
        <div>
          <div class="set-title">使用 PTY</div>
          <div class="set-sub">通过 script(1) 分配伪终端，支持全屏程序；关闭则退化为管道</div>
        </div>
        <div class="m3-switch" :class="{ on: form.terminalPty }" role="switch" @click="form.terminalPty = !form.terminalPty" />
      </div>

      <div class="set-head">外观</div>
      <div class="set-row">
        <div class="set-title" style="margin-bottom: 10px">配色主题</div>
        <div class="segmented theme-seg">
          <button :class="{ on: form.termTheme === 'auto' }" @click="form.termTheme = 'auto'">跟随</button>
          <button :class="{ on: form.termTheme === 'dark' }" @click="form.termTheme = 'dark'">深色</button>
          <button :class="{ on: form.termTheme === 'light' }" @click="form.termTheme = 'light'">浅色</button>
        </div>
      </div>
      <div class="set-row">
        <label class="field" style="margin-bottom: 0">
          <span class="field-label">字号（px）· {{ form.termFontSize }}</span>
          <input type="range" min="10" max="24" step="1" v-model.number="form.termFontSize" class="range" />
        </label>
      </div>
      <div class="set-row">
        <label class="field" style="margin-bottom: 0">
          <span class="field-label">字体族</span>
          <select v-model="form.termFontFamily">
            <option value="monospace">monospace（系统默认）</option>
            <option value="'Roboto Mono', monospace">Roboto Mono</option>
            <option value="'JetBrains Mono', monospace">JetBrains Mono</option>
            <option value="'Fira Code', monospace">Fira Code</option>
            <option value="'Courier New', monospace">Courier New</option>
          </select>
        </label>
      </div>

      <div class="set-head">功能</div>
      <div class="set-row switch-row">
        <div>
          <div class="set-title">光标闪烁</div>
          <div class="set-sub">终端光标是否闪烁</div>
        </div>
        <div class="m3-switch" :class="{ on: form.termCursorBlink }" role="switch" @click="form.termCursorBlink = !form.termCursorBlink" />
      </div>
      <div class="set-row switch-row">
        <div>
          <div class="set-title">响铃提示</div>
          <div class="set-sub">终端 BEL 字符触发提示</div>
        </div>
        <div class="m3-switch" :class="{ on: form.termBell }" role="switch" @click="form.termBell = !form.termBell" />
      </div>
      <div class="set-row">
        <label class="field" style="margin-bottom: 0">
          <span class="field-label">回滚行数 · {{ form.termScrollback }}</span>
          <input type="range" min="100" max="8000" step="100" v-model.number="form.termScrollback" class="range" />
        </label>
      </div>
    </div>

    <div class="section-title">版本更新</div>
    <UpdateCard />

    <div class="section-title">关于</div>
    <div class="card card-outlined set-card">
      <div class="set-row"><div class="kv" style="padding:0"><span class="k">应用</span><span class="v">Abox · Wails v3</span></div></div>
      <div class="set-row"><div class="kv" style="padding:0"><span class="k">用途</span><span class="v">ABox 容器伴侣应用</span></div></div>
      <div class="set-row">
        <button class="btn btn-text" @click="state.settings.welcomeDone = false; saveSettings({ welcomeDone: false })">
          <MIcon name="info" :size="16" /> 重新查看欢迎页
        </button>
      </div>
    </div>

    <button class="btn btn-filled" style="width: 100%; margin-top: 16px" :disabled="saving" @click="save">
      <span v-if="saving" class="spinner" /><MIcon v-else name="check" :size="18" /> 保存设置
    </button>

    <PathPicker ref="pathPicker" @select="onPathPicked" />
  </div>
</template>

<style scoped>
.settings { padding-bottom: 8px; }
.theme-seg { width: 100%; }
.theme-seg button { flex: 1; justify-content: center; }
.range {
  width: 100%;
  height: 40px;
  -webkit-appearance: none;
  appearance: none;
  background: transparent;
}
.range::-webkit-slider-runnable-track {
  height: 4px;
  border-radius: 2px;
  background: var(--m3-surface-container-highest);
}
.range::-webkit-slider-thumb {
  -webkit-appearance: none;
  appearance: none;
  width: 20px;
  height: 20px;
  margin-top: -8px;
  border-radius: 50%;
  background: var(--m3-primary);
  border: none;
}
.range::-moz-range-track { height: 4px; border-radius: 2px; background: var(--m3-surface-container-highest); }
.range::-moz-range-thumb { width: 20px; height: 20px; border-radius: 50%; background: var(--m3-primary); border: none; }
</style>
