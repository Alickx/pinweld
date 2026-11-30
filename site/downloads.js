async function recommendDownload() {
  const ua = navigator.userAgent;
  const hints = navigator.userAgentData;
  const platform = hints?.platform || navigator.platform || ua;
  if (hints?.mobile || /Android|iPhone|iPad|iPod|CrOS/i.test(ua) ||
      (/Mac/i.test(platform) && navigator.maxTouchPoints > 1)) {
    return;
  }

  const button = document.getElementById("download-recommendation");
  const description = document.getElementById("download-platform");
  function select(id, label, detail) {
    const target = document.getElementById(id);
    button.setAttribute("href", target.getAttribute("href") || `#${id}`);
    button.firstElementChild.textContent = label;
    description.textContent = detail;
  }

  const mac = /Mac/i.test(platform);
  const windows = /Win/i.test(platform);
  const linux = /Linux/i.test(platform);
  if (mac) {
    // macOS user-agent strings can say Intel even on Apple Silicon.
    select("mac-universal", "下载 macOS 通用版", "macOS 14+ · 兼容 Apple Silicon 与 Intel");
  } else if (windows) {
    select("windows-downloads", "选择 Windows 安装器", "Windows 10 / 11 · 预览版 · 请确认 x64 或 ARM64");
  } else if (linux) {
    select("linux-downloads", "选择 Linux 安装包", "Linux · 预览版 · 请确认 x86_64 或 ARM64");
  } else {
    return;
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
  if (arch === undefined && !mac) {
    if (/aarch64|arm64/i.test(ua)) arch = "arm64";
    // Reduced Chromium UAs may report x64 even on ARM; do not guess from those.
    else if (!hints && !/Chrome\//.test(ua) && /x86_64|x64|amd64/i.test(ua)) arch = "x64";
  }
  if (!arch) return;

  if (mac) {
    const chip = arch === "arm64" ? "Apple Silicon" : "Intel";
    select(`mac-${arch}`, `下载 macOS ${chip} 版`, "macOS 14+ · 如需在两种芯片上使用，请选通用版");
  } else if (windows) {
    const cpu = arch === "arm64" ? "ARM64" : "x64";
    select(`windows-${arch}`, `下载 Windows ${cpu} 安装器`, "Windows 10 / 11 · 预览版");
  } else {
    const cpu = arch === "arm64" ? "ARM64" : "x86_64";
    select(`linux-${arch}`, `下载 Linux ${cpu} 压缩包`, "Linux · 预览版 · .tar.gz");
  }
}

recommendDownload();
