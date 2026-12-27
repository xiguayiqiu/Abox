/*
 * libabox-audio.so —— 把容器内的 ALSA 播放流转发给 App 的 AudioTrack 桥。
 *
 * 背景：Android 上声音必须经 audioserver(AudioTrack) 才能由 HAL 路由到扬声器、
 * 受媒体音量与耳机/蓝牙切换控制；容器直接写 /dev/snd 的 ALSA PCM 节点不会真正出声，
 * 还会和 audioserver 抢设备。
 *
 * 做法：LD_PRELOAD 拦截 libasound 的少量符号，把播放 PCM 打开到 alsa-lib 内置的
 * "null" 插件（不依赖 /dev/snd、不需要 /etc/asound.conf），强制 RW_INTERLEAVED
 * 访问，握手时读出协商后的采样率/声道/格式，在 snd_pcm_writei 时把样本转成
 * S16_LE 通过 TCP(127.0.0.1:47130，可由 ABOX_AUDIO_ADDR 覆盖)送给 App。
 * 其余所有 snd_pcm_* 全部透传给真实的 null 句柄，alsa-lib 状态机保持正常。
 *
 * 容器与 Android 宿主在默认 NetShared 模式下共享网络命名空间，127.0.0.1 即宿主；
 * App 没起或地址不可达时连接失败只静默跳过转发，绝不阻断播放器本身。
 *
 * 用 -nostdlib -shared -fPIC 编译，外部符号由 musl/glibc 在加载时解析。
 */
#define _GNU_SOURCE
#include <stdint.h>
#include <stddef.h>

typedef void snd_pcm_t;
typedef void snd_pcm_hw_params_t;
typedef long snd_pcm_sframes_t;
typedef unsigned long snd_pcm_uframes_t;

#define RTLD_NEXT ((void *)-1)
#define RTLD_DEFAULT ((void *)0)
#define SND_PCM_STREAM_PLAYBACK 0
#define SND_PCM_ACCESS_RW_INTERLEAVED 3
#define ABOX_AUDIO_DEFAULT "127.0.0.1:47130"

extern void *dlsym(void *, const char *);
extern void *memcpy(void *, const void *, size_t);
extern int socket(int, int, int);
extern int connect(int, void *, size_t);
extern long write(int, const void *, size_t);
extern int close(int);
extern char *getenv(const char *);
extern void *malloc(size_t);
extern void free(void *);
extern int open(const char *, int, ...);
extern long read(int, void *, unsigned long);
extern int geteuid(void);

struct timespec {
    long tv_sec;
    long tv_nsec;
};

extern int clock_gettime(int, struct timespec *);
extern int nanosleep(const struct timespec *, struct timespec *);

#define CLOCK_MONOTONIC 1

/* AF_INET=2, SOCK_STREAM=1 (Linux ABI) */
struct sockaddr_in {
    unsigned short sin_family;
    unsigned short sin_port;
    unsigned int sin_addr;
    unsigned char sin_zero[8];
};

#define AF_INET 2
#define SOCK_STREAM 1

typedef int (*fn_pcm_open)(snd_pcm_t **, const char *, int, int);
typedef int (*fn_pcm_close)(snd_pcm_t *);
typedef int (*fn_hw_params)(snd_pcm_t *, snd_pcm_hw_params_t *);
typedef int (*fn_set_access)(snd_pcm_t *, snd_pcm_hw_params_t *, int);
typedef int (*fn_set_params)(snd_pcm_t *, int, int, unsigned int, unsigned int, int, unsigned int);
typedef int (*fn_get_rate)(const snd_pcm_hw_params_t *, unsigned int *, int *);
typedef int (*fn_get_channels)(const snd_pcm_hw_params_t *, unsigned int *);
typedef int (*fn_get_format)(const snd_pcm_hw_params_t *, int *);
typedef snd_pcm_sframes_t (*fn_writei)(snd_pcm_t *, const void *, snd_pcm_uframes_t);

#ifdef ABOX_ASOUND_WRAP
extern void *dlopen(const char *, int);
static void *abox_real_asound;
static void *real_asound_sym(const char *name) {
    if (!abox_real_asound) {
        abox_real_asound = dlopen("libasound-r.so", 2 /* RTLD_NOW */);
    }
    void *sym = abox_real_asound ? dlsym(abox_real_asound, name) : 0;
    return sym;
}
#define RESOLVE(var, type, name) do { \
    if (!var) var = (type)real_asound_sym(name); \
} while (0)
#else
#define RESOLVE(var, type, name) do { \
    if (!var) var = (type)dlsym(RTLD_NEXT, name); \
} while (0)
#endif

