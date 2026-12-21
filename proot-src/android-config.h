/*
 * talloc 交叉编译（Android NDK / bionic）用的精简 config.h。
 * 绕过 waf configure 生成的 host config.h——那里面 glibc 专属宏（uint_t 等）
 * 和 bionic 冲突。这里只声明 bionic 确实提供的能力，让 lib/replace 跳过
 * fallback typedef 与缺失函数，全部走系统实现。
 */
#define HAVE_STDINT_H 1
#define HAVE_STDBOOL_H 1
#define HAVE_STDLIB_H 1
#define HAVE_STDIO_H 1
#define HAVE_STDARG_H 1
#define HAVE_STRING_H 1
#define HAVE_STRINGS_H 1
#define HAVE_UNISTD_H 1
#define HAVE_SYS_TYPES_H 1
#define HAVE_SYS_STAT_H 1
#define HAVE_SYS_TIME_H 1
#define HAVE_FCNTL_H 1
#define HAVE_MALLOC_H 1
#define HAVE_LIMITS_H 1
#define HAVE_INTTYPES_H 1
#define HAVE_DLOPEN 1
#define HAVE_USLEEP 1
#define HAVE_GETPROGNAME 1
#define HAVE_MEMSET_S 1
#define HAVE_GETPEEREID 1
#define HAVE_COPY_FILE_RANGE 1
#define HAVE_BOOL 1
#define HAVE_INTPTR_T 1
#define HAVE_UINTPTR_T 1
#define HAVE_PTRDIFF_T 1

/* bionic 全部提供这些标准函数：定义后 replace.h 不再把它们重定向成 rep_* */
#define HAVE_MEMSET 1
#define HAVE_MEMMOVE 1
#define HAVE_FPRINTF 1
#define HAVE_PRINTF 1
#define HAVE_VPRINTF 1
#define HAVE_VSNPRINTF 1
#define HAVE_VASPRINTF 1
#define HAVE_SNPRINTF 1
#define HAVE_ASPRINTF 1
/* printf 家族统一开关：bionic 的实现符合 C99，定义了它 fprintf/vsnprintf 等都不重定向 */
#define HAVE_C99_VSNPRINTF 1
#define HAVE_STRDUP 1
#define HAVE_STRNDUP 1
#define HAVE_STRNLEN 1
#define HAVE_STRLCPY 1
#define HAVE_STRLCAT 1

/* talloc 版本号（与源码版本一致，talloc.h 里的检查要它） */
#define TALLOC_BUILD_VERSION_MAJOR 2
#define TALLOC_BUILD_VERSION_MINOR 4
#define TALLOC_BUILD_VERSION_RELEASE 2

/* replace.h 的 cwrap 辅助用 dlsym(RTLD_DEFAULT, ...)，但没 include dlfcn.h。
   bionic 的 dlfcn.h 只在 RTLD_DEFAULT 未定义时补它，这里提前定义不会冲突。 */
#define RTLD_DEFAULT ((void *)0)
