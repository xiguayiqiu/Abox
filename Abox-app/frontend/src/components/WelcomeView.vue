<script setup lang="ts">
import { onMounted, ref } from "vue";
import MIcon from "./MIcon.vue";
import InstallCard from "./InstallCard.vue";
import GuideView from "./GuideView.vue";
import { AboxService } from "../../bindings/aboxapp";
import { saveSettings, state, toast } from "../store";

const info = ref<any>(null);
const checking = ref(false);
const check = ref<any>(null);
const showGuide = ref(false);

async function loadInfo() {
  checking.value = true;
  try {
    const res = await AboxService.Info();
    info.value = res.data;
    if (!res.ok) toast(res.error || "获取信息失败", "error");
  } finally {
    checking.value = false;
  }
}

async function runCheck() {
  checking.value = true;
  check.value = null;
  try {
    const res = await AboxService.Check();
    check.value = res.data;
    if (res.error) toast(res.error, "error");
  } finally {
    checking.value = false;
  }
}

function finish() {
  // 乐观更新：先让欢迎页消失进入主页，持久化 best-effort。
  state.settings.welcomeDone = true;
  saveSettings({ welcomeDone: true }).catch((e: any) => {
    toast("已进入，但设置保存失败：" + (e?.message || e), "error");
  });
}

onMounted(loadInfo);
</script>

<template>
  <GuideView v-if="showGuide" @back="showGuide = false" />

  <div v-else class="welcome">
    <div class="welcome-hero">
      <img src="/logo.svg" alt="Abox" width="96" height="96" />
      <h1 class="headline-md">欢迎使用 Abox</h1>
      <p class="body-md muted">
        在已 Root 的 Android 上运行标准 Linux 发行版。本应用通过设备上的
        <b>abox</b> 二进制管理容器：查看环境、启停实例、进入终端。
      </p>
    </div>

    <div class="card card-filled">
      <div class="row-between">
        <span class="title-md">环境状态</span>
        <button class="icon-btn" @click="loadInfo" :disabled="checking"><MIcon name="refresh" /></button>
      </div>
      <div v-if="checking" class="row" style="padding: 12px 0"><span class="spinner" /> 正在探测…</div>
      <template v-else-if="info">
        <div class="kv"><span class="k">abox 二进制</span><span class="v mono">{{ info.aboxPath || "未找到" }}</span></div>
        <div class="kv"><span class="k">版本</span><span class="v mono">{{ info.version || "-" }}</span></div>
        <div class="kv">
          <span class="k">可运行</span>
          <span class="v">
            <span v-if="info.runnable === true" class="chip chip-running"><span class="dot" />可以</span>
            <span v-else-if="info.runnable === false" class="chip chip-error"><span class="dot" />受限</span>
            <span v-else class="chip chip-stopped"><span class="dot" />未知</span>
          </span>
        </div>
        <p v-if="info.error" class="body-sm" style="color: var(--m3-error); margin-top: 8px">{{ info.error }}</p>
        <p v-if="info.suggest" class="body-sm muted" style="margin-top: 8px">{{ info.suggest }}</p>
      </template>
    </div>

    <InstallCard @changed="loadInfo" />

    <div class="card card-outlined">
      <span class="title-md">三步上手</span>
      <ol class="steps">
        <li>
          <span class="step-no">1</span>
          <div>
            <div class="title-sm">安装 abox</div>
            <div class="body-sm muted">用上方「Abox 安装」卡片一键完成：快速安装免重启，Magisk 模块装进 <span class="mono">/system/bin</span> 需重启。</div>
          </div>
        </li>
        <li>
          <span class="step-no">2</span>
          <div>
            <div class="title-sm">准备发行版</div>
            <div class="body-sm muted">PC 上用 <span class="mono">abox img …</span> 制作 ext4 磁盘，或解包 rootfs 目录后 push 到设备。</div>
          </div>
        </li>
        <li>
          <span class="step-no">3</span>
          <div>
            <div class="title-sm">启动并使用</div>
            <div class="body-sm muted">在「容器」页新建实例，在「终端」页输入命令。首次执行会弹出 Root 授权。</div>
          </div>
        </li>
      </ol>
      <button class="btn btn-tonal" style="margin-top: 8px" @click="runCheck" :disabled="checking">
        <MIcon name="search" :size="18" /> 运行环境检查（abox check）
      </button>
      <div v-if="check" class="check-summary">
        <div class="kv"><span class="k">结论</span><span class="v">
          <span v-if="check.runnable" class="chip chip-running"><span class="dot" />可运行</span>
          <span v-else class="chip chip-error"><span class="dot" />不可运行</span>
        </span></div>
        <div v-if="check.sources?.length" class="kv"><span class="k">来源</span><span class="v mono">{{ check.sources.join(", ") }}</span></div>
        <div v-if="check.network?.length" class="kv"><span class="k">网络</span><span class="v mono">{{ check.network.join(", ") }}</span></div>
        <div v-if="check.suggest" class="kv"><span class="k">建议</span><span class="v">{{ check.suggest }}</span></div>
      </div>
    </div>

    <div class="welcome-actions">
      <button class="btn btn-outlined" @click="showGuide = true">
        <MIcon name="info" :size="18" /> 轻松使用指南
      </button>
      <button class="btn btn-filled" @click="finish">
        <MIcon name="check" :size="18" /> 开始使用
      </button>
    </div>
    <p class="body-sm muted" style="text-align:center; margin-top:12px">
      设置页包含 {{ state.settings.useSu ? "su 提权" : "直接执行" }} · abox 路径 {{ state.settings.aboxPath || "自动" }}
    </p>
  </div>
</template>

<style scoped>
.welcome {
  min-height: 100%;
  overflow-y: auto;
  padding: 32px 20px 48px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.welcome-hero { text-align: center; margin: 24px 0 8px; display: flex; flex-direction: column; align-items: center; gap: 12px; }
.welcome-hero p { max-width: 420px; }
.steps { list-style: none; margin-top: 12px; display: flex; flex-direction: column; gap: 14px; }
.steps li { display: flex; gap: 12px; }
.step-no {
  width: 28px; height: 28px; flex-shrink: 0;
  border-radius: 50%;
  background: var(--m3-primary-container);
  color: var(--m3-on-primary-container);
  display: flex; align-items: center; justify-content: center;
  font-size: 14px; font-weight: 500;
}
.check-summary { margin-top: 12px; border-top: 1px solid var(--m3-outline-variant); padding-top: 8px; }
.welcome-actions { display: flex; justify-content: center; gap: 12px; margin-top: 8px; flex-wrap: wrap; }
.welcome-actions .btn { padding: 0 24px; }
</style>
