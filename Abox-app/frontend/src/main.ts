import { createApp } from 'vue'
import App from './App.vue'
import { toast } from './store'

// 全局兜底：任何未捕获的异常/Promise 拒绝（如绑定调用失败）都转成友好的 App 内消息，
// 绝不把底层原始文本（"Binding call failed: … panic …"）暴露成系统风格弹窗。
function friendly(msg: string): string {
  if (!msg || /binding call failed|bound method|panic:|unsupported protocol|net::/i.test(msg)) {
    return "操作失败，请重试或检查 Root 授权";
  }
  return msg;
}

window.addEventListener('unhandledrejection', (e) => {
  const m = (e as PromiseRejectionEvent).reason?.message || String((e as PromiseRejectionEvent).reason || '');
  toast(friendly(m), 'error');
  e.preventDefault();
});
window.addEventListener('error', (e) => {
  toast(friendly(e.message), 'error');
});

createApp(App).mount('#app')
