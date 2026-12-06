<script setup lang="ts">
import { computed, onMounted, provide, ref } from "vue";
import MIcon from "./components/MIcon.vue";
import WelcomeView from "./components/WelcomeView.vue";
import StatusView from "./components/StatusView.vue";
import ContainersView from "./components/ContainersView.vue";
import TerminalView from "./components/TerminalView.vue";
import SettingsView from "./components/SettingsView.vue";
import { state, snack, loadSettings, useDialogBack } from "./store";

type Tab = "status" | "containers" | "terminal" | "settings";
const tab = ref<Tab>("status");
// 页面级返回手势：不在「状态」页时，返回先回到状态页（与弹窗共用同一 history 栈，LIFO）
useDialogBack(computed(() => tab.value !== "status"), () => (tab.value = "status"));

const titles: Record<Tab, string> = {
  status: "状态",
  containers: "容器",
  terminal: "终端",
  settings: "设置",
};

// 跨页面跳转：容器详情 → 终端
const terminalTarget = ref<string>("");
function openTerminal(name: string) {
  terminalTarget.value = name;
  tab.value = "terminal";
}
provide("openTerminal", openTerminal);
provide("terminalTarget", terminalTarget);

const showWelcome = computed(() => state.loaded && !state.settings.welcomeDone);

onMounted(loadSettings);
</script>

<template>
  <!-- 欢迎页（完成设置前全屏） -->
  <WelcomeView v-if="showWelcome" />

  <div v-else-if="state.loaded" class="app-shell">
    <header class="m3-appbar">
      <div class="appbar-brand">
        <img src="/logo.svg" alt="" class="appbar-logo" />
        <div class="appbar-titles">
          <span class="appbar-title">Abox</span>
          <span class="appbar-sub">{{ titles[tab] }}</span>
        </div>
      </div>
    </header>

    <main class="m3-content">
      <StatusView v-if="tab === 'status'" @goto="tab = $event as Tab" />
      <ContainersView v-else-if="tab === 'containers'" />
      <TerminalView v-else-if="tab === 'terminal'" />
      <SettingsView v-else-if="tab === 'settings'" />
    </main>

    <nav class="m3-navbar">
      <button class="nav-item" :class="{ active: tab === 'status' }" @click="tab = 'status'">
        <span class="nav-icon"><MIcon name="dashboard" /></span>
        <span class="nav-label">状态</span>
      </button>
      <button class="nav-item" :class="{ active: tab === 'containers' }" @click="tab = 'containers'">
        <span class="nav-icon"><MIcon name="box" /></span>
        <span class="nav-label">容器</span>
      </button>
      <button class="nav-item" :class="{ active: tab === 'terminal' }" @click="tab = 'terminal'">
        <span class="nav-icon"><MIcon name="terminal" /></span>
        <span class="nav-label">终端</span>
      </button>
      <button class="nav-item" :class="{ active: tab === 'settings' }" @click="tab = 'settings'">
        <span class="nav-icon"><MIcon name="settings" /></span>
        <span class="nav-label">设置</span>
      </button>
    </nav>

    <transition>
      <div
        v-if="snack"
        class="snackbar"
        :style="{ background: snack.kind === 'error' ? 'var(--m3-error-container)' : 'var(--m3-inverse-surface)', color: snack.kind === 'error' ? 'var(--m3-on-error-container)' : 'var(--m3-inverse-on-surface)' }"
      >
        <MIcon :name="snack.kind === 'error' ? 'error' : 'info'" :size="20" />
        <span>{{ snack.text }}</span>
      </div>
    </transition>
  </div>
</template>
