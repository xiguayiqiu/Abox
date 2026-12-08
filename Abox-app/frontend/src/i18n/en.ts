import common from "./locales/en/common";
import status from "./locales/en/status";
import install from "./locales/en/install";
import update from "./locales/en/update";
import containers from "./locales/en/containers";
import settings from "./locales/en/settings";
import guide from "./locales/en/guide";
import welcome from "./locales/en/welcome";
import cloud from "./locales/en/cloud";
import labels from "./locales/en/labels";

// 英文文案。命名空间与键名和 zh.ts 一一对应；
// 缺英文键时界面会直接显示键名，方便发现漏翻。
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
