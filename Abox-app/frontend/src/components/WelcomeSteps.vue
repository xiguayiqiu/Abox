<script setup lang="ts">
import { ref } from "vue";
import MIcon from "./MIcon.vue";
import GuideView from "./GuideView.vue";
import { t } from "../i18n";

const showGuide = ref(false);
</script>

<template>
  <GuideView v-if="showGuide" @back="showGuide = false" />

  <div v-else class="steps-page">
    <div class="card card-outlined">
      <span class="title-md">{{ t("welcome.steps_title") }}</span>
      <ol class="steps">
        <li>
          <span class="step-no">1</span>
          <div>
            <div class="title-sm">{{ t("welcome.steps_item1_title") }}</div>
            <div class="body-sm muted">{{ t("welcome.steps_item1_body_a") }}<span class="mono">/data/local/abox/bin</span>{{ t("welcome.steps_item1_body_b") }}</div>
          </div>
        </li>
        <li>
          <span class="step-no">2</span>
          <div>
            <div class="title-sm">{{ t("welcome.steps_item2_title") }}</div>
            <div class="body-sm muted">{{ t("welcome.steps_item2_body_a") }}<span class="mono">{{ t("welcome.steps_item2_cmd") }}</span>{{ t("welcome.steps_item2_body_b") }}</div>
          </div>
        </li>
        <li>
          <span class="step-no">3</span>
          <div>
            <div class="title-sm">{{ t("welcome.steps_item3_title") }}</div>
            <div class="body-sm muted">{{ t("welcome.steps_item3_body") }}</div>
          </div>
        </li>
      </ol>
      <button class="btn btn-tonal" style="margin-top: 12px" @click="showGuide = true">
        <MIcon name="info" :size="18" /> {{ t("welcome.steps_guide_btn") }}
      </button>
    </div>

    <p class="body-sm muted">
      {{ t("welcome.steps_note") }}
    </p>
  </div>
</template>

<style scoped>
.steps-page { display: flex; flex-direction: column; gap: 14px; }
.steps { list-style: none; margin: 12px 0 0; padding: 0; display: flex; flex-direction: column; gap: 14px; }
.steps li { display: flex; gap: 12px; }
.step-no {
  width: 28px; height: 28px; flex-shrink: 0;
  border-radius: 50%;
  background: var(--m3-primary-container);
  color: var(--m3-on-primary-container);
  display: flex; align-items: center; justify-content: center;
  font-size: 14px; font-weight: 500;
}
</style>
