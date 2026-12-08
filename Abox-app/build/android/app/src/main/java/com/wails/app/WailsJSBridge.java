package com.wails.app;

import android.app.Activity;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.os.Build;
import android.util.Log;
import android.view.ActionMode;
import android.view.Menu;
import android.view.MenuItem;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import android.webkit.JavascriptInterface;
import android.webkit.WebView;
import com.wails.app.BuildConfig;

/**
 * WailsJSBridge provides the JavaScript interface that allows the web frontend
 * to communicate with the Go backend. This is exposed to JavaScript as the
 * `window.wails` object.
 *
 * Similar to iOS's WKScriptMessageHandler but using Android's addJavascriptInterface.
 */
public class WailsJSBridge {
    private static final String TAG = "WailsJSBridge";
    private static final boolean DEBUG = BuildConfig.DEBUG;
    // Pooled threads avoid unbounded thread creation under high call volume.
    private static final ExecutorService executor = Executors.newCachedThreadPool();

    private final WailsBridge bridge;
    private final WebView webView;

    public WailsJSBridge(WailsBridge bridge, WebView webView) {
        this.bridge = bridge;
        this.webView = webView;
    }

    // ---------------------------------------------------------------------
    // 终端长按选择的原生工具栏（方案 1）
    //
    // WebView 里的文字是 xterm 的透明 DOM 文本层，长按能选中，但系统的
    // ActionMode 不一定被触发（取决于内核版本与页面手势处理）。这里由前端在
    // selectionchange 时把选中文本递过来，我们自己起一个浮动 ActionMode，
    // 给出「复制 / 取消」——外观就是 Android 原生的浮动工具栏。
    //
    // 只在 UI 线程操作；重复调用只更新文本，不重建工具栏（否则每改一次选区
    // 都会闪一下）。复制完让前端清掉 DOM 选区，避免高亮残留。
    // ---------------------------------------------------------------------

    private ActionMode selActionMode;
    private String selText = "";

    @JavascriptInterface
    public void showSelectionToolbar(final String text) {
        webView.post(() -> {
            if (text == null || text.isEmpty()) {
                hideSelectionToolbar();
                return;
            }
            selText = text;
            if (selActionMode != null) return; // 已经在显示，只更新文本
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return; // 浮动工具栏要 API 23+
            Activity activity = activity();
            if (activity == null) return;
            selActionMode = activity.startActionMode(new ActionMode.Callback() {
                @Override
                public boolean onCreateActionMode(ActionMode mode, Menu menu) {
                    menu.add("复制").setShowAsAction(MenuItem.SHOW_AS_ACTION_IF_ROOM);
                    menu.add("取消").setShowAsAction(MenuItem.SHOW_AS_ACTION_IF_ROOM);
                    return true;
                }

                @Override
                public boolean onPrepareActionMode(ActionMode mode, Menu menu) {
                    return false;
                }

                @Override
                public boolean onActionItemClicked(ActionMode mode, MenuItem item) {
                    if ("复制".contentEquals(item.getTitle())) copySelection();
                    mode.finish();
                    return true;
                }

                @Override
                public void onDestroyActionMode(ActionMode mode) {
                    selActionMode = null;
                    selText = "";
                }
            }, ActionMode.TYPE_FLOATING);
        });
    }

    @JavascriptInterface
    public void hideSelectionToolbar() {
        webView.post(() -> {
            if (selActionMode != null) {
                selActionMode.finish();
                selActionMode = null;
            }
            selText = "";
        });
    }

    private void copySelection() {
        Activity activity = activity();
        if (activity == null || selText.isEmpty()) return;
        ClipboardManager cm = (ClipboardManager) activity.getSystemService(Context.CLIPBOARD_SERVICE);
        if (cm != null) cm.setPrimaryClip(ClipData.newPlainText("Abox", selText));
        // 让前端把高亮收掉（前端没挂这个钩子就什么都不做）
        webView.evaluateJavascript(
                "window.__aboxClearSelection && window.__aboxClearSelection();", null);
    }

    private Activity activity() {
        Context ctx = webView.getContext();
        return ctx instanceof Activity ? (Activity) ctx : null;
    }

    /**
     * Send a message to Go and return the response synchronously.
     * Called from JavaScript: wails.invoke(message)
     *
     * @param message The message to send (JSON string)
     * @return The response from Go (JSON string)
     */
    @JavascriptInterface
    public String invoke(String message) {
        if (DEBUG) Log.d(TAG, "Invoke called: " + message);
        return bridge.handleMessage(message);
    }

    /**
     * Send a message to Go asynchronously.
     * The response will be sent back via a callback.
     * Called from JavaScript: wails.invokeAsync(callbackId, message)
     *
     * @param callbackId The callback ID to use for the response
     * @param message The message to send (JSON string)
     */
    @JavascriptInterface
    public void invokeAsync(final String callbackId, final String payload) {
        if (DEBUG) Log.d(TAG, "InvokeAsync called: " + payload);

        // Handle off the JS thread so we don't block the WebView.
        executor.execute(() -> {
            try {
                String response = bridge.handleRuntimeCall(payload);
                sendCallback(callbackId, response, null);
            } catch (Exception e) {
                Log.e(TAG, "Error in async invoke", e);
                sendCallback(callbackId, null, e.getMessage());
            }
        });
    }

    /**
     * Log a message from JavaScript to Android's logcat
     * Called from JavaScript: wails.log(level, message)
     *
     * @param level The log level (debug, info, warn, error)
     * @param message The message to log
     */
    @JavascriptInterface
    public void log(String level, String message) {
        switch (level.toLowerCase()) {
            case "debug":
                Log.d(TAG + "/JS", message);
                break;
            case "info":
                Log.i(TAG + "/JS", message);
                break;
            case "warn":
                Log.w(TAG + "/JS", message);
                break;
            case "error":
                Log.e(TAG + "/JS", message);
                break;
            default:
                Log.v(TAG + "/JS", message);
                break;
        }
    }

    /**
     * Get the platform name
     * Called from JavaScript: wails.platform()
     *
     * @return "android"
     */
    @JavascriptInterface
    public String platform() {
        return "android";
    }

    /**
     * Check if we're running in debug mode
     * Called from JavaScript: wails.isDebug()
     *
     * @return true if debug build, false otherwise
     */
    @JavascriptInterface
    public boolean isDebug() {
        return BuildConfig.DEBUG;
    }

    /**
     * Send a callback response to JavaScript
     */
    private void sendCallback(String callbackId, String result, String error) {
        final String js;
        if (error != null) {
            js = String.format(
                    "window._wailsAndroidCallback && window._wailsAndroidCallback('%s', null, '%s');",
                    escapeJsString(callbackId),
                    escapeJsString(error)
            );
        } else {
            js = String.format(
                    "window._wailsAndroidCallback && window._wailsAndroidCallback('%s', '%s', null);",
                    escapeJsString(callbackId),
                    escapeJsString(result != null ? result : "")
            );
        }

        webView.post(() -> webView.evaluateJavascript(js, null));
    }

    private String escapeJsString(String str) {
        if (str == null) return "";
        return str.replace("\\", "\\\\")
                .replace("'", "\\'")
                .replace("\n", "\\n")
                .replace("\r", "\\r")
                // JS line terminators (U+2028/U+2029) must be escaped too; built via
                // (char) casts so the Java lexer does not reinterpret them as newlines.
                .replace(String.valueOf((char) 0x2028), "\\u2028")
                .replace(String.valueOf((char) 0x2029), "\\u2029");
    }
}
