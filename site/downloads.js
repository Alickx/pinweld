// The site ships in Chinese and English; the injected labels follow <html lang>.
const EN = (document.documentElement.lang || "").toLowerCase().startsWith("en");
const t = (zh, en) => (EN ? en : zh);

function detectOS() {
  const ua = navigator.userAgent;
  const hints = navigator.userAgentData;
  const platform = hints?.platform || navigator.platform || ua;
  if (hints?.mobile || /Android|iPhone|iPad|iPod|CrOS/i.test(ua) ||
      (/Mac/i.test(platform) && navigator.maxTouchPoints > 1)) {
    return "";
  }
  if (/Mac/i.test(platform)) return "mac";
  if (/Win/i.test(platform)) return "windows";
  if (/Linux/i.test(platform)) return "linux";
  return "";
}

function applyPlatformCopy(os) {
  // The install and permission notes describe macOS only.
  const macTips = document.getElementById("macos-install");
  if (macTips) macTips.hidden = os !== "mac";
  if (os === "mac" || !os) return;
  for (const kbd of document.querySelectorAll("kbd")) {
    kbd.textContent = kbd.textContent
      .replaceAll("⌘", "Ctrl+")
      .replaceAll("⌥", "Alt+")
      .replaceAll("⇧", "Shift+");
  }
}

async function recommendDownload(os) {
  if (!os) return;

  const ua = navigator.userAgent;
  const hints = navigator.userAgentData;
  const buttons = document.querySelectorAll("[data-download-recommendation]");
  const description = document.getElementById("download-platform");
  function select(id, label, detail) {
    const target = document.getElementById(id);
    const href = target.getAttribute("href") || `#${id}`;
    for (const button of buttons) {
      button.setAttribute("href", href);
      button.firstElementChild.textContent = label;
    }
    description.textContent = detail;
  }

  if (os === "mac") {
    // macOS user-agent strings can say Intel even on Apple Silicon.
    select("mac-universal", t("下载 macOS 通用版", "Download macOS Universal"), t("macOS 14+ · 兼容 Apple Silicon 与 Intel", "macOS 14+ · runs on Apple Silicon and Intel"));
  } else if (os === "windows") {
    select("windows-downloads", t("选择 Windows 安装器", "Choose a Windows installer"), t("Windows 10 / 11 · 请确认 x64 或 ARM64", "Windows 10 / 11 · pick x64 or ARM64"));
  } else {
    select("linux-downloads", t("选择 Linux 安装包", "Choose a Linux build"), t("Linux · 请确认 x86_64 或 ARM64", "Linux · pick x86_64 or ARM64"));
  }

  let arch;
  if (hints?.getHighEntropyValues) {
    try {
      const { architecture, bitness } = await hints.getHighEntropyValues(["architecture", "bitness"]);
      if (architecture && bitness) {
        arch = bitness === "64" && ({ x86: "x64", arm: "arm64" })[architecture];
      }
    } catch {
      // The browser can withhold architecture hints; the manual links still work.
    }
  }
  if (arch === undefined && os !== "mac") {
    if (/aarch64|arm64/i.test(ua)) arch = "arm64";
    // Reduced Chromium UAs may report x64 even on ARM; do not guess from those.
    else if (!hints && !/Chrome\//.test(ua) && /x86_64|x64|amd64/i.test(ua)) arch = "x64";
  }
  if (!arch) return;

  if (os === "mac") {
    const chip = arch === "arm64" ? "Apple Silicon" : "Intel";
    select(`mac-${arch}`, t(`下载 macOS ${chip} 版`, `Download macOS ${chip}`), t("macOS 14+ · 如需在两种芯片上使用，请选通用版", "macOS 14+ · pick Universal if you use both chips"));
  } else if (os === "windows") {
    const cpu = arch === "arm64" ? "ARM64" : "x64";
    select(`windows-${arch}`, t(`下载 Windows ${cpu} 安装器`, `Download Windows ${cpu} installer`), t("Windows 10 / 11 · 安装器", "Windows 10 / 11 · installer"));
  } else {
    const cpu = arch === "arm64" ? "ARM64" : "x86_64";
    select(`linux-${arch}`, t(`下载 Linux ${cpu} 压缩包`, `Download Linux ${cpu} archive`), t("Linux · .tar.gz", "Linux · .tar.gz"));
  }
}

const os = detectOS();
applyPlatformCopy(os);
recommendDownload(os);
