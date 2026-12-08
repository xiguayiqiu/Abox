<script setup lang="ts">
import { computed, ref } from "vue";
import MIcon from "./MIcon.vue";
import InlineError from "./InlineError.vue";
import WelcomeConsent from "./WelcomeConsent.vue";
import WelcomeEnv from "./WelcomeEnv.vue";
import WelcomeInstall from "./WelcomeInstall.vue";
import WelcomeSteps from "./WelcomeSteps.vue";
import { saveSettings, state, useMsg } from "../store";
import { t } from "../i18n";

const { msg, setErr, clear } = useMsg();

// 欢迎流程拆成四个独立页面（协议 / 环境 / 安装 / 上手），一次只出现一个。
// 协议页是第一关：没同意就不挂载后面的页面，因此不会提前发起任何 su / abox 探测。
const steps = computed(() => [
  { key: "consent", label: t("welcome.step_consent") },
  { key: "env", label: t("welcome.step_env") },
  { key: "install", label: t("welcome.step_install") },
  { key: "steps", label: t("welcome.step_steps") },
]);
const last = computed(() => steps.value.length - 1);

const agreed = computed(() => !!state.settings.agreedAt);
const at = ref(agreed.value ? 1 : 0);

async function onAgreed(ts: string) {
  state.settings.agreedAt = ts;
  // 同意要立刻落盘：中途杀掉 App 也不该再问一次
  const ok = await saveSettings({ agreedAt: ts });
  if (!ok) setErr(t("welcome.save_agreement_failed"));
  at.value = 1;
}

function finish() {
  // 乐观更新：先让欢迎流程消失进入主页，持久化 best-effort。
  state.settings.welcomeDone = true;
  saveSettings({ welcomeDone: true }).catch((e: any) => {
    setErr(t("welcome.entered_save_failed") + (e?.message || e));
  });
}

function skipTo(i: number) {
  // 只能跳到已经过完协议的位置
  if (!agreed.value && i > 0) return;
  at.value = i;
}
</script>

<template>
  <div class="welcome">
    <header class="welcome-head">
      <img src="/logo.svg" alt="" width="40" height="40" />
      <div class="grow">
        <div class="title-md">{{ t("welcome.title") }}</div>
        <div class="body-sm muted">{{ t("welcome.subtitle") }}</div>
      </div>
    </header>

    <nav class="stepper" :aria-label="t('welcome.stepper_aria')">
      <button v-for="(s, i) in steps" :key="s.key" class="step" :class="{ on: i === at, done: i < at }"
              :disabled="!agreed && i > 0" @click="skipTo(i)">
        <span class="step-dot">
          <MIcon v-if="i < at" name="check" :size="14" />
          <template v-else>{{ i + 1 }}</template>
        </span>
        <span class="step-label">{{ s.label }}</span>
      </button>
    </nav>

    <div class="welcome-body">
      <InlineError v-if="msg" :text="msg.text" :kind="msg.kind" @dismiss="clear()" />
      <WelcomeConsent v-if="at === 0" @agreed="onAgreed" />
      <WelcomeEnv v-else-if="at === 1" />
      <WelcomeInstall v-else-if="at === 2" @done="at = 3" />
      <WelcomeSteps v-else />
    </div>

    <!-- 协议页自带「同意并继续」，不显示导航 -->
    <footer v-if="at > 0" class="welcome-nav">
      <button class="btn btn-text" :disabled="at <= 1" @click="at -= 1">
        <MIcon name="chevron" :size="18" style="transform: rotate(180deg)" /> {{ t("welcome.prev") }}
      </button>
      <span class="grow"></span>
      <button v-if="at < last" class="btn btn-filled" @click="at += 1">
        {{ t("welcome.next") }} <MIcon name="chevron" :size="18" />
      </button>
      <button v-else class="btn btn-filled" @click="finish">
        <MIcon name="check" :size="18" /> {{ t("welcome.start") }}
      </button>
    </footer>
  </div>
</template>

<style scoped>
.welcome {
  min-height: 100%;
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 8px 0 4px;
}
.welcome-head { display: flex; align-items: center; gap: 12px; padding: 8px 0; }
.welcome-head img { border-radius: var(--m3-shape-md); }

/* 步骤条：当前步主色实心、已过步打勾、未到的禁用 */
.stepper {
  display: flex;
  gap: 4px;
  padding: 4px 0 10px;
  border-bottom: 1px solid var(--m3-outline-variant);
}
.step {
  flex: 1;
  display: flex; flex-direction: column; align-items: center; gap: 4px;
  padding: 6px 0;
  border: none; background: transparent;
  color: var(--m3-on-surface-variant);
  font-family: var(--m3-font); font-size: 11px;
  cursor: pointer;
}
.step:disabled { opacity: .4; cursor: default; }
.step-dot {
  width: 26px; height: 26px; border-radius: 50%;
  display: flex; align-items: center; justify-content: center;
  background: var(--m3-surface-container-high);
  color: var(--m3-on-surface-variant);
  font-size: 12px; font-weight: 500;
}
.step.on { color: var(--m3-primary); font-weight: 500; }
.step.on .step-dot { background: var(--m3-primary); color: var(--m3-on-primary); }
.step.done .step-dot { background: var(--m3-primary-container); color: var(--m3-on-primary-container); }

.welcome-body { flex: 1; min-height: 0; }
.welcome-nav {
  position: sticky;
  bottom: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 0 4px;
  background: linear-gradient(to top, var(--m3-background) 60%, transparent);
}
</style>