/* 25 字节握手头："ABXA" + rate(u32) + channels(u16) + bits(u16) + flags(u16) */
#define HEADER_LEN 12

typedef struct {
    snd_pcm_t *pcm;
    int fd;              /* socket，-1 表示未连接或连接失败 */
    int failed;          /* 连接失败过就不再重试（每次新播放会重新建 handle） */
    unsigned int rate;
    unsigned int channels;
    int format;
    int params_ready;
    unsigned int out_channels;
    int in_use;
    /* 实时节拍：让 null 插件的写入按采样率推进，避免整段 PCM 瞬间灌满 TCP */
    unsigned long long frames_done;
    unsigned long long start_ns;
    int paced;
} audio_handle;

#define MAX_HANDLES 64
static audio_handle handles[MAX_HANDLES];
static int handles_lock;

static void lock(void) {
    while (__sync_lock_test_and_set(&handles_lock, 1)) { }
}
static void unlock(void) {
    __sync_lock_release(&handles_lock);
}

static audio_handle *find_handle(snd_pcm_t *pcm) {
    audio_handle *h = NULL;
    lock();
    for (int i = 0; i < MAX_HANDLES; i++) {
        if (handles[i].in_use && handles[i].pcm == pcm) {
            h = &handles[i];
            break;
        }
    }
    unlock();
    return h;
}

static audio_handle *add_handle(snd_pcm_t *pcm) {
    audio_handle *h = NULL;
    lock();
    for (int i = 0; i < MAX_HANDLES; i++) {
        if (!handles[i].in_use) {
            h = &handles[i];
            h->in_use = 1;
            h->pcm = pcm;
            h->fd = -1;
            h->failed = 0;
            h->rate = 48000;
            h->channels = 2;
            h->format = 2; /* S16_LE */
            h->params_ready = 0;
            h->out_channels = 2;
            h->frames_done = 0;
            h->start_ns = 0;
            h->paced = 0;
            break;
        }
    }
    unlock();
    return h;
}

static void drop_handle(snd_pcm_t *pcm) {
    lock();
    for (int i = 0; i < MAX_HANDLES; i++) {
        if (handles[i].in_use && handles[i].pcm == pcm) {
            if (handles[i].fd >= 0) close(handles[i].fd);
            handles[i].in_use = 0;
            handles[i].pcm = NULL;
            handles[i].fd = -1;
            break;
        }
    }
    unlock();
}

static unsigned short be16(unsigned short v) {
    return (unsigned short)((v << 8) | (v >> 8));
}

/* 解析 host:port，host 省略时按 127.0.0.1 */
static int connect_bridge(audio_handle *h) {
    const char *addr = getenv("ABOX_AUDIO_ADDR");
    if (!addr || !addr[0]) addr = ABOX_AUDIO_DEFAULT;
    unsigned int ip = 0x0100007f; /* 127.0.0.1 network order */
    int port = 47130;
    const char *colon = 0;
    for (const char *p = addr; *p; p++) { if (*p == ':') colon = p; }
    if (colon) {
        int p = 0;
        for (const char *q = colon + 1; *q >= '0' && *q <= '9'; q++) {
            p = p * 10 + (*q - '0');
        }
        if (p > 0 && p < 65536) port = p;
        if (colon > addr) {
            /* 只支持 IPv4 点分十进制；解析失败保持 127.0.0.1 */
            int a[4] = {0, 0, 0, 0}, n = 0, cur = 0;
            unsigned char bytes[4];
            for (const char *q = addr; q < colon; q++) {
                if (*q >= '0' && *q <= '9') cur = cur * 10 + (*q - '0');
                else if (*q == '.' && n < 3) { bytes[n++] = (unsigned char)cur; cur = 0; }
                else { n = -1; break; }
            }
            if (n >= 0 && n <= 3) {
                bytes[n] = (unsigned char)cur;
                ip = ((unsigned int)bytes[0]) | ((unsigned int)bytes[1] << 8) |
                     ((unsigned int)bytes[2] << 16) | ((unsigned int)bytes[3] << 24);
            }
        }
    }
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return -1;
    struct sockaddr_in sa;
    sa.sin_family = AF_INET;
    sa.sin_port = be16((unsigned short)port);
    sa.sin_addr = ip;
    for (int i = 0; i < 8; i++) sa.sin_zero[i] = 0;
    if (connect(fd, (void *)&sa, sizeof(sa)) != 0) {
        close(fd);
        return -1;
    }
    unsigned char hdr[HEADER_LEN];
    hdr[0] = 'A'; hdr[1] = 'B'; hdr[2] = 'X'; hdr[3] = 'A';
    unsigned int rate = h->rate ? h->rate : 48000;
    unsigned short ch = (unsigned short)h->out_channels;
    unsigned short bits = 16;
    /* 全部按小端写入，与 App 侧 ByteOrder.LITTLE_ENDIAN 一致 */
    memcpy(hdr + 4, &rate, 4);
    memcpy(hdr + 8, &ch, 2);
    memcpy(hdr + 10, &bits, 2);
    long off = 0;
    while (off < HEADER_LEN) {
        long n = write(fd, hdr + off, (unsigned long)(HEADER_LEN - off));
        if (n <= 0) { close(fd); return -1; }
        off += n;
    }
    return fd;
}

