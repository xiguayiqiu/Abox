import { computed, ref } from "vue";
import zh from "./zh";
import en from "./en";

/** 语言偏好：system = 跟随系统/浏览器，zh / en = 显式指定。落盘在 Go 侧 Settings.Language。 */
export type Lang = "system" | "zh" | "en";

const pref = ref<Lang>("system");

// 只有 zh* 走中文，其它语言一律英文（本项目目前只翻这两种）。
function systemLang(): "zh" | "en" {
  return (navigator.language || "").toLowerCase().startsWith("zh") ? "zh" : "en";
}

export const active = computed<"zh" | "en">(() =>
  pref.value === "system" ? systemLang() : pref.value,
);

export function setLanguage(l: Lang) {
  pref.value = l;
}

export function language(): Lang {
  return pref.value;
}

/**
 * 取文案。约定：
 * - `{name}` 占位，用 t("k", { name: v }) 填；
 * - 需要单复数的英文值写成 "one form|other form"，由 t("k", { count: n }) 选择；
 *   中文没有形态变化，直接写一条、不带竖线；
 * - 中文缺键时回落到英文，两边都没有就原样返回键名，漏翻一眼能看出来。
 */
export function t(key: string, args: Record<string, unknown> = {}): string {
  const zhFirst = active.value === "zh";
  let s = (zhFirst ? zh[key] : en[key]) ?? en[key] ?? key;
  if (s.indexOf("|") >= 0) {
    const [one, other] = s.split("|");
    s = zhFirst ? other ?? one : Number(args.count ?? 0) === 1 ? one : other ?? one;
  }
  return s.replace(/\{(\w+)\}/g, (_, k: string) => String(args[k] ?? ""));
}
