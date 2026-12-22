# arun —— ABox 容器内的服务管理器

单个静态二进制，无依赖。放在容器里，管容器里的程序。

## 为什么在 ABox 里有第二个项目

`abox` 的定位是类 chroot 的容器运行器：它负责**实例就绪后把程序带起来一次**，
以及**停止时把它们收干净**。它刻意不管「进程挂了就再拉起来」——那是常驻监督，
需要在 abox 里再存一份期望态，等于多一个要 debug 的监督器。

`arun` 就是补这一层的：它是容器的一部分，跟着 rootfs 走，ABox 不需要认识它。

| | abox | arun |
| --- | --- | --- |
| 跑在哪 | Android 宿主（root 域） | 容器内 |
| 管什么 | 实例：挂载、命名空间、会话、回收 | 服务：启停、崩溃再拉、状态、日志 |
| 生命周期 | `abox start` / `abox stop` | `arun init` 由 abox 的自启带起来 |

## 和 systemd / OpenRC / s6 / runit 有什么不同

- **systemd、OpenRC、s6 在 ABox 容器里起不来**：它们都按「自己是整机唯一的 init」来设计，
  要接管 PID 1、cgroup 与内核参数；而 ABox 是类 chroot，内核没有 PID 命名空间，容器里的 PID 1
  仍然是 Android 的 init。实测这几个都跑不到正常状态，而且 99% 的 rootfs 里根本没装它们。
- **runit 的思路可行**：它是纯监督器，不要求自己是 PID 1。arun 就是照 runit 的目录式定义做的
  （`/etc/arun.d/<名字>/`，一个目录一个服务、一个 `run` 脚本），区别是它**内置在容器里**、
  零依赖、由 App 建容器时自动装好，命令用法更接近 systemd：

| 想做的事 | systemd | runit | arun |
| --- | --- | --- | --- |
| 列出服务 | `systemctl list-units` | `sv status /etc/sv/*` | `arun ls` |
| 启动 / 停止 / 重启 | `systemctl start 名字` | `sv start /etc/sv/名字` | `arun start 名字` |
| 看日志 | `journalctl -u 名字` | 自己 tail 日志文件 | `arun logs 名字 -f` |
| 服务定义放哪 | 名字.service | `/etc/sv/名字/run` | `/etc/arun.d/名字/run` |

不开 App、只把 arun 拷进容器的人，跑一次 `arun install` 就能把程序、目录和开机自启配齐。

## 命令

```
arun init                          常驻监督：按定义拉起全部服务、崩溃自动再拉
arun ls [-j]                       列出服务与状态
arun start|stop|restart <名字>     启停单个服务（幂等）
arun status <名字> [-j]
arun logs <名字> [-n 200] [-f]     日志读文件，监督进程没跑也照样能看
arun add <名字> --cmd '...'        写一份定义并启动
arun rm <名字>                     停掉并删除定义
arun enable|disable <名字>         停用但不删（建/删 down 文件 / .wants symlink）
arun reload                        改完定义让监督进程重扫
arun install [--force]             把自己装进当前容器（二进制、/etc/arun.d、
                                   /etc/systemd/system、/var/log/arun、
                                   /etc/abox.init.d/00-arun 自启脚本）；不开 App、只用
                                   abox 命令行时用这条补齐布局
arun version
```

全局开关：`--root 目录`（默认 `/`，可指向别的 rootfs 离线操作）、`--mode systemd|openrc|runit`
（默认自动判断：systemd → openrc → runit）、`-j`、`--lang zh|en`。也认环境变量 `ARUN_MODE`。

`arun help` 只列命令与开关，一句解释都不写：为什么这么分工、定义怎么写、按需拉起有什么限制，
全在这份 README 与 Abox 帮助页的「如何管理容器里的程序」里。命令行里重复一遍只会让人更不想读完。

## systemd 模式（默认）

0.2.0 起 arun 默认跑 **systemd 模式**：直接复用 systemd 原生的单元文件
（`.service` / `.socket` / `.timer`），不写适配层、不把 unit 翻译成脚本。
单元目录与 systemd 一致：`/etc/systemd/system` 优先，其次 `/usr/lib/systemd/system`
与 `/lib/systemd/system`，同名单元以 `/etc` 为准。

