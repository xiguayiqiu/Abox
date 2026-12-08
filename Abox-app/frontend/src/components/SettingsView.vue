<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import InstallCard from "./InstallCard.vue";
import PathPicker from "./PathPicker.vue";
import UpdateCard from "./UpdateCard.vue";
import { SettingsService } from "../../bindings/aboxapp";
import { saveSettings, state } from "../store";
import { t } from "../i18n";

type Group = "install" | "env" | "look" | "container";

// M3 标签页：四个分组，点标签进入对应设置，改动统一在最后保存。
// 必须是 computed：切语言时 label 要跟着重渲染。
const groups = computed<{ key: Group; label: string; icon: string }[]>(() => [
  { key: "install", label: t("settings.group_install"), icon: "box" },
  { key: "env", label: t("settings.group_env"), icon: "settings" },
  { key: "look", label: t("settings.group_look"), icon: "dark" },
  { key: "container", label: t("settings.group_container"), icon: "disk" },
]);
const group = ref<Group>("install");

// 草稿放在模块作用域：设置页是 v-if 挂载的，切到别的标签会卸载。
// 用户改了还没保存的东西不该因为切页消失，所以切走时留着、回来接着改。
let draft: Record<string, any> | null = null;

const form = ref<Record<string, any>>({ ...state.settings });
const saving = ref(false);
const detecting = ref(false);
// App 内不显示浮动气泡：本页的结果一律落在这条就地消息里。
const msg = ref<{ kind: "info" | "error"; text: string } | null>(null);

const dirty = computed(() => JSON.stringify(form.value) !== JSON.stringify(state.settings));

watch(form, (v) => { draft = { ...v }; }, { deep: true });

onMounted(() => {
  form.value = draft ? { ...draft } : { ...state.settings };
});

const pathPicker = ref<any>(null);
let pickHandler: ((p: string, isDir: boolean) => void) | null = null;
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

async function save() {
  saving.value = true;
  try {
    const ok = await saveSettings(form.value);
    if (ok) {
      draft = null;
      msg.value = null;
    } else {
      msg.value = { kind: "error", text: t("settings.save_failed") };
    }
  } finally {
    saving.value = false;
  }
}

function discard() {
  draft = null;
  form.value = { ...state.settings };
  msg.value = null;
}

async function detect() {
  detecting.value = true;
  try {
    const res = await SettingsService.DetectBinary();
    if (res.ok) {
      // 路径直接填进输入框，那就是反馈，不再额外提示
      form.value.aboxPath = res.data;
      msg.value = null;
    } else {
      msg.value = { kind: "error", text: res.error || t("settings.detect_failed") };
    }
  } finally {
    detecting.value = false;
  }
}

async function checkSu() {
  const res = await SettingsService.CheckSu();
  msg.value = res.ok
    ? { kind: "info", text: String(res.data) }
    : { kind: "error", text: res.error || t("settings.su_unavailable") };
}

// 欢迎页开关是「立即生效」的动作而不是待保存的表单项，所以直接写回 store。
function reopenWelcome() {
  form.value.welcomeDone = false;
  draft = null;
  saveSettings({ ...state.settings, ...form.value, welcomeDone: false });
}
</script>