/* 把一个源样本转成 S16_LE，写入 dst；返回该样本占用的字节数 */
static int sample_to_s16(const unsigned char *src, int fmt, short *dst) {
    int step = 2;
    int v = 0;
    switch (fmt) {
        case 0: /* S8 */
            step = 1; v = ((int)(signed char)src[0]) << 8; break;
        case 1: /* U8 */
            step = 1; v = ((int)src[0] - 128) << 8; break;
        case 2: /* S16_LE */
            step = 2; v = (int)src[0] | ((int)src[1] << 8); break;
        case 3: /* S16_BE */
            step = 2; v = ((int)src[0] << 8) | (int)src[1]; break;
        case 6: /* S24_LE (低 24 位有效，32 位容器) */
            step = 4; v = ((int)src[0] << 8) | ((int)src[1] << 16) | ((int)src[2] << 24);
            v >>= 8; break;
        case 10: /* S32_LE */
            step = 4; v = (int)((unsigned int)src[0] | ((unsigned int)src[1] << 8) |
                                ((unsigned int)src[2] << 16) | ((unsigned int)src[3] << 24)) >> 16;
            break;
        case 14: { /* FLOAT_LE */
            step = 4;
            unsigned int u = (unsigned int)src[0] | ((unsigned int)src[1] << 8) |
                             ((unsigned int)src[2] << 16) | ((unsigned int)src[3] << 24);
            float f;
            memcpy(&f, &u, 4);
            long s = (long)(f * 32767.0f);
            if (s > 32767) s = 32767;
            if (s < -32768) s = -32768;
            v = (int)s;
            break;
        }
        case 32: /* S24_3LE */
            step = 3;
            v = (int)src[0] | ((int)src[1] << 8) | ((int)src[2] << 16);
            if (v & 0x800000) v |= ~0xffffff;
            v >>= 8;
            break;
        default: /* 其余按 S16_LE 处理 */
            step = 2; v = (int)src[0] | ((int)src[1] << 8); break;
    }
    *dst = (short)v;
    return step;
}

/* ---------------- 实时节拍 ----------------
 * alsa-lib 的 "null" 插件写入是瞬间返回的，不模拟硬件时钟。若直接把
 * snd_pcm_writei 的数据全部塞进 TCP，播放器会在不到 1 秒内把整首歌灌完，
 * 之后 App 的 AudioTrack 才慢慢播几十秒——进度条瞬间跳完/定格、停止延迟、
 * 缓冲堆积数 MB。这里用 CLOCK_MONOTONIC 按协商采样率把写入节流到真实速率，
 * 语义与真实阻塞式 ALSA 设备一致，播放器时钟自然与扬声器同步。 */
static unsigned long long now_ns(void) {
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC, &ts) != 0) return 0;
    return (unsigned long long)ts.tv_sec * 1000000000ULL + (unsigned long long)ts.tv_nsec;
}

