<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import MIcon from "./components/MIcon.vue";
import WelcomeView from "./components/WelcomeView.vue";
import StatusView from "./components/StatusView.vue";
import ContainersView from "./components/ContainersView.vue";
import SettingsView from "./components/SettingsView.vue";
import { state, loadSettings, useDialogBack, keyboardOpen, watchKeyboard } from "./store";
import { t } from "./i18n";

type Tab = "status" | "containers" | "settings";
const tab = ref<Tab>("status");
// 页面级返回手势：不在「状态」页时，返回先回到状态页（与弹窗共用同一 history 栈，LIFO）
useDialogBack(computed(() => tab.value !== "status"), () => (tab.value = "status"));

// 欢迎流程包含「同意协议」这一关：没同意过就必须回到欢迎页（哪怕 welcomeDone 已经为真，
// 老版本升级上来的用户也补一次同意），同意前不会探测设备、不会执行任何 abox / su 调用。
const showWelcome = computed(() => state.loaded && (!state.settings.welcomeDone || !state.settings.agreedAt));

onMounted(() => {
  loadSettings();
  watchKeyboard();
});
</script>

<template>
  <!-- 欢迎页（完成设置前全屏） -->
  <WelcomeView v-if="showWelcome" />

  <div v-else-if="state.loaded" class="app-shell" :class="{ 'kb-open': keyboardOpen }">
    <!-- 紧凑品牌条：只留 logo + 名字，没有副标题、没有额外上下留白 -->
    <header class="m3-appbar">
      <img src="/logo.svg" alt="" class="appbar-logo" />
      <span class="appbar-title">Abox</span>
    </header>

    <main class="m3-content" :class="{ 'content-settings': tab === 'settings' }">
      <StatusView v-if="tab === 'status'" @goto="tab = $event as Tab" />
      <ContainersView v-else-if="tab === 'containers'" />
      <SettingsView v-else-if="tab === 'settings'" />
    </main>

    <nav class="m3-navbar">
      <button class="nav-item" :class="{ active: tab === 'status' }" @click="tab = 'status'">
        <span class="nav-icon"><MIcon name="dashboard" /></span>
        <span class="nav-label">{{ t("nav.status") }}</span>
      </button>
      <button class="nav-item" :class="{ active: tab === 'containers' }" @click="tab = 'containers'">
        <span class="nav-icon"><MIcon name="box" /></span>
        <span class="nav-label">{{ t("nav.containers") }}</span>
      </button>
      <button class="nav-item" :class="{ active: tab === 'settings' }" @click="tab = 'settings'">
        <span class="nav-icon"><MIcon name="settings" /></span>
        <span class="nav-label">{{ t("nav.settings") }}</span>
      </button>
    </nav>
  </div>
</template>
