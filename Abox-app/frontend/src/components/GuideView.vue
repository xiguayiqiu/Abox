<script setup lang="ts">
import { computed, ref } from "vue";
import MIcon from "./MIcon.vue";
import { t } from "../i18n";

defineEmits<{ (e: "back"): void }>();

const tab = ref<"steps" | "ref">("steps");

interface Step {
  n: number;
  icon: string;
  title: string;
  desc: string;
  entry: string;
  cmd: string;
  note?: string;
}

const steps = computed<Step[]>(() => [
  {
    n: 1, icon: "box", title: t("guide.step1_title"),
    desc: t("guide.step1_desc"),
    entry: t("guide.step1_entry"),
    cmd: "abox rootfs alpine.tar.gz /data/local/Abox/Roofs/alpine",
    note: t("guide.step1_note"),
  },
  {
    n: 2, icon: "play", title: t("guide.step2_title"),
    desc: t("guide.step2_desc"),
    entry: t("guide.step2_entry"),
    cmd: "abox start -r /data/local/Abox/Roofs/alpine -n alpine --net",
    note: t("guide.step2_note"),
  },
  {
    n: 3, icon: "check", title: t("guide.step3_title"),
    desc: t("guide.step3_desc"),
    entry: t("guide.step3_entry"),
    cmd: `${t("guide.arg_alias")} alpine · ${t("guide.label_source")} /data/local/Abox/Roofs/alpine · --net · -s /sdcard/Download`,
  },
  {
    n: 4, icon: "settings", title: t("guide.step4_title"),
    desc: t("guide.step4_desc"),
    entry: t("guide.step4_entry"),
    cmd: "abox stop -n alpine",
  },
  {
    n: 5, icon: "terminal", title: t("guide.step5_title"),
    desc: t("guide.step5_desc"),
    entry: t("guide.step5_entry"),
    cmd: `abox -n alpine shell        # ${t("guide.step5_cmd_note")}`,
    note: t("guide.step5_note", { cmd: "abox -n alpine exec='uname -a' -j" }),
  },
]);

interface Cmd { group: string; name: string; usage: string; desc: string }
const cmdRef = computed<Cmd[]>(() => [
  { group: t("guide.grp_rootfs"), name: "rootfs", usage: `abox rootfs <${t("guide.arg_archive_or_dir")}> <${t("guide.arg_extract_path")}> [--force]`, desc: t("guide.cmd_rootfs_desc") },

  { group: t("guide.grp_lifecycle"), name: "ps", usage: "abox ps [-a] [-j]", desc: t("guide.cmd_ps_desc") },
  { group: t("guide.grp_lifecycle"), name: "status", usage: `abox status -n <${t("guide.arg_alias")}> [-j]`, desc: t("guide.cmd_status_desc") },
  { group: t("guide.grp_lifecycle"), name: "stop", usage: `abox stop -n <${t("guide.arg_alias")}> | stop all [--force] [--keep] [--wait 20s]`, desc: t("guide.cmd_stop_desc") },

  { group: t("guide.grp_enter"), name: "enter", usage: `abox -n <${t("guide.arg_alias")}> enter [--session 0] [--shell bash]`, desc: t("guide.cmd_enter_desc") },
  { group: t("guide.grp_enter"), name: "shell", usage: `abox -n <${t("guide.arg_alias")}> shell [${t("guide.arg_session")}]`, desc: t("guide.cmd_shell_desc") },
  { group: t("guide.grp_enter"), name: "exec", usage: `abox -n <${t("guide.arg_alias")}> exec='${t("guide.arg_command")}' [-j]`, desc: t("guide.cmd_exec_desc") },

  { group: t("guide.grp_other"), name: "check", usage: "abox check [-j]", desc: t("guide.cmd_check_desc") },
  { group: t("guide.grp_other"), name: "doctor", usage: "abox doctor [-j]", desc: t("guide.cmd_doctor_desc") },
  { group: t("guide.grp_other"), name: "version", usage: "abox version", desc: t("guide.cmd_version_desc") },
]);

const groups = computed(() => Array.from(new Set(cmdRef.value.map((r) => r.group))));
</script>

