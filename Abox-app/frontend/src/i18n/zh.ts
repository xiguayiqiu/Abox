import common from "./locales/zh/common";
import status from "./locales/zh/status";
import install from "./locales/zh/install";
import update from "./locales/zh/update";
import containers from "./locales/zh/containers";
import settings from "./locales/zh/settings";
import guide from "./locales/zh/guide";
import welcome from "./locales/zh/welcome";
import cloud from "./locales/zh/cloud";
import labels from "./locales/zh/labels";

// 中文文案。命名空间按界面模块切分，键名带前缀（如 install.bin_landing），
// 与 en.ts 必须一一对应；缺键时运行时会回落到英文。
export default {
  ...common,
  ...status,
  ...install,
  ...update,
  ...containers,
  ...settings,
  ...guide,
  ...welcome,
  ...cloud,
  ...labels,
} as Record<string, string>;
