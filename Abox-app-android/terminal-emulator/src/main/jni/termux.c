/**
 * App 本地 shell 的伪终端（PTY）helper，对应 com.termux.terminal.JNI 的四个 native 方法。
 *
 * 为什么需要它：App 的终端会话（PipeTerminalSession）走裸管道，容器里的 PTY 由 abox
 * 分配；而「Android 本地 shell」不经过容器，直接把 su / /system/bin/sh 接到裸管道上，
 * 它们发现 stdin/stdout 不是 tty 就进入非交互模式——不打印 PS1、不回显、不做 \r\n
 * 转换，表现就是「没有提示符 / 无法输入」。这里在 App 进程内直接开一对 PTY，
 * slave 交给 shell、master 作为文件描述符返回给 Java 读写，交互行为就都回来了。
 *
 * 这是纯 App 侧能力，不依赖 abox 二进制，也不依赖 /dev/ptmx 的 root 权限：
 * Android 上 /dev/ptmx 与 /dev/pts/N 对普通 app 可读可写（这正是 Termux 的工作方式）。
 */
#include <jni.h>
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <termios.h>
#include <unistd.h>

#include <android/log.h>

#define LOG_TAG "abox-termux-jni"

static void throw_io_exception(JNIEnv *env, const char *msg) {
    jclass cls = (*env)->FindClass(env, "java/io/IOException");
    if (cls != NULL) (*env)->ThrowNew(env, cls, msg);
}

/** 把 Java String[] 转成 Newline/NUL 无关的 char**，供 execvp 使用。 */
static char **to_char_array(JNIEnv *env, jobjectArray arr, int *out_len) {
    jsize n = arr == NULL ? 0 : (*env)->GetArrayLength(env, arr);
    char **out = (char **)calloc((size_t)n + 1, sizeof(char *));
    if (out == NULL) return NULL;
    for (jsize i = 0; i < n; ++i) {
        jstring s = (jstring)(*env)->GetObjectArrayElement(env, arr, i);
        const char *cs = s == NULL ? NULL : (*env)->GetStringUTFChars(env, s, NULL);
        if (cs != NULL) {
            out[i] = strdup(cs);
            (*env)->ReleaseStringUTFChars(env, s, cs);
        }
        if (s != NULL) (*env)->DeleteLocalRef(env, s);
    }
    *out_len = (int)n;
    return out;
}

static void free_char_array(char **arr) {
    if (arr == NULL) return;
    for (int i = 0; arr[i] != NULL; ++i) free(arr[i]);
    free(arr);
}