<template>
  <div class="guide">
    <header class="guide-bar">
      <button class="icon-btn" @click="$emit('back')"><MIcon name="chevron" style="transform: rotate(180deg)" /></button>
      <img src="/logo.svg" alt="Abox" class="guide-logo" />
      <span class="title-lg">{{ t("guide.title") }}</span>
    </header>

    <div class="seg-bar">
      <div class="segmented">
        <button :class="{ on: tab === 'steps' }" @click="tab = 'steps'">{{ t("guide.tab_steps") }}</button>
        <button :class="{ on: tab === 'ref' }" @click="tab = 'ref'">{{ t("guide.tab_ref") }}</button>
      </div>
    </div>

    <div class="guide-body">
      <!-- 六步 -->
      <template v-if="tab === 'steps'">
        <p class="guide-intro body-md muted">{{ t("guide.intro_steps") }}</p>
        <div v-for="s in steps" :key="s.n" class="step-card">
          <div class="step-no">{{ s.n }}</div>
          <div class="step-main">
            <div class="step-title-row">
              <MIcon :name="s.icon" :size="18" class="step-icon" />
              <span class="title-md">{{ s.title }}</span>
            </div>
            <p class="step-desc body-sm">{{ s.desc }}</p>
            <div class="step-entry"><MIcon name="chevron" :size="14" /> {{ s.entry }}</div>
            <code class="step-cmd mono">{{ s.cmd }}</code>
            <p v-if="s.note" class="step-note body-sm">※ {{ s.note }}</p>
          </div>
        </div>
        <div class="guide-tip card card-tonal">
          <b>{{ t("guide.tip_net_label") }}</b>{{ t("guide.tip_net_omit") }}<span class="mono">--net</span>{{ t("guide.tip_net_only_lo") }}
          <span class="mono">--net</span>{{ t("guide.tip_net_shares") }}<br />
          <b>{{ t("guide.label_source") }}</b>{{ t("guide.tip_src_only") }}<span class="mono">-r {{ t("guide.arg_rootfs_dir") }}</span>{{ t("guide.tip_src_one") }}
          <span class="mono">abox rootfs &lt;{{ t("guide.arg_archive") }}&gt; &lt;{{ t("guide.arg_dir") }}&gt;</span>{{ t("guide.tip_src_then") }}
        </div>
      </template>

      <!-- 命令速查 -->
      <template v-else>
        <p class="guide-intro body-md muted">{{ t("guide.intro_ref_a") }}<span class="mono">abox --help</span>{{ t("guide.intro_ref_b") }}</p>
        <div v-for="g in groups" :key="g" class="ref-group">
          <div class="ref-ghead">{{ g }}</div>
          <div v-for="c in cmdRef.filter((x) => x.group === g)" :key="c.name" class="ref-item">
            <div class="ref-top">
              <span class="ref-name mono">{{ c.name }}</span>
              <span class="ref-desc">{{ c.desc }}</span>
            </div>
            <code class="ref-usage mono">{{ c.usage }}</code>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.guide { position: fixed; inset: 0; background: var(--m3-background); display: flex; flex-direction: column; z-index: 60; }
.guide-bar {
  display: flex; align-items: center; gap: 8px;
  height: calc(56px + env(safe-area-inset-top));
  padding: env(safe-area-inset-top) 12px 0;
  background: var(--m3-surface);
  box-shadow: 0 1px 3px 1px rgba(0, 0, 0, .08);
  flex-shrink: 0;
}
.guide-logo { width: 32px; height: 32px; border-radius: var(--m3-shape-md); flex-shrink: 0; box-shadow: 0 1px 2px rgba(0, 0, 0, .25); }
.seg-bar { padding: 12px 16px 0; flex-shrink: 0; }
.guide-body { flex: 1; overflow-y: auto; padding: 12px 16px calc(24px + env(safe-area-inset-bottom)); }
.guide-intro { margin-bottom: 14px; }
.step-card {
  display: flex; gap: 14px;
  background: var(--m3-surface-container-low);
  border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-lg);
  padding: 16px; margin-bottom: 12px;
}
.step-no {
  width: 32px; height: 32px; flex-shrink: 0; border-radius: 50%;
  background: var(--m3-primary); color: var(--m3-on-primary);
  display: flex; align-items: center; justify-content: center;
  font-size: 15px; font-weight: 700;
}
.step-main { flex: 1; min-width: 0; }
.step-title-row { display: flex; align-items: center; gap: 8px; margin-bottom: 6px; }
.step-icon { color: var(--m3-primary); }
.step-desc { color: var(--m3-on-surface-variant); margin-bottom: 10px; }
.step-entry {
  display: inline-flex; align-items: center; gap: 4px;
  font-size: 12px; font-weight: 500; color: var(--m3-primary);
  background: var(--m3-primary-container);
  padding: 4px 10px; border-radius: var(--m3-shape-full); margin-bottom: 10px;
}
.step-cmd {
  display: block; background: var(--m3-surface-container-highest); color: var(--m3-on-surface);
  border-radius: var(--m3-shape-sm); padding: 10px 12px; font-size: 12px; line-height: 17px; word-break: break-all;
}
.step-note { color: var(--m3-on-surface-variant); margin-top: 8px; font-size: 12px; }
.guide-tip { margin-top: 8px; line-height: 20px; }
.guide-tip .mono { font-size: 12px; }
.ref-group { margin-bottom: 16px; }
.ref-ghead { font-size: 13px; font-weight: 500; color: var(--m3-primary); margin-bottom: 8px; }
.ref-item {
  background: var(--m3-surface-container-low); border: 1px solid var(--m3-outline-variant);
  border-radius: var(--m3-shape-md); padding: 10px 12px; margin-bottom: 8px;
}
.ref-top { display: flex; align-items: baseline; gap: 8px; margin-bottom: 6px; }
.ref-name { font-size: 13px; font-weight: 700; color: var(--m3-on-surface); }
.ref-desc { font-size: 12px; color: var(--m3-on-surface-variant); }
.ref-usage {
  display: block; background: var(--m3-surface-container-highest); color: var(--m3-on-surface);
  border-radius: var(--m3-shape-xs); padding: 8px 10px; font-size: 11px; line-height: 16px; word-break: break-all;
}
</style>
