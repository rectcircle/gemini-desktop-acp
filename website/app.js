(function () {
  var MESSAGES = {
    zh: {
      pageTitle: "Gemini ACP — 在 Orca 中直接使用桌面端 Gemini",
      brand: "Gemini ACP",
      navSteps: "使用步骤",
      navFeatures: "核心特性",
      navFaq: "常见问题",
      heroTitle: "在 Orca 中直接使用 macOS 桌面端 Gemini",
      heroSub: "打开「Gemini ACP 配置」按 4 步引导完成授权与接入；配置完成后即可完全退出配置工具，无需常驻后台。",
      downloadBtn: "下载 macOS 安装包 (DMG)",
      githubBtn: "查看源码与文档",
      heroMeta: "适用于 Apple Silicon Mac · macOS 15 或更新版本 · 支持简体中文与英文",
      stepsTitle: "四步完成配置，用完即走",
      stepsSub: "全程图形界面引导，无需手动编辑配置文件。",
      step1Title: "授予一次辅助功能权限",
      step1Desc: "按向导打开系统设置，允许助手组件在后台代为收发对话。",
      step2Title: "确认 Gemini 桌面端已登录",
      step2Desc: "自动检测本机 Gemini 桌面端状态，未启动时支持一键打开。",
      step3Title: "按需启用内置本地工具",
      step3Desc: "确认风险提示后一键开启，读写代码与执行命令不再反复弹目录授权。",
      step4Title: "一键接入 Orca 并退出",
      step4Desc: "接入完成并在内置聊天测试通过后，即可完全退出配置工具。",
      featuresTitle: "为日常高频工作流打磨",
      feat1Title: "配置完即可退出，不占后台",
      feat1Desc: "配置工具只在首次配置或调整偏好时打开，日常对话由客户端按需拉起，零后台常驻。",
      feat2Title: "人工接管自动暂停",
      feat2Desc: "当你在 Gemini 窗口中主动操作鼠标或键盘时自动暂停让权，停止操作后平滑恢复。",
      feat3Title: "内置聊天测试与长任务支持",
      feat3Desc: "无需切换客户端即可就地测试对话与模型切换；耗时命令自动转后台执行不中断。",
      faqTitle: "常见问题",
      faq1Q: "首次打开提示“无法验证开发者”怎么办？",
      faq1A: "当前安装包使用本地签名，未经 Apple 公证。确认信任后，可在终端执行 /usr/bin/xattr -dr com.apple.quarantine /Applications/GeminiACPConfig.app 再打开。",
      faq2Q: "关闭配置工具后，Orca 还能继续使用 Gemini 吗？",
      faq2A: "可以。配置工具只负责初始设置与状态检查，配置完成后可随时完全退出，不影响 Orca 正常对话。",
      footerNote: "Gemini ACP · macOS 桌面端配置与接入助手"
    },
    en: {
      pageTitle: "Gemini ACP — Use macOS Gemini Desktop in Orca",
      brand: "Gemini ACP",
      navSteps: "How It Works",
      navFeatures: "Features",
      navFaq: "FAQ",
      heroTitle: "Use macOS Gemini Desktop Directly Inside Orca",
      heroSub: "Open Gemini ACP Config and follow the 4-step guide. Once setup finishes, you can completely quit the config app with zero background residency.",
      downloadBtn: "Download for macOS (DMG)",
      githubBtn: "Source & Docs",
      heroMeta: "Apple Silicon Mac · macOS 15 or later · English & Simplified Chinese",
      stepsTitle: "Four Steps to Set Up, Then Quit",
      stepsSub: "Guided visual setup with no manual configuration files required.",
      step1Title: "Grant Accessibility Once",
      step1Desc: "Follow the prompt to authorize the local helper in macOS System Settings.",
      step2Title: "Confirm Gemini App Is Signed In",
      step2Desc: "Automatically detects whether Gemini is running and launches it in one click.",
      step3Title: "Enable Built-in Local Tools (Optional)",
      step3Desc: "Review the safety notice and enable local file and command tools to avoid repeated folder prompts.",
      step4Title: "Connect Orca and Quit",
      step4Desc: "Connect to Orca in one click, verify in Chat Test, then quit the config app completely.",
      featuresTitle: "Built for Daily Coding Workflows",
      feat1Title: "Quit After Setup, Zero Residency",
      feat1Desc: "Open Gemini ACP Config only when setting up or changing preferences. Clients launch the bridge on demand.",
      feat2Title: "Automatic Pause on Manual Activity",
      feat2Desc: "Moving your mouse or typing in Gemini automatically pauses automation and resumes smoothly once idle.",
      feat3Title: "Built-in Chat Test & Long Tasks",
      feat3Desc: "Test replies and model switching right inside the app; long-running commands move to background cleanly.",
      faqTitle: "FAQ",
      faq1Q: "macOS says the developer cannot be verified on first launch?",
      faq1A: "The release bundle uses ad-hoc signing without Apple notarization. After verifying you trust the release, run: /usr/bin/xattr -dr com.apple.quarantine /Applications/GeminiACPConfig.app",
      faq2Q: "Can Orca still use Gemini after I quit Gemini ACP Config?",
      faq2A: "Yes. Gemini ACP Config is only for initial setup and diagnostics. Once configured, you can quit it completely.",
      footerNote: "Gemini ACP · macOS Desktop Setup Assistant"
    }
  };

  function detectLang() {
    var saved = localStorage.getItem("gemini_web_lang");
    if (saved === "zh" || saved === "en") return saved;
    return (navigator.language || "").toLowerCase().startsWith("zh") ? "zh" : "en";
  }

  var currentLang = detectLang();

  function applyLang(lang) {
    currentLang = lang;
    localStorage.setItem("gemini_web_lang", lang);
    document.documentElement.lang = lang === "zh" ? "zh-CN" : "en";
    var dict = MESSAGES[lang] || MESSAGES.zh;
    document.title = dict.pageTitle;
    var nodes = document.querySelectorAll("[data-i18n]");
    for (var i = 0; i < nodes.length; i++) {
      var key = nodes[i].getAttribute("data-i18n");
      if (dict[key]) nodes[i].textContent = dict[key];
    }
    var toggle = document.getElementById("langToggle");
    if (toggle) toggle.textContent = lang === "zh" ? "EN" : "中文";
  }

  var toggleBtn = document.getElementById("langToggle");
  if (toggleBtn) {
    toggleBtn.addEventListener("click", function () {
      applyLang(currentLang === "zh" ? "en" : "zh");
    });
  }

  applyLang(currentLang);

  fetch("downloads.json")
    .then(function (r) { return r.ok ? r.json() : null; })
    .then(function (meta) {
      if (!meta || !meta.releaseUrl) return;
      var btn = document.getElementById("downloadDmg");
      if (btn) btn.href = meta.releaseUrl;
    })
    .catch(function () {});
})();
