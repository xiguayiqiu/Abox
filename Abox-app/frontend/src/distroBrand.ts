// images.linuxcontainers.org 发行版品牌色 + 缩写徽标（无外部图标资源，用色块+字标）
export interface Brand {
  color: string;
  fg: string;
  short: string;
}

const brands: Record<string, Brand> = {
  almalinux: { color: "#0d579f", fg: "#ffffff", short: "AL" },
  alpine: { color: "#0d597f", fg: "#ffffff", short: "al" },
  alt: { color: "#3b7fc4", fg: "#ffffff", short: "ALT" },
  amazonlinux: { color: "#ff9900", fg: "#232f3e", short: "AM" },
  archlinux: { color: "#1793d1", fg: "#ffffff", short: "Ar" },
  busybox: { color: "#6b8e23", fg: "#ffffff", short: "bb" },
  cachyos: { color: "#7c3aed", fg: "#ffffff", short: "Ca" },
  centos: { color: "#932279", fg: "#ffffff", short: "ce" },
  debian: { color: "#a80030", fg: "#ffffff", short: "De" },
  devuan: { color: "#b8860b", fg: "#ffffff", short: "Dv" },
  fedora: { color: "#512a8a", fg: "#ffffff", short: "Fe" },
  freebsd: { color: "#ab2b28", fg: "#ffffff", short: "Fb" },
  gentoo: { color: "#7d5199", fg: "#ffffff", short: "Ge" },
  kali: { color: "#367bf5", fg: "#ffffff", short: "Ka" },
  mint: { color: "#8fd449", fg: "#1e2a12", short: "Mi" },
  netbsd: { color: "#d4a017", fg: "#231a00", short: "Nb" },
  nixos: { color: "#5277c3", fg: "#ffffff", short: "Nx" },
  openeuler: { color: "#0a6ebd", fg: "#ffffff", short: "oE" },
  opensuse: { color: "#73ba25", fg: "#12240a", short: "os" },
  openwrt: { color: "#084c6b", fg: "#ffffff", short: "ow" },
  oracle: { color: "#c74634", fg: "#ffffff", short: "Or" },
  plamo: { color: "#7a8288", fg: "#ffffff", short: "Pl" },
  rockylinux: { color: "#f0a43e", fg: "#231a00", short: "Ro" },
  slackware: { color: "#476b99", fg: "#ffffff", short: "Sl" },
  ubuntu: { color: "#e95420", fg: "#ffffff", short: "u" },
  voidlinux: { color: "#478bdd", fg: "#ffffff", short: "Vo" },
};

const fallback: Brand = { color: "#625b71", fg: "#ffffff", short: "" };

export function distroBrand(name: string): Brand {
  const b = brands[name.toLowerCase()];
  if (b) return b;
  return { ...fallback, short: (name[0] || "?").toUpperCase() };
}