JNIEXPORT jint JNICALL
Java_com_termux_terminal_JNI_createSubprocess(
        JNIEnv *env, jclass clazz,
        jstring cmd, jstring cwd, jobjectArray args, jobjectArray envVars,
        jintArray processId, jint rows, jint columns, jint cellWidth, jint cellHeight) {
    (void)clazz;
    const char *cmd_c = (*env)->GetStringUTFChars(env, cmd, NULL);
    const char *cwd_c = cwd == NULL ? NULL : (*env)->GetStringUTFChars(env, cwd, NULL);
    if (cmd_c == NULL) {
        if (cwd_c != NULL) (*env)->ReleaseStringUTFChars(env, cwd, cwd_c);
        throw_io_exception(env, "无法读取命令路径");
        return -1;
    }

    int argc = 0, envc = 0;
    char **argv = to_char_array(env, args, &argc);
    char **envp = to_char_array(env, envVars, &envc);
    if (argv == NULL || envp == NULL) {
        (*env)->ReleaseStringUTFChars(env, cmd, cmd_c);
        if (cwd_c != NULL) (*env)->ReleaseStringUTFChars(env, cwd, cwd_c);
        free_char_array(argv);
        free_char_array(envp);
        throw_io_exception(env, "内存不足");
        return -1;
    }

    // execvp 的 argv[0] 惯例上是命令名，Java 侧 args 不含它。
    char **exec_argv = (char **)calloc((size_t)argc + 2, sizeof(char *));
    if (exec_argv == NULL) {
        (*env)->ReleaseStringUTFChars(env, cmd, cmd_c);
        if (cwd_c != NULL) (*env)->ReleaseStringUTFChars(env, cwd, cwd_c);
        free_char_array(argv);
        free_char_array(envp);
        throw_io_exception(env, "内存不足");
        return -1;
    }
    exec_argv[0] = strdup(cmd_c);
    for (int i = 0; i < argc; ++i) exec_argv[i + 1] = argv[i];
    exec_argv[argc + 1] = NULL;

    int master = open("/dev/ptmx", O_RDWR | O_NOCTTY | O_CLOEXEC);
    if (master < 0) {
        char msg[256];
        snprintf(msg, sizeof(msg), "打开 /dev/ptmx 失败: %s", strerror(errno));
        throw_io_exception(env, msg);
        goto fail;
    }

    // 部分内核要求先解锁 slave，否则打开 /dev/pts/N 会 EIO。
    int unlock = 0;
    ioctl(master, TIOCSPTLCK, &unlock);

    int ptn = 0;
    if (ioctl(master, TIOCGPTN, &ptn) < 0) {
        char msg[256];
        snprintf(msg, sizeof(msg), "TIOCGPTN 失败: %s", strerror(errno));
        throw_io_exception(env, msg);
        goto fail;
    }

    char slave_path[64];
    snprintf(slave_path, sizeof(slave_path), "/dev/pts/%d", ptn);
    int slave = open(slave_path, O_RDWR | O_NOCTTY);
    if (slave < 0) {
        char msg[256];
        snprintf(msg, sizeof(msg), "打开 %s 失败: %s", slave_path, strerror(errno));
        throw_io_exception(env, msg);
        goto fail;
    }

    // 设置初始窗口大小；Java 侧随后可通过 setPtyWindowSize 跟随屏幕变化。
    struct winsize ws;
    memset(&ws, 0, sizeof(ws));
    ws.ws_row = (unsigned short)(rows > 0 ? rows : 24);
    ws.ws_col = (unsigned short)(columns > 0 ? columns : 80);
    ws.ws_xpixel = (unsigned short)(cellWidth > 0 ? cellWidth * ws.ws_col : 0);
    ws.ws_ypixel = (unsigned short)(cellHeight > 0 ? cellHeight * ws.ws_row : 0);
    ioctl(slave, TIOCSWINSZ, &ws);

    pid_t pid = fork();
    if (pid < 0) {
        char msg[256];
        snprintf(msg, sizeof(msg), "fork 失败: %s", strerror(errno));
        close(slave);
        throw_io_exception(env, msg);
        goto fail;
    }
    if (pid == 0) {
        // 子进程：接管 slave 作为控制终端，再 exec 目标命令。
        close(master);
        if (setsid() < 0) _exit(1);
        ioctl(slave, TIOCSCTTY, 0);
        dup2(slave, STDIN_FILENO);
        dup2(slave, STDOUT_FILENO);
        dup2(slave, STDERR_FILENO);
        if (slave > STDERR_FILENO) close(slave);

        if (cwd_c != NULL && cwd_c[0] != '\0') {
            if (chdir(cwd_c) != 0) {
                fprintf(stderr, "abox-termux: chdir %s 失败: %s\r\n", cwd_c, strerror(errno));
            }
        }
        // 清除子进程继承的信号掩码，避免父进程状态影响 shell。
        sigset_t empty;
        sigemptyset(&empty);
        sigprocmask(SIG_SETMASK, &empty, NULL);

        execvpe(cmd_c, exec_argv, envp);
        fprintf(stderr, "abox-termux: 执行 %s 失败: %s\r\n", cmd_c, strerror(errno));
        _exit(127);
    }

    // 父进程：关掉 slave，否则子进程退出时 master 永远读不到 EOF/EIO。
    close(slave);
    jint p = (jint)pid;
    (*env)->SetIntArrayRegion(env, processId, 0, 1, &p);

    free(exec_argv[0]);
    free(exec_argv);
    free_char_array(argv);
    free_char_array(envp);
    (*env)->ReleaseStringUTFChars(env, cmd, cmd_c);
    if (cwd_c != NULL) (*env)->ReleaseStringUTFChars(env, cwd, cwd_c);
    return (jint)master;

fail:
    if (master >= 0) close(master);
    free(exec_argv[0]);
    free(exec_argv);
    free_char_array(argv);
    free_char_array(envp);
    (*env)->ReleaseStringUTFChars(env, cmd, cmd_c);
    if (cwd_c != NULL) (*env)->ReleaseStringUTFChars(env, cwd, cwd_c);
    return -1;
}

JNIEXPORT void JNICALL
Java_com_termux_terminal_JNI_setPtyWindowSize(
        JNIEnv *env, jclass clazz, jint fd, jint rows, jint cols,
        jint cellWidth, jint cellHeight) {
    (void)env;
    (void)clazz;
    struct winsize ws;
    memset(&ws, 0, sizeof(ws));
    ws.ws_row = (unsigned short)(rows > 0 ? rows : 24);
    ws.ws_col = (unsigned short)(cols > 0 ? cols : 80);
    ws.ws_xpixel = (unsigned short)(cellWidth > 0 ? cellWidth * ws.ws_col : 0);
    ws.ws_ypixel = (unsigned short)(cellHeight > 0 ? cellHeight * ws.ws_row : 0);
    ioctl(fd, TIOCSWINSZ, &ws);
}

JNIEXPORT jint JNICALL
Java_com_termux_terminal_JNI_waitFor(JNIEnv *env, jclass clazz, jint processId) {
    (void)env;
    (void)clazz;
    int status = 0;
    while (waitpid((pid_t)processId, &status, 0) < 0) {
        if (errno == EINTR) continue;
        return -1;
    }
    if (WIFEXITED(status)) return WEXITSTATUS(status);
    if (WIFSIGNALED(status)) return -WTERMSIG(status);
    return 0;
}

JNIEXPORT void JNICALL
Java_com_termux_terminal_JNI_close(JNIEnv *env, jclass clazz, jint fileDescriptor) {
    (void)env;
    (void)clazz;
    if (fileDescriptor >= 0) close(fileDescriptor);
}
