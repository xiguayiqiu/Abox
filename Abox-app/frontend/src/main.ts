import { createApp } from 'vue'
import App from './App.vue'
import { toast } from './store'
import { t } from './i18n'

// 强制策略：App 里不允许出现任何 Android 原生消息，一律走 store 的 M3 消息气泡。
//
// 三个层面都堵上了：
//   1. Java 侧 WailsBridge 的 showToast / showMessageDialog / postNotification 已改成
//      不弹任何东西（对话框仍按「未选择」回调，Promise 不会悬着）；
//   2. 这里接管 WebView 的 alert/confirm/prompt —— 它们由系统绘制，长得就是原生对话框；
//   3. 全局异常兜底（见下）把绑定失败等原始文本收进气泡，不冒系统弹窗。
// 唯一不归我们管的是 Root 管理器的授权框，那是系统级 UI。
window.alert = (message?: unknown) => {
  toast(String(message ?? t("common.fallback_error")), "error");
};
window.confirm = (message?: string) => {
  toast(t("common.no_system_confirm", { msg: message ?? "" }), "error");
  return false;
};
window.prompt = (message?: string) => {
  toast(t("common.no_system_prompt", { msg: message ?? "" }), "error");
  return null;
};

// 全局兜底：未捕获异常 / Promise 拒绝（如绑定调用失败）只写 console。
// App 里既没有系统弹窗，也没有浮动气泡——需要用户看到的失败一律由各视图
// 用 useMsg() + InlineError 就地渲染。
function friendly(msg: string): string {
  if (!msg || /binding call failed|bound method|panic:|unsupported protocol|net::/i.test(msg)) {
    return t("common.binding_failed");
  }
  return msg;
}

window.addEventListener('unhandledrejection', (e) => {
  const m = (e as PromiseRejectionEvent).reason?.message || String((e as PromiseRejectionEvent).reason || '');
  toast(friendly(m), 'error');
  e.preventDefault();
});
window.addEventListener('error', (e) => {
  // 资源加载失败（img/script）没有 message 可读，不记成错误
  if (!e.message) return;
  toast(friendly(e.message), 'error');
});

createApp(App).mount('#app')