<template>
  <div class="settings">
    <div class="m3-tabs" role="tablist">
      <button v-for="g in groups" :key="g.key" class="m3-tab" role="tab"
              :class="{ on: group === g.key }" :aria-selected="group === g.key"
              @click="group = g.key">
        <MIcon :name="g.icon" :size="22" />
        <span>{{ g.label }}</span>
      </button>
    </div>

    <!-- 就地消息：App 内不显示浮动气泡，失败与探测结果落在标签条下方 -->
    <InlineError
      v-if="msg"
      :text="msg.text"
      :kind="msg.kind"
      @dismiss="msg = null"
    />

    <!-- 安装：二进制落点 + 版本更新 + 关于 -->
    <template v-if="group === 'install'">
      <div class="section-title">{{ t("settings.sec_install") }}</div>
      <InstallCard />

      <div class="section-title">{{ t("settings.sec_update") }}</div>
      <UpdateCard />

      <div class="section-title">{{ t("settings.sec_about") }}</div>
      <div class="card card-outlined set-card">
        <div class="set-row"><div class="kv" style="padding:0"><span class="k">{{ t("settings.about_app") }}</span><span class="v">Abox · Wails v3</span></div></div>
        <div class="set-row"><div class="kv" style="padding:0"><span class="k">{{ t("settings.about_purpose") }}</span><span class="v">{{ t("settings.about_purpose_value") }}</span></div></div>
        <div class="set-row">
          <button class="btn btn-text" @click="reopenWelcome">
            <MIcon name="info" :size="16" /> {{ t("settings.reopen_welcome") }}
          </button>
        </div>
      </div>
    </template>

    <!-- 环境：怎么找到 abox、以什么身份执行 -->
    <template v-else-if="group === 'env'">
      <div class="section-title">{{ t("settings.sec_env") }}</div>
      <div class="card card-filled set-card">
        <div class="set-head">{{ t("settings.execution") }}</div>
        <div class="set-row switch-row">
          <div>
            <div class="set-title">{{ t("settings.use_su_title") }}</div>
            <div class="set-sub">{{ t("settings.use_su_sub") }}</div>
          </div>
          <div class="m3-switch" :class="{ on: form.useSu }" role="switch" @click="form.useSu = !form.useSu" />
        </div>
        <div class="set-row">
          <label class="field" style="margin-bottom: 0">
            <span class="field-label">{{ t("settings.abox_path") }}</span>
            <div class="row">
              <input type="text" v-model="form.aboxPath" placeholder="/data/local/abox/bin/abox" style="flex: 1" />
              <button class="icon-btn" @click="browseTo((p) => { form.aboxPath = p; }, { filter: 'any', start: form.aboxPath || '/data/local/abox/bin', title: t('settings.pick_abox') })" :title="t('settings.browse')"><MIcon name="folder" /></button>
              <button class="icon-btn" :disabled="detecting" @click="detect" :title="t('settings.auto_detect')">
                <span v-if="detecting" class="spinner" /><MIcon v-else name="search" />
              </button>
            </div>
            <span class="help">{{ t("settings.abox_help") }}</span>
          </label>
        </div>
        <div v-if="form.useSu" class="set-row">
          <label class="field" style="margin-bottom: 0">
            <span class="field-label">{{ t("settings.su_path") }}</span>
            <div class="row">
              <input type="text" v-model="form.suPath" :placeholder="t('settings.detect_placeholder')" style="flex: 1" />
              <button class="icon-btn" @click="browseTo((p) => { form.suPath = p; }, { filter: 'any', start: form.suPath || '/system/bin', title: t('settings.pick_su') })" :title="t('settings.browse')"><MIcon name="folder" /></button>
              <button class="btn btn-outlined btn-sm" @click="checkSu">{{ t("settings.test_su") }}</button>
            </div>
          </label>
        </div>
        <div class="set-row">
          <label class="field" style="margin-bottom: 0">
            <span class="field-label">{{ t("settings.abox_home") }}</span>
            <div class="row">
              <input type="text" v-model="form.aboxHome" placeholder="/data/adb/abox" style="flex: 1" />
              <button class="icon-btn" @click="browseTo((p) => { form.aboxHome = p; }, { filter: 'dir', start: form.aboxHome || '/data/adb/abox', title: t('settings.pick_abox_home') })" :title="t('settings.browse')"><MIcon name="folder" /></button>
            </div>
          </label>
        </div>
      </div>
    </template>

    <!-- 外观 -->
    <template v-else-if="group === 'look'">
      <div class="section-title">{{ t("settings.sec_theme") }}</div>
      <div class="card card-filled set-card">
        <div class="set-row">
          <div class="segmented theme-seg">
            <button :class="{ on: form.theme === 'system' }" @click="form.theme = 'system'">{{ t("settings.theme_system") }}</button>
            <button :class="{ on: form.theme === 'light' }" @click="form.theme = 'light'">{{ t("settings.theme_light") }}</button>
            <button :class="{ on: form.theme === 'dark' }" @click="form.theme = 'dark'">{{ t("settings.theme_dark") }}</button>
          </div>
          <div class="set-sub" style="margin-top: 10px">{{ t("settings.theme_sub") }}</div>
        </div>
      </div>

      <div class="section-title">{{ t("settings.language") }}</div>
      <div class="card card-filled set-card">
        <div class="set-row">
          <div class="segmented theme-seg">
            <button :class="{ on: form.language === 'system' }" @click="form.language = 'system'">{{ t("settings.lang_system") }}</button>
            <button :class="{ on: form.language === 'zh' }" @click="form.language = 'zh'">简体中文</button>
            <button :class="{ on: form.language === 'en' }" @click="form.language = 'en'">English</button>
          </div>
          <div class="set-sub" style="margin-top: 10px">{{ t("settings.language_sub") }}</div>
        </div>
      </div>
    </template>

    <!-- 容器默认值 -->
    <template v-else>
      <div class="section-title">{{ t("settings.sec_container_defaults") }}</div>
      <div class="card card-filled set-card">
        <div class="set-row switch-row">
          <div>
            <div class="set-title">{{ t("settings.default_net_title") }}</div>
            <div class="set-sub">{{ t("settings.default_net_sub") }}</div>
          </div>
          <div class="m3-switch" :class="{ on: form.defaultNet }" role="switch" @click="form.defaultNet = !form.defaultNet" />
        </div>
        <div class="set-row">
          <label class="field" style="margin-bottom: 0">
            <span class="field-label">{{ t("settings.default_dns") }}</span>
            <input type="text" v-model="form.defaultDns" placeholder="223.5.5.5" />
            <span class="help">{{ t("settings.default_dns_help") }}</span>
          </label>
        </div>
      </div>
    </template>

    <!-- 未保存改动：吸附在底部导航之上，切标签也不会丢（草稿存模块作用域） -->
    <div v-if="dirty" class="save-bar">
      <span class="hint">{{ t("settings.unsaved_hint") }}</span>
      <button class="btn btn-text btn-sm" :disabled="saving" @click="discard">{{ t("common.discard") }}</button>
      <button class="btn btn-filled btn-sm" :disabled="saving" @click="save">
        <span v-if="saving" class="spinner" /><MIcon v-else name="check" :size="16" /> {{ t("common.save") }}
      </button>
    </div>

    <PathPicker ref="pathPicker" @select="onPathPicked" />
  </div>
</template>

<style scoped>
.settings { padding-bottom: 8px; }
/* 左右顶到内容区的 padding 上，让标签条通栏；
   顶部内边距由 .m3-content.content-settings 归零，所以不需要负 margin 去够 */
.m3-tabs {
  margin: 0 -16px;
  border-radius: 0;
}
.theme-seg { width: 100%; }
.theme-seg button { flex: 1; justify-content: center; }
</style>
