// guide namespace: English copy for the usage-guide page. Keys mirror locales/zh/guide.ts.
// Command words, subcommands, flags and paths stay in the component; only prose and
// placeholder names live here.
export default {
  "guide.title": "Quick-start guide",
  "guide.tab_steps": "Five steps",
  "guide.tab_ref": "Command reference",
  "guide.intro_steps":
    "Run a standard Linux distribution container on a rooted Android device. Each step lists the matching app entry point and the command behind it.",
  "guide.intro_ref_a": "Command groups that match ",
  "guide.intro_ref_b": " exactly.",

  "guide.step1_title": "Get a rootfs",
  "guide.step1_desc":
    "Pick either source: download an arm64 rootfs archive (.tar.xz) straight from the cloud repo (stored under /sdcard/Download/Abox/rootfs/), or use a local tar/tar.gz/tar.xz/tar.zst archive or an already unpacked rootfs directory.",
  "guide.step1_entry": "Containers → Cloud repo / Local file",
  "guide.step1_note":
    "The rootfs command unpacks in pure Go: no root, no loop devices, no e2fsprogs.",

  "guide.step2_title": "Install and start",
  "guide.step2_desc":
    "In “New container” set an alias and choose an archive as the source: before starting it is fully extracted to /data/local/Abox/Roofs/<alias>/, then started in directory mode. The first run asks for Root access (unshare needs privileges).",
  "guide.step2_entry": "Containers → New (+) → Install and start",
  "guide.step2_note":
    "If the source is already an unpacked directory, extraction is skipped and it starts the usual way.",

  "guide.step3_title": "Save as a profile",
  "guide.step3_desc":
    "Tick “Save as profile” while creating one: the profile records the extracted directory path, so later one-tap starts never re-extract — they open instantly.",
  "guide.step3_entry": "Containers → Saved profiles → Start",

  "guide.step4_title": "Manage containers",
  "guide.step4_desc":
    "The Containers page shows run state and details, and supports stop / force stop; abox stop also reclaims mounts left behind by a crash or a power cut.",
  "guide.step4_entry": "Containers → instance card / details",

  "guide.step5_title": "Enter a container",
  "guide.step5_desc":
    "Terminal features moved to the separate Abox-Terminal app (installed on its own): open it, pick a running container and drop into an interactive shell. You can also run abox directly from adb shell.",
  "guide.step5_entry": "Abox-Terminal → pick a container → Connect",
  "guide.step5_cmd_note":
    "main session (0); abox -n alpine shell 1 opens another session",
  "guide.step5_note": "For one-off commands use exec: {cmd} (-j prints JSON for the app).",

  "guide.tip_net_label": "Network mode",
  "guide.tip_net_omit": ": omitting ",
  "guide.tip_net_only_lo": " leaves you with lo only (no way out); a bare ",
  "guide.tip_net_shares":
    " shares the Android network stack (host interfaces are visible, and abox fills in a nameserver when the container has none). Network isolation (veth+NAT) has been removed.",
  "guide.label_source": "Source",
  "guide.tip_src_only": ": only ",
  "guide.tip_src_one":
    " is supported — a direct chroot, no loop device and no e2fsprogs; if you don't have a directory yet, first run ",
  "guide.tip_src_then": ". The ext4 disk mode has been removed entirely.",

  "guide.arg_alias": "alias",
  "guide.arg_archive_or_dir": "archive or directory",
  "guide.arg_extract_path": "extract path",
  "guide.arg_rootfs_dir": "rootfs directory",
  "guide.arg_bind": "host[:container]",
  "guide.arg_command": "command",
  "guide.arg_session": "session number",
  "guide.arg_archive": "archive",
  "guide.arg_dir": "directory",

  "guide.grp_rootfs": "Building a rootfs (no root)",
  "guide.grp_lifecycle": "Instance lifecycle (needs root)",
  "guide.grp_enter": "Entering an instance",
  "guide.grp_other": "Misc",

  "guide.cmd_rootfs_desc": "Extract a distro into a directory-mode source",
  "guide.cmd_start_desc": "Start an instance and keep it resident",
  "guide.cmd_ps_desc": "List instances and their state",
  "guide.cmd_status_desc": "Instance details and session list",
  "guide.cmd_stop_desc": "Stop and reclaim mounts",
  "guide.cmd_enter_desc": "Reattach to the main session (0)",
  "guide.cmd_shell_desc": "Create or reattach an interactive session",
  "guide.cmd_exec_desc": "Run a command and capture its output",
  "guide.cmd_check_desc": "Whether it can run, and how",
  "guide.cmd_doctor_desc": "Environment self-check, item by item",
  "guide.cmd_version_desc": "Print the version",
} as Record<string, string>;
