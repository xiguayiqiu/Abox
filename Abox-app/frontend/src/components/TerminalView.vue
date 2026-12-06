<script setup lang="ts">
import { inject, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import type { Ref } from "vue";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { Events } from "@wailsio/runtime";
import MIcon from "./MIcon.vue";
import { AboxService, TerminalService } from "../../bindings/aboxapp";
import { state, toast } from "../store";

const terminalTarget = inject<Ref<string>>("terminalTarget", ref(""));

const instances = ref<any[]>([]);
const selected = ref("");
const sessionNo = ref(0);
const connecting = ref(false);
const termId = ref("");
const termMode = ref("");
const xtermEl = ref<HTMLElement | null>(null);
const inputLine = ref("");

let term: Terminal | null = null;
let fit: FitAddon | null = null;
let offData: (() => void) | null = null;
let offExit: (() => void) | null = null;
let resizeObserver: ResizeObserver | null = null;

// Go 端单参数 Emit 会把负载直接作为 ev.data（非数组），多参数才是数组。
function eventPayload(ev: any) {
  const d = ev?.data;
  return Array.isArray(d) ? d[0] : d;
}

function termTheme() {
  const mode = state.settings.termTheme || "auto";
  const dark = mode === "dark" || (mode === "auto" && window.matchMedia("(prefers-color-scheme: dark)").matches);
  return dark
    ? { background: "#0b090c", foreground: "#e6e0e9", cursor: "#d0bcff" }
    : { background: "#ffffff", foreground: "#1d1b20", cursor: "#6750a4" };
}

function applyTermOptions() {
  if (!term) return;
  const s = state.settings;
  term.options.fontSize = Number(s.termFontSize) || 13;
  term.options.fontFamily = s.termFontFamily || "monospace";
  term.options.cursorBlink = s.termCursorBlink !== false;
  term.options.scrollback = Number(s.termScrollback) || 1000;
  term.options.theme = termTheme();
}

function ensureTerm() {
  if (term) return;
  const s = state.settings;
  term = new Terminal({
    fontSize: Number(s.termFontSize) || 13,
    fontFamily: s.termFontFamily || "monospace",
    cursorBlink: s.termCursorBlink !== false,
    scrollback: Number(s.termScrollback) || 1000,
    allowProposedApi: true,
    theme: termTheme(),
  });
  fit = new FitAddon();
  term.loadAddon(fit);
  term.onData((d) => {
    if (termId.value) TerminalService.Write(termId.value, d);
  });
}

async function refreshInstances() {
  const res = await AboxService.Instances(false);
  instances.value = Array.isArray(res.data) ? res.data : [];
  if (!selected.value && instances.value.length) selected.value = instances.value[0].name;
}

async function connect() {
  if (!selected.value) {
    toast("请先选择运行中的容器", "error");
    return;
  }
  if (termId.value) await disconnect();
  connecting.value = true;
  try {
    const res = await TerminalService.Open(selected.value, sessionNo.value);
    if (!res.ok) {
      toast(res.error || "无法打开终端", "error");
      return;
    }
    const d = res.data as any;
    termId.value = d.id;
    termMode.value = d.mode;
    await nextTick();
    ensureTerm();
    applyTermOptions();
    if (xtermEl.value && term) {
      try {
        term.open(xtermEl.value);
        fit?.fit();
      } catch (e) {
        // 容器尺寸未就绪时延迟重试一次
        setTimeout(() => { try { fit?.fit(); } catch { /* ignore */ } }, 120);
      }
      term.writeln(`\x1b[1;35m[Abox] 已连接 ${selected.value} 会话 ${d.mode === "pty" ? "(PTY)" : "(管道)"}\x1b[0m`);
      term.focus();
    }
    offData = Events.On("terminal:data", (ev: any) => {
      const p = eventPayload(ev);
      if (p && p.id === termId.value && term) term.write(p.data);
    });
    offExit = Events.On("terminal:exit", (ev: any) => {
      const p = eventPayload(ev);
      if (p && p.id === termId.value) {
        term?.writeln(`\r\n\x1b[33m[Abox] 会话结束 (code ${p.code})\x1b[0m`);
        termId.value = "";
        termMode.value = "";
      }
    });
    resizeObserver = new ResizeObserver(() => fit?.fit());
    if (xtermEl.value) resizeObserver.observe(xtermEl.value);
  } catch (e: any) {
    toast(e?.message || "连接失败", "error");
  } finally {
    connecting.value = false;
  }
}

async function disconnect() {
  if (termId.value) await TerminalService.Close(termId.value);
  termId.value = "";
  offData?.();
  offExit?.();
  offData = null;
  offExit = null;
  resizeObserver?.disconnect();
  resizeObserver = null;
}

function sendLine() {
  if (!termId.value || !inputLine.value) return;
  TerminalService.Write(termId.value, inputLine.value + "\n");
  inputLine.value = "";
}

watch(terminalTarget, (v) => {
  if (v) {
    selected.value = v;
    terminalTarget.value = "";
    connect();
  }
});

// 终端设置变化时实时套用
watch(
  () => [
    state.settings.termFontSize,
    state.settings.termFontFamily,
    state.settings.termTheme,
    state.settings.termCursorBlink,
    state.settings.termScrollback,
    state.settings.theme,
  ],
  () => applyTermOptions(),
);

onMounted(async () => {
  await refreshInstances();
  if (terminalTarget.value) {
    selected.value = terminalTarget.value;
    terminalTarget.value = "";
    connect();
  }
});

onBeforeUnmount(disconnect);
</script>

<template>
  <div class="term-page">
    <div class="term-toolbar">
      <div class="term-picker">
        <MIcon name="box" :size="18" class="pk-icon" />
        <select v-model="selected" :disabled="!!termId">
          <option value="" disabled>选择容器…</option>
          <option v-for="i in instances" :key="i.name" :value="i.name">
            {{ i.name }} ({{ i.state }})
          </option>
        </select>
      </div>
      <label class="sess-field">会话
        <input type="number" v-model.number="sessionNo" min="0" max="9" />
      </label>
      <button v-if="!termId" class="btn btn-filled btn-sm" :disabled="connecting || !selected" @click="connect">
        <span v-if="connecting" class="spinner" /><MIcon v-else name="play" :size="16" /> 连接
      </button>
      <button v-else class="btn btn-tonal btn-sm" @click="disconnect"><MIcon name="close" :size="16" /> 断开</button>
      <button class="icon-btn" @click="refreshInstances" title="刷新列表"><MIcon name="refresh" /></button>
    </div>

    <div v-if="termId" class="term-status">
      <span class="dot-live"></span>已连接 {{ selected }}
      <span class="muted mono">· {{ termMode === 'pty' ? 'PTY' : '管道' }}</span>
    </div>

    <div v-if="!instances.length" class="empty-card">
      <div class="empty-icon"><MIcon name="terminal" :size="28" /></div>
      <div class="title-sm">没有运行中的容器</div>
      <div class="body-sm muted">先到「容器」页启动一个，再回来连接终端</div>
    </div>

    <template v-else>
      <div class="term-body">
        <!-- xterm 容器常驻，保证 term.open 时机稳定；未连接时用覆盖层引导 -->
        <div ref="xtermEl" class="term-surface" :class="{ hidden: !termId }" />
        <div v-if="!termId" class="term-overlay">
          <div class="empty-icon"><MIcon name="terminal" :size="28" /></div>
          <div class="title-sm">未连接终端</div>
          <div class="body-sm muted">从上方选择运行中的容器，点「连接」进入 shell</div>
          <button class="btn btn-filled" style="margin-top: 16px" :disabled="!selected || connecting" @click="connect">
            <span v-if="connecting" class="spinner" /><MIcon v-else name="play" :size="18" /> 连接 {{ selected }}
          </button>
        </div>
      </div>
      <div v-if="termId" class="term-input-row">
        <input
          type="text"
          v-model="inputLine"
          placeholder="输入命令并发送（也可直接在上方终端打字）"
          @keyup.enter="sendLine"
        />
        <button class="icon-btn send-btn" @click="sendLine"><MIcon name="send" /></button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.term-page { display: flex; flex-direction: column; height: calc(100vh - 56px - env(safe-area-inset-top) - 80px - 24px - env(safe-area-inset-bottom)); margin-top: -4px; }
.term-toolbar { display: flex; gap: 8px; align-items: center; padding: 8px 4px; flex-shrink: 0; }
.term-picker {
  flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px;
  height: 40px; padding: 0 10px;
  border: 1px solid var(--m3-outline); border-radius: var(--m3-shape-sm);
  background: var(--m3-surface-container-low);
}
.pk-icon { color: var(--m3-on-surface-variant); flex-shrink: 0; }
.term-picker select {
  flex: 1; min-width: 0; height: 100%; border: none; background: transparent;
  color: var(--m3-on-surface); font-family: var(--m3-font); font-size: 14px;
}
.term-picker select:focus { outline: none; }
.sess-field {
  display: flex; align-items: center; gap: 6px; height: 40px; padding: 0 10px;
  border: 1px solid var(--m3-outline); border-radius: var(--m3-shape-sm);
  font-size: 12px; color: var(--m3-on-surface-variant);
}
.sess-field input {
  width: 40px; height: 28px; border: none; background: transparent;
  color: var(--m3-on-surface); font-family: var(--m3-font); text-align: center;
}
.sess-field input:focus { outline: none; }
.term-status {
  display: flex; align-items: center; gap: 8px;
  margin: 0 4px 8px; padding: 6px 12px;
  border-radius: var(--m3-shape-sm);
  background: var(--m3-success-container);
  color: var(--m3-on-success);
  font-size: 13px; font-weight: 500;
}
.dot-live { width: 8px; height: 8px; border-radius: 50%; background: var(--m3-success); box-shadow: 0 0 0 3px rgba(56,106,32,.2); }
.term-body { position: relative; flex: 1; min-height: 200px; }
.term-surface {
  position: absolute;
  inset: 0;
  border-radius: var(--m3-shape-md);
  overflow: hidden;
  background: #0b090c;
  border: 1px solid var(--m3-outline-variant);
}
.term-surface.hidden { visibility: hidden; }
.term-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  gap: 6px;
  padding: 24px;
  border-radius: var(--m3-shape-md);
  border: 1px solid var(--m3-outline-variant);
  background: var(--m3-surface-container-low);
}
.term-overlay .empty-icon {
  width: 56px; height: 56px; border-radius: 50%;
  display: flex; align-items: center; justify-content: center;
  background: var(--m3-secondary-container); color: var(--m3-on-secondary-container);
  margin-bottom: 8px;
}
.term-input-row { display: flex; gap: 8px; padding: 8px 0 12px; flex-shrink: 0; align-items: center; }
.term-input-row input {
  flex: 1; height: 44px; border-radius: var(--m3-shape-full);
  border: 1px solid var(--m3-outline); background: var(--m3-surface-container-low);
  color: var(--m3-on-surface); padding: 0 16px; font-family: var(--m3-font-mono); font-size: 13px;
}
.term-input-row input:focus { outline: 2px solid var(--m3-primary); border-color: transparent; }
.send-btn { background: var(--m3-primary); color: var(--m3-on-primary); }
.send-btn:hover { filter: brightness(1.05); }
</style>
