<script setup lang="ts">
import { onMounted, ref } from "vue";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import { AboxService } from "../../bindings/aboxapp";
import { useMsg } from "../store";
import { t } from "../i18n";

const { msg, setErr, clear } = useMsg();

// 环境探测单独成页：只有在「同意协议」之后才会被挂载，
// 于是也就不会在用户同意之前发起任何 su / abox 调用。
const info = ref<any>(null);
const check = ref<any>(null);
const busy = ref(false);

async function loadInfo() {
  busy.value = true;
  try {
    const res = await AboxService.Info();
    info.value = res.data;
    if (!res.ok) setErr(res.error || t("welcome.env_fetch_failed"));
  } finally {
    busy.value = false;
  }
}

async function runCheck() {
  busy.value = true;
  check.value = null;
  try {
    const res = await AboxService.Check();
    check.value = res.data;
    if (res.error) setErr(res.error);
  } finally {
    busy.value = false;
  }
}

onMounted(loadInfo);
</script>

<template>
  <div class="env">
    <InlineError v-if="msg" :text="msg.text" :kind="msg.kind" @dismiss="clear()" />
    <div class="card card-filled">
      <div class="row-between">
        <span class="title-md">{{ t("welcome.env_title") }}</span>
        <button class="icon-btn" @click="loadInfo" :disabled="busy"><MIcon name="refresh" /></button>
      </div>
      <div v-if="busy && !info" class="row" style="padding: 12px 0"><span class="spinner" /> {{ t("welcome.env_probing") }}</div>
      <template v-else-if="info">
        <div class="kv"><span class="k">{{ t("welcome.env_abox_binary") }}</span><span class="v mono">{{ info.aboxPath || t("welcome.env_not_found") }}</span></div>
        <div class="kv"><span class="k">{{ t("welcome.env_version") }}</span><span class="v mono">{{ info.version || "-" }}</span></div>
        <div class="kv">
          <span class="k">{{ t("welcome.env_runnable") }}</span>
          <span class="v">
            <span v-if="info.runnable === true" class="chip chip-running"><span class="dot" />{{ t("welcome.env_runnable_yes") }}</span>
            <span v-else-if="info.runnable === false" class="chip chip-error"><span class="dot" />{{ t("welcome.env_runnable_limited") }}</span>
            <span v-else class="chip chip-stopped"><span class="dot" />{{ t("welcome.env_runnable_unknown") }}</span>
          </span>
        </div>
        <p v-if="info.error" class="body-sm" style="color: var(--m3-error); margin-top: 8px">{{ info.error }}</p>
        <p v-if="info.suggest" class="body-sm muted" style="margin-top: 8px">{{ info.suggest }}</p>
      </template>
    </div>

    <div class="card card-outlined">
      <span class="title-md">{{ t("welcome.env_deep_title") }}</span>
      <p class="body-sm muted">{{ t("welcome.env_deep_body_a") }}<span class="mono">abox check</span>{{ t("welcome.env_deep_body_b") }}</p>
      <button class="btn btn-tonal btn-sm" style="margin-top: 8px" @click="runCheck" :disabled="busy">
        <MIcon name="search" :size="18" /> {{ t("welcome.env_run_check") }}
      </button>
      <div v-if="check" class="check-summary">
        <div class="kv"><span class="k">{{ t("welcome.env_conclusion") }}</span><span class="v">
          <span v-if="check.runnable" class="chip chip-running"><span class="dot" />{{ t("welcome.env_check_ok") }}</span>
          <span v-else class="chip chip-error"><span class="dot" />{{ t("welcome.env_check_ng") }}</span>
        </span></div>
        <div v-if="check.sources?.length" class="kv"><span class="k">{{ t("welcome.env_sources") }}</span><span class="v mono">{{ check.sources.join(", ") }}</span></div>
        <div v-if="check.network?.length" class="kv"><span class="k">{{ t("welcome.env_network") }}</span><span class="v mono">{{ check.network.join(", ") }}</span></div>
        <div v-if="check.suggest" class="kv"><span class="k">{{ t("welcome.env_suggestion") }}</span><span class="v">{{ check.suggest }}</span></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.env { display: flex; flex-direction: column; gap: 14px; }
.check-summary { margin-top: 12px; border-top: 1px solid var(--m3-outline-variant); padding-top: 8px; }
</style>