static void sleep_until(unsigned long long target) {
    for (;;) {
        unsigned long long now = now_ns();
        if (!now || now >= target) return;
        unsigned long long diff = target - now;
        if (diff > 20000000ULL) diff = 20000000ULL; /* 单批最多 20ms，退出响应及时 */
        struct timespec req;
        req.tv_sec = (long)(diff / 1000000000ULL);
        req.tv_nsec = (long)(diff % 1000000000ULL);
        struct timespec rem;
        rem.tv_sec = 0;
        rem.tv_nsec = 0;
        if (nanosleep(&req, &rem) != 0) {
            if (rem.tv_sec == 0 && rem.tv_nsec == 0) return; /* EINTR 以外错误 */
        }
    }
}

static void pace_pcm(audio_handle *h, snd_pcm_uframes_t frames) {
    unsigned long long now = now_ns();
    if (!now || !h->rate || !frames) return;
    if (!h->paced) {
        h->start_ns = now;
        h->frames_done = 0;
        h->paced = 1;
        return; /* 首块立即发出，保证起播延迟最低 */
    }
    unsigned long long sec = h->frames_done / h->rate;
    unsigned long long rem = h->frames_done % h->rate;
    unsigned long long target = h->start_ns + sec * 1000000000ULL +
                                rem * 1000000000ULL / h->rate;
    sleep_until(target);
}

static void forward_pcm(audio_handle *h, const void *buffer, snd_pcm_uframes_t frames) {
    if (!h || !frames) return;
    if (h->fd < 0) {
        if (h->failed) return;
        h->fd = connect_bridge(h);
        if (h->fd < 0) { h->failed = 1; return; }
    }
    pace_pcm(h, frames);
    int src_ch = (int)(h->channels ? h->channels : 2);
    int out_ch = (int)h->out_channels;
    if (out_ch > src_ch) out_ch = src_ch;
    int step = 2;
    /* 先探测一步样本宽度 */
    {
        short probe;
        step = sample_to_s16((const unsigned char *)buffer, h->format, &probe);
    }
    unsigned long bytes = frames * (unsigned long)out_ch * 2;
    unsigned char *out = (unsigned char *)malloc(bytes);
    if (!out) return;
    const unsigned char *in = (const unsigned char *)buffer;
    unsigned long o = 0;
    for (snd_pcm_uframes_t f = 0; f < frames; f++) {
        const unsigned char *row = in + (unsigned long)f * (unsigned long)src_ch * (unsigned long)step;
        for (int c = 0; c < out_ch; c++) {
            short s;
            sample_to_s16(row + (unsigned long)c * (unsigned long)step, h->format, &s);
            out[o++] = (unsigned char)(s & 0xff);
            out[o++] = (unsigned char)((s >> 8) & 0xff);
        }
    }
    long off = 0;
    while (off < (long)bytes) {
        long n = write(h->fd, out + off, (unsigned long)(bytes - off));
        if (n <= 0) {
            close(h->fd);
            h->fd = -1;
            h->failed = 1;
            break;
        }
        off += n;
    }
    if (out_ch > 0) h->frames_done += (unsigned long long)(off / (out_ch * 2));
    free(out);
}

/* ---------------- LD_PRELOAD 拦截 ---------------- */

int snd_pcm_open(snd_pcm_t **pcmp, const char *name, int stream, int mode) {
    static fn_pcm_open real_open;
    RESOLVE(real_open, fn_pcm_open, "snd_pcm_open");
    if (!real_open) return -1;
    if (stream != SND_PCM_STREAM_PLAYBACK) {
        return real_open(pcmp, name, stream, mode);
    }
    /* 永远打开 alsa-lib 内置 null 插件：不碰 Android 的 /dev/snd，
       任意名字（default / hw:0,0 / plughw 等）都能被接管。 */
    int r = real_open(pcmp, "null", stream, mode);
    if (r == 0 && pcmp && *pcmp) add_handle(*pcmp);
    return r;
}

int snd_pcm_close(snd_pcm_t *pcm) {
    static fn_pcm_close real_close;
    RESOLVE(real_close, fn_pcm_close, "snd_pcm_close");
    drop_handle(pcm);
    return real_close ? real_close(pcm) : -1;
}

int snd_pcm_hw_params_set_access(snd_pcm_t *pcm, snd_pcm_hw_params_t *params, int access) {
    static fn_set_access real_set_access;
    RESOLVE(real_set_access, fn_set_access, "snd_pcm_hw_params_set_access");
    if (find_handle(pcm)) access = SND_PCM_ACCESS_RW_INTERLEAVED;
    return real_set_access ? real_set_access(pcm, params, access) : -1;
}

