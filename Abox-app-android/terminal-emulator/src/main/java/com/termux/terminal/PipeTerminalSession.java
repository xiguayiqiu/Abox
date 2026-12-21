package com.termux.terminal;

import android.os.Handler;
import android.os.Looper;

import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.Map;

/**
 * PTY-free {@link TerminalSession}: spawns an external command (typically
 * {@code su -c "abox -n <alias> shell <n>"}) and pipes its combined stdout into the very same
 * emulator pipeline, feeding stdin back from user input. The interactive PTY lives on the other
 * side of that command, allocated inside the container, so no local pty helper is needed.
 *
 * <p>Never touches {@link JNI}, so no native library is required. Window size changes only resize
 * the emulator; callers that can't reach the pty through the child process should inject e.g. an
 * {@code stty} line through {@link #write(byte[], int, int)} themselves (see {@link SizeListener}).
 */
public class PipeTerminalSession extends TerminalSession {

    /** Notified on the main thread when the emulated screen size changes. */
    public interface SizeListener {
        void onTerminalSizeChanged(int columns, int rows);
    }

    private static final int MSG_NEW_INPUT = 1; // matches TerminalSession's private constant

    private final String[] mCommand;
    private final Map<String, String> mEnvironment;
    private final Integer mPipeTranscriptRows;
    private final Listener mListener;
    private final SizeListener mSizeListener;
    private final Handler mMainLooperHandler = new Handler(Looper.getMainLooper());

    /** 用户自定义的默认前景色（ARGB int）；0 = 用主题默认（白）。 */
    private int mCustomForeground;

    /** 用户选择的预设配色（发行版终端色板）；null = 用内置默认色板。 */
    private java.util.Properties mCustomScheme;

    private volatile Process mProcess;
    private volatile boolean mExitDelivered;

    /** 设置自定义默认前景色。必须在 [initializeEmulator] 之前调用才生效（初始化时写入色板）。 */
    public void setCustomForeground(int argb) {
        this.mCustomForeground = argb;
    }

    /**
     * 设置整组预设配色（foreground/background/cursor/color0..color15，值形如 "#RRGGBB"）。
     * 必须在 [initializeEmulator] 之前调用：初始化时先写进全局默认色板，新建的模拟器
     * 会把整组颜色抄进当前色板，OSC 104 重置颜色时同样回到预设值，不会中途变回内置色。
     */
    public void setCustomScheme(java.util.Properties scheme) {
        this.mCustomScheme = scheme;
    }

    public interface Listener {
        /** Main thread. Called once when the spawned process exits; exitCode may be negative. */
        void onPipeProcessExited(int exitCode);
    }

    public PipeTerminalSession(String[] command, Map<String, String> environment, Integer transcriptRows,
                               TerminalSessionClient client, Listener listener, SizeListener sizeListener) {
        // shellPath/args/env are unused: initializeEmulator below is fully overridden.
        super("/system/bin/sh", null, new String[0], null, transcriptRows, client);
        this.mCommand = command;
        this.mEnvironment = environment;
        this.mPipeTranscriptRows = transcriptRows;
        this.mListener = listener;
        this.mSizeListener = sizeListener;
    }

    @Override
    public void initializeEmulator(int columns, int rows, int cellWidthPixels, int cellHeightPixels) {
        // 预设配色先落到全局默认色板：TerminalEmulator 构造时会 new 一个 TerminalColors，
        // 而它的构造器会从 COLOR_SCHEME.mDefaultColors 抄一份到 mCurrentColors——
        // 所以这里必须在 new 模拟器之前写好，整组 16+3 个槽位才会一次生效。
        if (mCustomScheme != null) {
            TerminalColors.COLOR_SCHEME.updateWith(mCustomScheme);
        }
        mEmulator = new TerminalEmulator(this, columns, rows, cellWidthPixels, cellHeightPixels, mPipeTranscriptRows, mClient);
        // 用户自定义前景色落在「默认前景」这个色板槽位：OSC 104 重置颜色时也会回到它，
        // 不会在清屏后悄悄变回白色。预设色板里的前景色会被这个自定义值盖掉——
        // 只有当未选预设时 TerminalActivity 才喂自定义前景色，所以两者不会冲突。
        if (mCustomForeground != 0) {
            mEmulator.mColors.mCurrentColors[TextStyle.COLOR_INDEX_FOREGROUND] = mCustomForeground;
        }

        ProcessBuilder pb = new ProcessBuilder(mCommand);
        pb.redirectErrorStream(true);
        if (mEnvironment != null) {
            pb.environment().clear();
            pb.environment().putAll(mEnvironment);
        }
        try {
            mProcess = pb.start();
        } catch (IOException e) {
            byte[] msg = ("\r\n[Abox] 无法启动进程: " + e.getMessage() + "\r\n")
                    .getBytes(StandardCharsets.UTF_8);
            mEmulator.append(msg, msg.length);
            notifyScreenUpdate();
            mShellPid = -1;
            return;
        }
        mShellPid = 1; // running sentinel; the real pid is unreachable on source-8

        startReader();
        startWriter();
        startWaiter();
    }

