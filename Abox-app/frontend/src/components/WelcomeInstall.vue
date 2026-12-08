<script setup lang="ts">
import { ref } from "vue";
import InstallCard from "./InstallCard.vue";
import { t } from "../i18n";

// 安装步骤单独成页：卡片自己会检查 root / 落点状态，这里只负责把「装好了」
// 反馈给向导（没装也能继续走，后面在容器页同样能提示）。
const emit = defineEmits<{ (e: "done"): void }>();

const card = ref<any>(null);

function next() {
  emit("done");
}
</script>

<template>
  <div class="install-step">
    <InstallCard ref="card" />
    <button class="btn btn-tonal" style="margin-top: 14px" @click="next">
      {{ t("welcome.install_continue") }}
    </button>
  </div>
</template>

<style scoped>
.install-step { display: flex; flex-direction: column; }
</style>