int snd_pcm_set_params(snd_pcm_t *pcm, int format, int access,
                       unsigned int rate, unsigned int channels,
                       int soft_resample, unsigned int latency) {
    static fn_set_params real_set_params;
    RESOLVE(real_set_params, fn_set_params, "snd_pcm_set_params");
    audio_handle *h = find_handle(pcm);
    if (h) {
        h->rate = rate;
        h->channels = channels;
        h->format = format;
        h->out_channels = channels > 2 ? 2 : channels;
        h->params_ready = 1;
    }
    return real_set_params ? real_set_params(pcm, format, SND_PCM_ACCESS_RW_INTERLEAVED,
                                             rate, channels, soft_resample, latency) : -1;
}

int snd_pcm_hw_params(snd_pcm_t *pcm, snd_pcm_hw_params_t *params) {
    static fn_hw_params real_hw_params;
    static fn_get_rate real_get_rate;
    static fn_get_channels real_get_channels;
    static fn_get_format real_get_format;
    RESOLVE(real_hw_params, fn_hw_params, "snd_pcm_hw_params");
    if (!real_hw_params) return -1;
    int r = real_hw_params(pcm, params);
    if (r == 0) {
        audio_handle *h = find_handle(pcm);
        if (h) {
            RESOLVE(real_get_rate, fn_get_rate, "snd_pcm_hw_params_get_rate");
            RESOLVE(real_get_channels, fn_get_channels, "snd_pcm_hw_params_get_channels");
            RESOLVE(real_get_format, fn_get_format, "snd_pcm_hw_params_get_format");
            unsigned int rate = 0, ch = 0;
            int fmt = -1;
            if (real_get_rate && real_get_rate(params, &rate, 0) == 0 && rate) h->rate = rate;
            if (real_get_channels && real_get_channels(params, &ch) == 0 && ch) h->channels = ch;
            if (real_get_format && real_get_format(params, &fmt) == 0 && fmt >= 0) h->format = fmt;
            h->out_channels = h->channels > 2 ? 2 : h->channels;
            h->params_ready = 1;
        }
    }
    return r;
}

snd_pcm_sframes_t snd_pcm_writei(snd_pcm_t *pcm, const void *buffer, snd_pcm_uframes_t size) {
    static fn_writei real_writei;
    RESOLVE(real_writei, fn_writei, "snd_pcm_writei");
    if (!real_writei) return -1;
    snd_pcm_sframes_t done = real_writei(pcm, buffer, size);
    if (done > 0) forward_pcm(find_handle(pcm), buffer, (snd_pcm_uframes_t)done);
    return done;
}

/* ---------------- VLC root 检查放行 ----------------
 * VLC 3 在启动时用 geteuid()==0 拒绝以 root 运行（"VLC is not supposed to be run as root"）。
 * 容器默认以 root 登录，这里只对 comm 恰为 vlc / cvlc 的进程把 euid 报成非 0，
 * 让 VLC 正常启动；实际权限仍是 root，其它程序完全不受影响。 */
static int is_vlc_process(void) {
    int fd = open("/proc/self/comm", 0 /* O_RDONLY */);
    if (fd < 0) return 0;
    char buf[32];
    long n = read(fd, buf, sizeof(buf) - 1);
    close(fd);
    if (n <= 0) return 0;
    buf[n] = 0;
    int len = 0;
    while (buf[len] && buf[len] != '\n') len++;
    buf[len] = 0;
    return (len == 3 && buf[0] == 'v' && buf[1] == 'l' && buf[2] == 'c') ||
           (len == 4 && buf[0] == 'c' && buf[1] == 'v' && buf[2] == 'l' && buf[3] == 'c');
}

int geteuid(void) {
    static int (*real_geteuid)(void);
    RESOLVE(real_geteuid, int (*)(void), "geteuid");
    int uid = real_geteuid ? real_geteuid() : 0;
    if (uid == 0 && is_vlc_process()) return 1000;
    return uid;
}

/* 注：VLC 3 的 alsa 模块用 dlopen("libasound.so.2") + dlsym(handle, ...) 按句柄解析
 * 符号，绕过 LD_PRELOAD 全局符号表，所以 VLC 的 ALSA 输出不经过本 shim；
 * 在 musl 上拦截 dlsym 自身又会导致 RTLD_NEXT 解析自递归崩溃，故不拦截 dlsym。
 * VLC 可正常启动（见上面的 geteuid 放行），要出声请用 mpv / ffmpeg / aplay 等。 */
