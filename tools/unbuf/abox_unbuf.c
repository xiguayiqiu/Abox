/*
 * abox-unbuf: make interactive prompts visible without breaking progress bars.
 *
 * Two goals that pull stdio buffering in opposite directions:
 *
 *  1. Programs like TigerVNC vncpasswd (musl/Alpine) do
 *         fputs("Password: ", stdout);   // no newline, no fflush
 *         tcsetattr(... turn off ECHO ...);
 *         fgets(buf, ..., stdin);
 *     glibc implicitly flushes line-buffered stdout before reading from
 *     line-buffered stdin; musl does not, so the prompt stays stuck in stdio
 *     and the App terminal shows "no password interaction".
 *
 *  2. Package managers (apk / apt / dnf / xbps) repaint a progress bar with
 *     "\r" or "\e7 ... \e8\e[0K" written across several fputs/putc calls.
 *     Forcing stdout _IONBF splits one refresh into many tiny write()s, so
 *     the App terminal renders a half-drawn or erased bar between frames and
 *     the progress bar flickers on every distro.
 *
 * Solution: keep stdout line-buffered (_IOLBF) so a whole progress-bar refresh
 * coalesces in one write(), and flush stdout right before blocking reads on
 * stdin and before tcsetattr (turning off ECHO) — i.e. supply the implicit
 * flush that glibc already does, which is exactly when a prompt must appear.
 *
 * Built with -nostdlib -shared -fPIC: only stdout / fflush / setvbuf / dlsym
 * are external, resolved at load time against the guest's libc (musl/glibc).
 */
extern void *stdout;
extern int fflush(void *stream);
extern int setvbuf(void *stream, char *buf, int type, unsigned long size);
extern void *dlsym(void *handle, const char *symbol);

#define _IOLBF 1
#define RTLD_NEXT ((void *) -1)

typedef long ssize_t;
typedef ssize_t (*read_fn)(int, void *, unsigned long);
typedef int (*tcsetattr_fn)(int, int, const void *);

__attribute__((constructor))
static void abox_stdout_linebuffered(void) {
    setvbuf(stdout, 0, _IOLBF, 0);
}

ssize_t read(int fd, void *buf, unsigned long count) {
    if (fd == 0) {
        fflush(stdout);
    }
    static read_fn real_read;
    if (!real_read) {
        real_read = (read_fn)dlsym(RTLD_NEXT, "read");
    }
    return real_read ? real_read(fd, buf, count) : -1;
}

int tcsetattr(int fd, int optional_actions, const void *termios_p) {
    fflush(stdout);
    static tcsetattr_fn real_tcsetattr;
    if (!real_tcsetattr) {
        real_tcsetattr = (tcsetattr_fn)dlsym(RTLD_NEXT, "tcsetattr");
    }
    return real_tcsetattr ? real_tcsetattr(fd, optional_actions, termios_p) : -1;
}
