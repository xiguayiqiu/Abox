<script setup lang="ts">
import { ref } from "vue";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import { useDialogBack, useMsg } from "../store";
import { t } from "../i18n";

const { msg, setErr, clear } = useMsg();

const emit = defineEmits<{ (e: "agreed", at: string): void }>();

const checked = ref(false);
const showLicense = ref(false);
const license = ref("");
const loading = ref(false);
const refused = ref(false);
useDialogBack(showLicense, () => (showLicense.value = false));

async function openLicense() {
  showLicense.value = true;
  if (license.value) return;
  loading.value = true;
  try {
    const res = await fetch("/LICENSE.txt");
    license.value = await res.text();
  } catch (e: any) {
    setErr(t("welcome.license_load_failed") + (e?.message || e));
  } finally {
    loading.value = false;
  }
}

function agree() {
  // 时间戳交给宿主落盘：同意是法律意义上的动作，不能等到向导走完才写。
  emit("agreed", new Date().toISOString());
}
</script>

<template>
  <div class="consent">
    <div class="hero">
      <img src="/logo.svg" alt="" width="72" height="72" />
      <div class="headline-sm">{{ t("welcome.consent_headline") }}</div>
      <p class="body-md muted">{{ t("welcome.consent_intro") }}</p>
    </div>

    <div class="card card-filled point">
      <div class="row-between"><span class="title-sm">{{ t("welcome.consent_license_title") }}</span><span class="chip chip-running"><span class="dot" />GPL-3.0</span></div>
      <p class="body-sm muted">
        {{ t("welcome.consent_license_p1") }}<b>{{ t("welcome.consent_license_bold") }}</b>{{ t("welcome.consent_license_p2") }}
      </p>
      <button class="btn btn-text btn-sm" @click="openLicense">
        <MIcon name="search" :size="16" /> {{ t("welcome.consent_view_license", { status: license.length ? t("welcome.consent_license_loaded") : t("welcome.consent_license_bundled") }) }}
      </button>
    </div>

    <div class="card card-filled point">
      <div class="title-sm">{{ t("welcome.consent_actions_title") }}</div>
      <ul class="list body-sm">
        <li>{{ t("welcome.consent_point1_a") }}<span class="mono">su</span>{{ t("welcome.consent_point1_b") }}<span class="mono">abox</span>{{ t("welcome.consent_point1_c") }}</li>
        <li>{{ t("welcome.consent_point2_a") }}<span class="mono">/data/adb/abox</span>{{ t("welcome.consent_point2_b") }}</li>
        <li>{{ t("welcome.consent_point3") }}</li>
      </ul>
    </div>

    <div class="card card-filled point">
      <div class="title-sm">{{ t("welcome.consent_network_title") }}</div>
      <p class="body-sm muted">
        {{ t("welcome.consent_network_body") }}
      </p>
    </div>

    <InlineError v-if="msg" :text="msg.text" :kind="msg.kind" @dismiss="clear()" />
    <label class="agree-row">
      <input type="checkbox" v-model="checked" id="agree-cb" />
      <span class="body-sm">{{ t("welcome.consent_agree_check") }}</span>
    </label>

    <div class="row" style="gap: 12px; margin-top: 8px">
      <button class="btn btn-filled grow" :disabled="!checked" @click="agree">
        <MIcon name="check" :size="18" /> {{ t("welcome.consent_agree_btn") }}
      </button>
      <button class="btn btn-text" @click="refused = true">{{ t("welcome.consent_disagree_btn") }}</button>
    </div>

    <p v-if="refused" class="body-sm" style="color: var(--m3-error)">
      {{ t("welcome.consent_refused") }}
    </p>

    <!-- 完整协议：App 内对话框，不交给系统浏览器 -->
    <div v-if="showLicense" class="dialog-scrim">
      <div class="m3-dialog">
        <div class="dlg-headline">GNU GENERAL PUBLIC LICENSE v3</div>
        <div class="license-body mono">
          <div v-if="loading" class="row"><span class="spinner" /> {{ t("welcome.consent_reading") }}</div>
          <pre v-else>{{ license }}</pre>
        </div>
        <div class="dlg-actions">
          <button class="btn btn-filled" @click="showLicense = false">{{ t("welcome.consent_close") }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.consent { display: flex; flex-direction: column; gap: 14px; }
.hero { text-align: center; display: flex; flex-direction: column; align-items: center; gap: 10px; margin: 8px 0 4px; }
.hero p { max-width: 420px; }
.point .title-sm { margin-bottom: 6px; }
.list { margin: 0; padding-left: 18px; display: flex; flex-direction: column; gap: 6px; }
.agree-row {
  display: flex; align-items: center; gap: 10px;
  padding: 12px 14px;
  border-radius: var(--m3-shape-sm);
  border: 1px solid var(--m3-outline);
  background: var(--m3-surface-container-low);
  cursor: pointer;
}
.agree-row input { width: 20px; height: 20px; accent-color: var(--m3-primary); }
.license-body {
  max-height: 55vh;
  overflow-y: auto;
  background: var(--m3-surface-container-lowest);
  border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-sm);
  padding: 12px;
  font-size: 11px;
  line-height: 16px;
}
.license-body pre { white-space: pre-wrap; margin: 0; font-family: inherit; }
</style>