| systemd 单元 | arun 怎么用 |
| --- | --- |
| `.service` | ExecStart / Type（simple·oneshot·forking·exec·idle）/ Restart·RestartSec / TimeoutStopSec / User·Group / Environment·EnvironmentFile / KillMode / PIDFile / RemainAfterExit |
| `.socket` | 按需拉起：ListenStream 等，第一个连接拉起配套 `.service`，监听 fd 按 sd_listen_fds 约定交接（fd 从 3 起，附 LISTEN_FDS / LISTEN_FDNAMES） |
| `.timer` | 定时拉起：OnCalendar（daily/hourly/weekly/monthly/yearly/minutely、"Mon..Fri 09:00:00"、"*-*-* 02:00:00" 等）、OnBootSec、OnActiveSec、OnStartupSec、OnUnitActiveSec、Persistent |

行为对齐 `systemctl`：`start` 幂等；`stop` 先 ExecStop 再按 KillMode 发信号，
TERM 后等 TimeoutStopSec 升 SIGKILL；`restart` 等旧进程真正落地再起新的；
崩溃按 Restart/RestartSec 再拉；状态报 `active` / `inactive` / `failed` / `waiting`。
`enable` / `disable` 建删 `/etc/systemd/system/<target>.wants` 的 symlink；没有
`[Install]` 段的单元按「已启用」处理（容器里没人去 enable，写了就是想跑）。

**动态发现**：`arun init` 常驻期间每 3 秒重扫一遍单元目录，容器里后装的服务
（`apt install ssh` 这种）不用重启容器、也不用重启 arun 就会被发现并纳入管理——
新发现的 socket 直接握起监听，service 直接拉起；用户显式 `stop` 掉的旧单元不受影响。

限制与 runit 模式一致：不设 `LISTEN_PID`（fork 之后才知道 pid），严格检查它的程序请用
runit 模式的代理方式；`Accept=yes`（inetd 风格）暂不支持。

**容器运行时检测**：被 docker / podman 装进容器运行时（`/.dockerenv`、
`/run/.containerenv`、`/proc/1/cgroup` 里的运行时名、`container=` 环境变量）时，
arun 输出「当前Abox不支持容器化程序」并终止——ABox 是 chroot 风格，arun 的生存依赖
ABox 侧的会话回收，在 docker 里跑只会留下一堆没人收的进程。

## openrc 模式（Alpine Linux / Gentoo）

自动识别到 OpenRC 环境（`/etc/init.d` 里有可执行脚本、没有 systemd 本体）时，
arun 直接复用 `/etc/init.d/<名字>` 的原生初始化脚本，行为对齐 `rc-service`：
`start` / `stop` / `restart` 交给脚本自己的函数，`enable` / `disable` 建删
`/etc/runlevels/<级>/<名字>` 的 symlink（OpenRC 原样）。

与 systemd / runit 模式不同，OpenRC 没有「arun 自己 fork 进程」的监督——进程由
start-stop-daemon / supervise-daemon 拉起并自我监督（自动再拉由脚本的
`respawn_delay` / `respawn_max` 控制）。arun 只做命令分发与**实时状态查询**：
状态永远按脚本的 `status` 问、不存期望态（arun 停了、服务还活着也报得对），
pid 从脚本声明的 `pidfile=` 读。`arun init` 不抢跑（OpenRC 按 runlevel 开机），
`arun shutdown` 只退出管理接口、不停服务。

openrc 模式同样有**动态发现**：常驻监督每 3 秒重扫一遍 `/etc/init.d`，后装的服务
（`apk add ssh` 这种）不用重启 arun 就会被纳入管理（发现即出现在 `arun ls`，
可 `arun start` 拉起；不自动启动，开机仍归 OpenRC 的 runlevel 管）。

`arun add` 在 openrc 模式把 systemd 风格的参数映射成原生脚本：

| systemd 概念 | openrc 映射 |
| --- | --- |
| ExecStart | `command=` + `command_args=` |
| User= | `command_user=` |
| Environment= | `/etc/conf.d/<名字>` |
| After= | `depend() { after ... }` |
| Restart= | `respawn_delay` / `respawn_max` |

## runit 模式（含原生 runit）

runit 模式在原有 `/etc/arun.d/<名字>/` 目录式定义之外，同时认**原生 runit**
的服务目录：Void Linux 的 `/etc/sv` 与 Debian runit 的 `/etc/service`。
目录带可执行 `run` 文件就算一个服务，`down` / `conf`（一行一个 KEY=VALUE，
映射成环境变量）/ `timeout` 一并认；同名定义以 `/etc/arun.d` 为准。
于是同一份二进制在 Void / Debian-runit 容器里能直接管理发行版自己的服务。
`arun add` 在 runit 模式仍然写 `/etc/arun.d`。

