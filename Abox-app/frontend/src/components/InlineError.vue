<script setup lang="ts">
import MIcon from "./MIcon.vue";
import { t } from "../i18n";

// 就地消息条：App 不再显示任何浮动气泡，所以结果必须落在页面里，
// 而不是弹一下就消失。用法：v-if="msg" :text="msg" :kind="kind" @dismiss="msg=''"。
withDefaults(defineProps<{ text: string; kind?: "error" | "info" }>(), { kind: "error" });
const emit = defineEmits<{ (e: "dismiss"): void }>();
</script>

<template>
  <div class="inline-msg" :class="kind" role="alert">
    <MIcon :name="kind === 'error' ? 'error' : 'info'" :size="18" class="im-icon" />
    <span class="im-text">{{ text }}</span>
    <button class="icon-btn im-close" @click="emit('dismiss')" :aria-label="t('common.dismiss')"><MIcon name="close" :size="16" /></button>
  </div>
</template>

<style scoped>
.inline-msg {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 12px;
  margin: 8px 0;
  border-radius: var(--m3-shape-sm);
  font-size: 13px;
  line-height: 18px;
}
.inline-msg.error {
  background: var(--m3-error-container);
  color: var(--m3-on-error-container);
}
.inline-msg.info {
  background: var(--m3-surface-container-high);
  color: var(--m3-on-surface-variant);
}
.im-icon { flex-shrink: 0; margin-top: 1px; }
.im-text { flex: 1; word-break: break-word; }
.im-close { color: inherit; flex-shrink: 0; }
</style>
