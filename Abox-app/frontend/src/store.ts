import { reactive, ref, watch } from "vue";
import type { Ref } from "vue";
import { SettingsService } from "../bindings/aboxapp";

// 返回手势关闭对话框：对话框打开时压一条 history 记录，Android 返回手势/返回键
// 触发 popstate 时关闭最上层对话框；用按钮关闭时消费掉这条 history。
type Closer = () => void;
const dialogStack: Closer[] = [];
let popInstalled = false;
let ignoreNextPop = 0;
function onPopState() {
  if (ignoreNextPop > 0) {
    ignoreNextPop--;
    return;
  }
  const c = dialogStack.pop();
  if (c) c();
}

export function useDialogBack(open: Ref<unknown>, close: () => void) {
  const closer: Closer = () => close();
  watch(
    () => !!open.value,
    (v) => {
      if (v) {
        if (!popInstalled) {
          window.addEventListener("popstate", onPopState);
          popInstalled = true;
        }
        dialogStack.push(closer);
        history.pushState({ __dlg: dialogStack.length }, "");
      } else {
        const i = dialogStack.lastIndexOf(closer);
        if (i >= 0) {
          dialogStack.splice(i, 1);
          ignoreNextPop++;
          history.back();
        }
      }
    },
  );
}

export interface Snackbar {
  text: string;
  kind: "info" | "error";
  id: number;
}

export const state = reactive({
  settings: {
    aboxPath: "",
    useSu: true,
    suPath: "",
    aboxHome: "",
    theme: "system",
    defaultNet: true,
    defaultDns: "",
    welcomeDone: false,
    terminalPty: true,
    termFontSize: 13,
    termFontFamily: "monospace",
    termTheme: "auto",
    termCursorBlink: true,
    termScrollback: 1000,
    termBell: false,
  } as Record<string, any>,
  loaded: false,
});

export const snack = ref<Snackbar | null>(null);
let snackSeq = 0;
let snackTimer: ReturnType<typeof setTimeout> | undefined;

// 把底层原始错误文本（绑定失败/panic/网络）净化成友好的 App 消息，避免系统风格弹窗观感。
function friendlyText(text: string): string {
  if (!text) return "操作失败";
  if (/binding call failed|bound method|panic:|unsupported protocol|net::|could not connect|connection refused|EOF$/i.test(text)) {
    return "操作失败，请重试或检查 Root 授权";
  }
  return text;
}

export function toast(text: string, kind: "info" | "error" = "info") {
  const t = kind === "error" ? friendlyText(text) : text;
  snack.value = { text: t, kind, id: ++snackSeq };
  clearTimeout(snackTimer);
  snackTimer = setTimeout(() => (snack.value = null), kind === "error" ? 5000 : 3000);
}

export function applyTheme(theme: string) {
  const root = document.documentElement;
  if (theme === "system") {
    const dark = window.matchMedia("(prefers-color-scheme: dark)").matches;
    root.setAttribute("data-theme", dark ? "dark" : "light");
  } else {
    root.setAttribute("data-theme", theme);
  }
}

window
  .matchMedia("(prefers-color-scheme: dark)")
  .addEventListener("change", () => applyTheme(state.settings.theme ?? "system"));

export async function loadSettings() {
  try {
    const res = await SettingsService.Get();
    if (res.ok && res.data) Object.assign(state.settings, res.data);
  } catch (e) {
    console.error("loadSettings", e);
  }
  state.loaded = true;
  applyTheme(state.settings.theme ?? "system");
}

export async function saveSettings(next?: Record<string, any>): Promise<boolean> {
  const payload = { ...state.settings, ...(next ?? {}) };
  try {
    const res = await SettingsService.Set(payload as any);
    if (res.ok) {
      if (res.data) Object.assign(state.settings, res.data);
      applyTheme(state.settings.theme ?? "system");
      return true;
    }
    toast(res.error || "保存失败", "error");
    return false;
  } catch (e: any) {
    toast("保存失败：" + (e?.message || e), "error");
    return false;
  }
}

/** 统一处理 Result：返回 data，失败时 toast 并抛错 */
export function unwrap(res: any, fallbackErr = "操作失败") {
  if (!res || res.error) throw new Error(res?.error || fallbackErr);
  return res;
}

// 版本号规范化：确保恰好一个前导 v（"v0.1-beta"/"0.1-beta" → "v0.1-beta"）
export function ver(s?: string): string {
  if (!s) return "-";
  const t = String(s).trim();
  return "v" + t.replace(/^v/i, "");
}

export function fmtTime(s?: string): string {
  if (!s) return "-";
  try {
    const d = new Date(s);
    if (isNaN(d.getTime())) return s;
    return d.toLocaleString();
  } catch {
    return s;
  }
}

export function netLabel(net?: string): string {
  switch (net) {
    case "shared":
      return "共享 Android 网络";
    case "none":
      return "仅回环";
    case "":
    case undefined:
      return "-";
    default:
      return net;
  }
}

export function stateChip(stateVal?: string): string {
  switch (stateVal) {
    case "running":
      return "chip-running";
    case "stale":
      return "chip-stale";
    case "error":
      return "chip-error";
    case "stopped":
      return "chip-stopped";
    default:
      return "chip-stopped";
  }
}

export function stateLabel(stateVal?: string): string {
  switch (stateVal) {
    case "running":
      return "运行中";
    case "stale":
      return "残留";
    case "error":
      return "错误";
    case "stopped":
      return "已停止";
    default:
      return stateVal || "未知";
  }
}