runit 模式同样有**动态发现**：常驻监督每 3 秒重扫一遍定义目录，后装的服务
不用重启 arun 就会被纳入管理（按需拉起的新服务直接握起监听，普通服务直接拉起）。

## 文档：英文 man 页 + 中文纯文本

源码分两处，构建时进 `dist/`，App 装 arun 时一起解进容器：

| 装进容器的路径 | 源码 | 看到它的方式 |
| --- | --- | --- |
| `/usr/share/man/man8/arun.8.gz` | `man/arun.8.en.roff` | `man arun` |
| `/usr/share/doc/arun/arun.zh.txt` | `doc/arun.zh.txt` | 直接 `cat` / 分页器 |

**中文为什么不是 man 页**（这条是踩过之后定下来的，别再改回去）：groff 的 man 宏在
每个 `.SH` / `.TP` / `.PP` 之后都会重新打开两端对齐，而中文文本里没有空格当断行点，
排版器只能把句子里仅有的几个空格拉成十几格宽，还报 `cannot adjust line`；
在 `.TP` 之后补 `.ad l` 会打断 man 宏本身（警告从 2 条变 169 条）。
mandoc（Alpine 的 `man`）能按 CJK 断行，groff（Debian/Ubuntu 的 `man`）不能——
同一份页面在两种容器里一个正常一个满是洞，不如纯文本，怎么显示都一致。

man 页必须用 **man(7) 宏**而不是 BSD 的 **mdoc**：mdoc（`.Sh`/`.Nm`/`.Pa`/`.Bl`）在
Linux 的 `groff -man` 下被当未知宏**静默跳过**，整段内容消失却不报错。
`man_test.go` 同时钉三件事：命令与路径两份文档都要有、不许出现 mdoc 宏、
中文那份不许变回 roff。

全局开关：`--root 目录`（默认 `/`，可指向别的 rootfs 离线操作）、`--mode systemd|openrc|runit`
（默认自动判断：systemd → openrc → runit）、`-j`、`--lang zh|en`。也认环境变量 `ARUN_MODE`。

`arun help` 只列命令与开关，一句解释都不写：为什么这么分工、定义怎么写、按需拉起有什么限制，
全在这份 README 与 Abox 帮助页的「如何管理容器里的程序」里。命令行里重复一遍只会让人更不想读完。

## 定义（runit 风格的目录）

```
/etc/arun.d/<名字>/
├── run          必需，可执行脚本；建议 shebang + exec 起真进程
├── stop         可选，停止前跑的清理脚本
├── down         存在即停用
├── restart      always（默认）/ on-failure / no
├── timeout      TERM 到 KILL 的宽限，默认 5s（5s / 1500ms / 2m）
├── depends      启动顺序参考，一行一个；缺的不存在只告警不拦
├── environment  一行一个 KEY=VALUE
├── user         以容器里的这个账号跑（见下）
├── listen       按需拉起的监听地址，一行一个（见下）
└── forward      代理模式下服务真正监听的地址
```

## 用户级程序（`user`）

容器里以 root 跑一切是 ABox 的现状，但只服务某个账号的守护进程本来就该掉到普通用户。
定义里写一行用户名即可，`arun add <名> --user nginx` 会写这个文件：

```sh
printf 'nginx\n' > /etc/arun.d/nginx/user
```

arun 在 exec 之前 `setuid/setgid/setgroups`（所以必须 arun 自己以 root 跑，否则明确报
「换到用户 X 需要 root」而不是留一句 EPERM），并把 `HOME`/`USER`/`LOGNAME` 换成该用户在
容器 `/etc/passwd` 里的值。`depends`、退避、日志这些都不受影响。

## 按需拉起（socket activation）

`listen` 非空时服务不开机就起，而是**第一个连接到来才拉起**——手机上不常用的服务平时
不占内存与 CPU，端口被 arun 握着，客户端也不会把「服务没起」误读成「这台机器没网」。
状态在 `arun ls` 里显示为 `waiting`。

地址写法：`/run/x.sock`（unix）、`:8080`、`8080`、`127.0.0.1:8080`、`tcp:0.0.0.0:9`、`unix:/path`。

两种交接方式，按 listen 行选：

