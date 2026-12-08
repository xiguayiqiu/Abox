import { reactive, ref, watch } from "vue";
import type { Ref } from "vue";
import { SettingsService } from "../bindings/aboxapp";
import { active as activeLang, setLanguage, t } from "./i18n";
import type { Lang } from "./i18n";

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

export const state = reactive({
  settings: {
    aboxPath: "",
    useSu: true,
    suPath: "",
    aboxHome: "",
    theme: "system",
    language: "system", // 语言偏好：system / zh / en
    uiLang: "", // 解析后的实际语言（zh / en），回写给 Go 侧出文案
    defaultNet: true,
    defaultDns: "",
    welcomeDone: false,
    agreedAt: "", // 同意 GPL-3.0 条款的时间戳；空 = 未同意（同意前不探测设备、不执行 abox）
  } as Record<string, any>,
  loaded: false,
});

// App 内不显示任何浮动消息气泡（原来那条 snackbar 已整条删掉）。
// toast() 保留成唯一的「结果上报」出口：info 完全静默，error 只进 console，
// 需要让用户看见的失败一律就地渲染（InlineError.vue），而不是弹一下就消失。
export function toast(text: string, kind: "info" | "error" = "info") {
  if (kind === "error") console.warn("[abox:error]", text);
  else console.debug("[abox]", text);
}

export interface InlineMsg {
  kind: "info" | "error";
  text: string;
}

// useMsg 给每个视图一条可关闭的就地消息，取代原来的浮动气泡。
export function useMsg() {
  const msg = ref<InlineMsg | null>(null);
  return {
    msg,
    setErr: (text: string) => {
      msg.value = { kind: "error", text };
    },
    setInfo: (text: string) => {
      msg.value = { kind: "info", text };
    },
    clear: () => {
      msg.value = null;
    },
  };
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
  // 老配置里没有 language 字段，空值必须归到 system，否则设置页三档全不高亮
  if (!state.settings.language) state.settings.language = "system";
  state.loaded = true;
  applyTheme(state.settings.theme ?? "system");
  applyLanguage();
}

/** 应用界面语言：偏好交给 i18n，再把解析出的实际语言回写给 Go，后端文案跟着变。 */
export function applyLanguage() {
  setLanguage((state.settings.language as Lang) || "system");
  // <html lang> 影响读屏与字体回退，跟着实际生效的语言走
  document.documentElement.lang = activeLang.value === "zh" ? "zh-CN" : "en";
  void syncUiLang();
}

async function syncUiLang() {
  const resolved = activeLang.value;
  if (state.settings.uiLang === resolved) return;
  state.settings.uiLang = resolved;
  try {
    await SettingsService.Set({ ...state.settings } as any);
  } catch (e) {
    console.warn("syncUiLang", e);
  }
}

export async function saveSettings(next?: Record<string, any>): Promise<boolean> {
  const payload = { ...state.settings, ...(next ?? {}) };
  try {
    const res = await SettingsService.Set(payload as any);
    if (res.ok) {
      if (res.data) Object.assign(state.settings, res.data);
      applyTheme(state.settings.theme ?? "system");
      applyLanguage();
      return true;
    }
    toast(res.error || t("labels.save_failed"), "error");
    return false;
  } catch (e: any) {
    toast(t("labels.save_failed_detail", { detail: e?.message || e }), "error");
    return false;
  }
}

/** 统一处理 Result：返回 data，失败时 toast 并抛错 */
export function unwrap(res: any, fallbackErr = t("labels.operation_failed")) {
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
      return t("labels.net_shared");
    case "none":
      return t("labels.net_loopback");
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
      return t("labels.state_running");
    case "stale":
      return t("labels.state_stale");
    case "error":
      return t("labels.state_error");
    case "stopped":
      return t("labels.state_stopped");
    default:
      return stateVal || t("labels.state_unknown");
  }
}

// ---- 软键盘 ----
//
// manifest 用的是 adjustResize：键盘弹出时 WebView 自身被压矮，innerHeight 随之变小，
// visualViewport 和它基本一致，所以没法靠 vv.height 差值判断。这里用「比见过的最高
// 高度矮出一截」当键盘在弹着的信号，并用宽度不变排除旋转与分屏（那两种情况高度也会变）。
export const keyboardOpen = ref(false);
export const keyboardHeight = ref(0);

let kbMaxH = 0;
let kbMaxW = 0;
let kbListening = false;

const KB_MIN_GAP = 140; // 小于这个差值更像是状态栏/工具条抖动，不当成键盘

export function watchKeyboard() {
  if (kbListening || typeof window === "undefined") return;
  kbListening = true;
  const probe = () => {
    const h = window.innerHeight;
    const w = window.innerWidth;
    if (w !== kbMaxW) {
      // 转屏 / 分屏：重新认基线，别把布局变化读成键盘
      kbMaxW = w;
      kbMaxH = h;
      keyboardOpen.value = false;
      keyboardHeight.value = 0;
      return;
    }
    if (h > kbMaxH) kbMaxH = h;
    const gap = kbMaxH - h;
    keyboardOpen.value = gap > KB_MIN_GAP;
    keyboardHeight.value = keyboardOpen.value ? gap : 0;
  };
  window.addEventListener("resize", probe);
  const vv = window.visualViewport;
  if (vv) {
    vv.addEventListener("resize", probe);
    vv.addEventListener("scroll", probe);
  }
  probe();
}