    private void startReader() {
        final Process p = mProcess;
        new Thread("PipeSessionReader") {
            @Override
            public void run() {
                final byte[] buffer = new byte[4096];
                try (InputStream in = p.getInputStream()) {
                    while (true) {
                        int read = in.read(buffer);
                        if (read == -1) return;
                        if (!mProcessToTerminalIOQueue.write(buffer, 0, read)) return;
                        mMainThreadHandler.sendEmptyMessage(MSG_NEW_INPUT);
                    }
                } catch (Exception e) {
                    // Ignored: closing during shutdown.
                }
            }
        }.start();
    }

    private void startWriter() {
        final Process p = mProcess;
        new Thread("PipeSessionWriter") {
            @Override
            public void run() {
                final byte[] buffer = new byte[4096];
                try (OutputStream out = p.getOutputStream()) {
                    while (true) {
                        int bytesToWrite = mTerminalToProcessIOQueue.read(buffer, true);
                        if (bytesToWrite == -1) return;
                        out.write(buffer, 0, bytesToWrite);
                        out.flush();
                    }
                } catch (IOException e) {
                    // Ignored: process gone.
                }
            }
        }.start();
    }

    private void startWaiter() {
        final Process p = mProcess;
        new Thread("PipeSessionWaiter") {
            @Override
            public void run() {
                int exitCode;
                try {
                    exitCode = p.waitFor();
                } catch (InterruptedException e) {
                    return;
                }
                mMainLooperHandler.post(() -> deliverExit(exitCode));
            }
        }.start();
    }

    /** Mirrors the stock exit banner, then tears down without touching JNI. */
    private void deliverExit(int exitCode) {
        if (mExitDelivered) return;
        mExitDelivered = true;

        if (mEmulator != null) {
            String exitDescription = "\r\n[Process completed";
            if (exitCode > 0) {
                exitDescription += " (code " + exitCode + ")";
            } else if (exitCode < 0) {
                exitDescription += " (signal " + (-exitCode) + ")";
            }
            exitDescription += "]";
            byte[] bytesToWrite = exitDescription.getBytes(StandardCharsets.UTF_8);
            mEmulator.append(bytesToWrite, bytesToWrite.length);
            notifyScreenUpdate();
        }

        synchronized (this) {
            mShellPid = -1;
            mShellExitStatus = exitCode;
        }
        mTerminalToProcessIOQueue.close();
        mProcessToTerminalIOQueue.close();

        if (mClient != null) mClient.onSessionFinished(this);
        if (mListener != null) mListener.onPipeProcessExited(exitCode);
    }

    @Override
    public void updateSize(int columns, int rows, int cellWidthPixels, int cellHeightPixels) {
        if (mEmulator == null) {
            initializeEmulator(columns, rows, cellWidthPixels, cellHeightPixels);
        } else {
            mEmulator.resize(columns, rows, cellWidthPixels, cellHeightPixels);
            if (mSizeListener != null) mSizeListener.onTerminalSizeChanged(columns, rows);
        }
    }

    @Override
    public void finishIfRunning() {
        Process p = mProcess;
        if (p != null && mShellPid != -1) {
            p.destroy();
        }
    }

    @Override
    public String getCwd() {
        return null; // No /proc-based cwd for a foreign process tree.
    }
}
