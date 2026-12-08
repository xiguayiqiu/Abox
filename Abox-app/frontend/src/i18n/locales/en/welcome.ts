// welcome namespace, English copy for the five welcome-wizard components. Keys mirror locales/zh/welcome.ts.
export default {
  // —— WelcomeView: stepper and navigation ——
  "welcome.step_consent": "Terms",
  "welcome.step_env": "Environment",
  "welcome.step_install": "Install",
  "welcome.step_steps": "Get started",
  "welcome.title": "Welcome to Abox",
  "welcome.subtitle": "Run standard Linux distributions on a rooted Android device",
  "welcome.stepper_aria": "Welcome steps",
  "welcome.prev": "Back",
  "welcome.next": "Next",
  "welcome.start": "Get started",
  "welcome.save_agreement_failed": "Your acceptance could not be saved; you will be asked again next launch",
  "welcome.entered_save_failed": "Entered the app, but saving settings failed: ",

  // —— WelcomeConsent: GPL-3.0 acceptance ——
  "welcome.license_load_failed": "Could not load the license text: ",
  "welcome.consent_headline": "Before you begin",
  "welcome.consent_intro":
    "Abox manages containers by running commands on this device as root. Please read the points below first.",
  "welcome.consent_license_title": "License and warranty",
  "welcome.consent_license_p1":
    "This app is free software: you may redistribute and/or modify it under the GNU GPL v3. The program is provided as is, ",
  "welcome.consent_license_bold": "without any warranty",
  "welcome.consent_license_p2": "; any loss arising from the use of this software is borne by the user.",
  "welcome.consent_view_license": "Read the full terms ({status})",
  "welcome.consent_license_loaded": "loaded",
  "welcome.consent_license_bundled": "shipped with the app",
  "welcome.consent_actions_title": "What this app does",
  "welcome.consent_point1_a": "Uses ",
  "welcome.consent_point1_b": " (root) to run ",
  "welcome.consent_point1_c": " subcommands on the device: start and stop containers, extract a rootfs, open a terminal.",
  "welcome.consent_point2_a": "Reads and writes the state directory ",
  "welcome.consent_point2_b": " (instance records and rootfs directories).",
  "welcome.consent_point3":
    "Leaves the rest of the system untouched, installs no kernel modules, and never uploads data from a background service.",
  "welcome.consent_network_title": "Network",
  "welcome.consent_network_body":
    "No network access by default. Requests are made to images.linuxcontainers.org and GitHub Releases only when you explicitly choose “Cloud repo → Download rootfs” or “Updates → Check / Download”.",
  "welcome.consent_agree_check": "I have read and agree to the terms and statements above",
  "welcome.consent_agree_btn": "Agree and continue",
  "welcome.consent_disagree_btn": "Disagree",
  "welcome.consent_refused":
    "If you disagree, no device probing and no abox / su calls will be made. You can leave the app with the system back gesture.",
  "welcome.consent_reading": "Loading…",
  "welcome.consent_close": "Close",

  // —— WelcomeEnv: environment probe ——
  "welcome.env_fetch_failed": "Failed to load environment information",
  "welcome.env_title": "Environment status",
  "welcome.env_probing": "Detecting…",
  "welcome.env_abox_binary": "abox binary",
  "welcome.env_not_found": "Not found",
  "welcome.env_version": "Version",
  "welcome.env_runnable": "Runnable",
  "welcome.env_runnable_yes": "Ready",
  "welcome.env_runnable_limited": "Restricted",
  "welcome.env_runnable_unknown": "Unknown",
  "welcome.env_deep_title": "In-depth check",
  "welcome.env_deep_body_a": "Runs ",
  "welcome.env_deep_body_b": " once: namespaces, state directory, network capability.",
  "welcome.env_run_check": "Run environment check",
  "welcome.env_conclusion": "Result",
  "welcome.env_check_ok": "Runnable",
  "welcome.env_check_ng": "Not runnable",
  "welcome.env_sources": "Sources",
  "welcome.env_network": "Network",
  "welcome.env_suggestion": "Suggestion",

  // —— WelcomeInstall ——
  "welcome.install_continue": "Already installed, or install later — continue",

  // —— WelcomeSteps: three steps ——
  "welcome.steps_title": "Three steps to go",
  "welcome.steps_item1_title": "Install abox",
  "welcome.steps_item1_body_a":
    "Do it in one tap with the “Abox install” card: it puts the abox binary in ",
  "welcome.steps_item1_body_b": " and links it into PATH, so it works right away — no reboot needed.",
  "welcome.steps_item2_title": "Prepare a distribution",
  "welcome.steps_item2_cmd": "abox rootfs <archive> <directory>",
  "welcome.steps_item2_body_a": "Run ",
  "welcome.steps_item2_body_b": " to extract a rootfs directory, or download one from the cloud repo.",
  "welcome.steps_item3_title": "Launch and use",
  "welcome.steps_item3_body":
    "Create an instance on the “Containers” page; for a shell, use the bundled Abox-Terminal app. The first run asks for Root permission.",
  "welcome.steps_guide_btn": "Easy usage guide (five steps + command quick reference)",
  "welcome.steps_note":
    "All of this can be redone later: the “Install” tab in Settings holds the install card and version updates, and the “Environment” tab lets you change the abox path and su.",
} as Record<string, string>;