| 写法 | 行为 | 适用 |
| --- | --- | --- |
| `fd:` 前缀 | 把监听 fd 交给服务自己 accept（`ExtraFiles` 从 fd 3 起，附 `LISTEN_FDS` / `ARUN_LISTEN_FDS` / `ARUN_LISTEN_FD_START`） | 认这套约定的程序 |
| 不带前缀 | arun 一直做代理：连接进来 → 需要时拉起 → 双向转发到 `forward` | nginx、sshd、数据库等普通程序 |

三个必须知道的限制：

0. **`down` 同时管进程和监听**：停用的按需拉起服务不会握着监听（连不上去），
   `arun enable` 之后重新握起来并回到 `waiting`；`arun disable` 关掉监听也关掉进程。
   `arun init` 的开机拉起会跳过 `waiting` 与 `disabled`——前者等连接，后者是明确意图。
1. **fd 交接不设 `LISTEN_PID`**：fork 之后才知道子进程 pid，那时环境变量已经定了。
   所以严格检查 `LISTEN_PID` 的 systemd 系程序请用代理模式。
2. **代理模式下服务看到的是 arun，不是真实对端**（来源地址、unix 凭据都拿不到）。
   要真实来源就别用按需拉起。
3. `listen` 全带 `fd:` 前缀才算 fd 模式；**混着写不算**——同一个端口一半交给服务、
   一半由 arun 代理，是最难复现的行为。代理模式缺 `forward` 会在读定义时就被拒。

手写和 `arun add` 生成的东西完全一样，所以服务定义能直接打进 rootfs 归档、随容器迁移。

## 与 abox 的接线

容器里放一个自启脚本就够了：

```sh
# /etc/abox.init.d/00-arun
#!/bin/sh
exec arun init
```

Abox App 在创建容器时会自动写这三样（`Installer.installArun`）：
`/usr/local/bin/arun`、空的 `/etc/arun.d`、上面那个 `00-arun`。
**所以方案里的「自启命令」留空也自带服务管理**——定义在容器里，不在方案里。

`arun init` 前台不 fork：它活在 abox 的会话里，`abox stop` 会连着它和它监督的
进程一起收掉（监督进程给每个服务单独 `Setpgid`，abox 靠会话 id 扫 `/proc` 收得到这些组）。

## 界面语言

三条规矩，容器工具特有的：

1. 语言按环境变量认：`ARUN_LANG` > `LC_ALL` > `LC_MESSAGES` > `LANGUAGE` > `LANG`；
   **变量必须导出**——`LANG=en_US.UTF-8;` 这种裸赋值在 sh/ash/fish 里都只是 shell 局部变量，
   子进程根本看不到（真机实测：裸赋值出中文、`export` 或行内前缀出英文）。
   abox 侧会把调用方的这一组变量透传进会话（`internal/environ`），所以在 Android 上
   `export LC_ALL=en_US.UTF-8 && abox -n x exec='arun ls'` 也是英文；
   `C` / `POSIX` 系列（含 `C.UTF-8`）是无翻译 locale，按 POSIX 语义出英文——容器默认
   就是它（Debian/Ubuntu 的 `/etc/default/locale` 常写 `C.UTF-8`），不这么认的话
   英文容器里永远出中文；认不出的值才回落到源语言（中文）。也支持 `--lang`。
2. **`-j` 的输出永远不含译文**：字段名与状态值恒为英文。App 与脚本消费的是它。
3. **写进服务日志文件的行永远是英文**（`[arun …] started/exited/…`）：日志会被不同
   语言的终端回看、被 grep 与告警脚本匹配，把译文落盘等于把日志格式绑死在某个 locale 上。

跨 socket 传给客户端的错误同理：只传**稳定英文码 + 参数**（`errors.go`），
译文由拿到响应的那一侧渲染——否则服务端启动时的语言会决定客户端看到什么。

## 构建

```sh
make arun        # 在 ABox 仓库根：dist/arun-android-arm64 + dist/arun-android-arm
make arun-host   # bin/arun，只用于 make test / scripts/e2e.sh
go test ./...    # 在本目录
```

必须 `CGO_ENABLED=0`：带 cgo 的二进制在 `unshare` 出的命名空间里会崩。
版本线在 `main.go` 的 `const VERSION`，App 装进容器时写一份 `arun.version` 用于判断要不要补装。

## 明确不做

- 依赖契约：`depends` 只是启动顺序参考，缺了不拦、失败了也不牵连别人。
- 健康检查、资源限制（容器里没有 cgroup 可用）。
- 日志压缩与按天轮转：只有按大小的朴素轮转，完整方案交给发行版的 logrotate。
- 开机自启：那是 abox 与 Android 侧 `/data/adb/service.d` 的事。
