(function () {
  var MESSAGES = {
    zh: {
      pageTitle: "Gemini ACP — 让 Orca 直接驱动你的 macOS 桌面端 Gemini",
      brand: "Gemini ACP",
      navFlow: "工作原理",
      navSteps: "使用步骤",
      navFeatures: "核心特性",
      navFaq: "常见问题",
      heroEyebrow: "macOS · Apple Silicon · 配置完即可退出",
      heroTitle: "让 Orca 直接驱动你的 macOS 桌面端 Gemini",
      heroSub: "本地桥接、免审批本地 MCP 工具与人工操作自动暂停让权——四步完成配置，日常按需拉起零后台常驻。",
      downloadBtn: "下载 macOS 安装包 (DMG)",
      githubBtn: "查看源码与文档",
      heroMeta: "macOS 15+ · 简体中文 / English · 免费开源",
      nodeOrcaSub: "客户端发起任务",
      dirPrompt: "指令派发",
      nodeBridgeSub: "本地协议桥接与调度",
      dirBridge: "双向流式回传",
      nodeGeminiSub: "macOS 原生桌面端",
      dirReply: "后台执行与回复",
      cap1Name: "本地桥接直连",
      cap1Desc: "零抢焦点调度 · 完整流式回包",
      cap2Name: "免审批本地 MCP",
      cap2Desc: "127.0.0.1 本地工具 · 绕开沙盒免弹窗",
      cap3Name: "人工接管自动暂停",
      cap3Desc: "键鼠活动即时让权 · 浮条提示平滑恢复",
      cap4Name: "后台长任务管理",
      cap4Desc: "超时自动转后台落盘 · 支持交互与终止",
      phase0Tag: "01 / 指令派发",
      phase0Desc: "Orca 通过本地桥接将任务派发至 macOS Gemini 桌面端，默认零抢焦点，不打断当前工作。",
      phase1Tag: "02 / 免审批本地 MCP",
      phase1Desc: "内置 127.0.0.1 本地 MCP 服务绕开应用沙盒，读写业务目录与执行命令免反复弹窗授权。",
      phase2Tag: "03 / 人工接管让权",
      phase2Desc: "检测到你在 Gemini 窗口主动操作键鼠时自动暂停自动化并弹出状态浮条，空闲后平滑恢复。",
      phase3Tag: "04 / 长任务与回传",
      phase3Desc: "耗时命令自动转入后台落盘日志并支持交互终止，完整 Markdown 结果沿桥接实时回传至 Orca。",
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
      faq1A: "当前安装包使用本地签名，未经 Apple 公证。确认信任后，可在终端执行 /usr/bin/xattr -dr com.apple.quarantine \"/Applications/Gemini ACP.app\" 再打开。",
      faq2Q: "关闭配置工具后，Orca 还能继续使用 Gemini 吗？",
      faq2A: "可以。配置工具只负责初始设置与状态检查，配置完成后可随时完全退出，不影响 Orca 正常对话。",
      footerNote: "Gemini ACP · macOS 桌面端配置与接入助手"
    },
    en: {
      pageTitle: "Gemini ACP — Drive macOS Gemini Desktop Directly from Orca",
      brand: "Gemini ACP",
      navFlow: "How It Works",
      navSteps: "Setup",
      navFeatures: "Features",
      navFaq: "FAQ",
      heroEyebrow: "macOS · Apple Silicon · Safe to Quit After Setup",
      heroTitle: "Drive macOS Gemini Desktop Directly from Orca",
      heroSub: "Local bridge, zero-prompt local MCP tools, and automatic pause on manual takeover—4 guided steps, zero background residency.",
      downloadBtn: "Download for macOS (DMG)",
      githubBtn: "Source & Docs",
      heroMeta: "macOS 15+ · English & Simplified Chinese · Open Source",
      nodeOrcaSub: "Dispatches agent turns",
      dirPrompt: "Prompt Dispatch",
      nodeBridgeSub: "Local protocol bridge & lock",
      dirBridge: "Streaming Relay",
      nodeGeminiSub: "Native macOS desktop app",
      dirReply: "Background Execution",
      cap1Name: "Direct Local Bridge",
      cap1Desc: "Zero focus stealing · Streaming replies",
      cap2Name: "Zero-Prompt Local MCP",
      cap2Desc: "127.0.0.1 local tools · Bypasses sandbox",
      cap3Name: "Auto-Pause Takeover",
      cap3Desc: "Yields on manual input · Smooth auto-resume",
      cap4Name: "Background Long Tasks",
      cap4Desc: "Auto-backgrounds slow shells · Live log tail",
      phase0Tag: "01 / Prompt Dispatch",
      phase0Desc: "Orca sends tasks through the local bridge to macOS Gemini.app without stealing window focus.",
      phase1Tag: "02 / Zero-Prompt Local MCP",
      phase1Desc: "The built-in 127.0.0.1 local MCP bypasses the app sandbox so reading and running commands need no repeated folder popups.",
      phase2Tag: "03 / Manual Takeover Yield",
      phase2Desc: "Touching your mouse or keyboard in Gemini automatically pauses automation with a status bar and resumes once idle.",
      phase3Tag: "04 / Long Tasks & Return",
      phase3Desc: "Long-running commands move cleanly to background logs with interactive control while complete replies stream back to Orca.",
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
      faq1A: "The release bundle uses ad-hoc signing without Apple notarization. After verifying you trust the release, run: /usr/bin/xattr -dr com.apple.quarantine \"/Applications/Gemini ACP.app\"",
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
  var activePhase = 0;
  var cycleTimer = null;

  function updatePhaseUI() {
    var dict = MESSAGES[currentLang] || MESSAGES.zh;
    var stage = document.getElementById("flowStage");
    if (stage) stage.setAttribute("data-phase", String(activePhase));

    var pills = document.querySelectorAll(".cap-pill");
    for (var i = 0; i < pills.length; i++) {
      pills[i].classList.toggle("active", i === activePhase);
    }

    var tagEl = document.getElementById("phaseTag");
    var descEl = document.getElementById("phaseDesc");
    if (tagEl) tagEl.textContent = dict["phase" + activePhase + "Tag"] || "";
    if (descEl) descEl.textContent = dict["phase" + activePhase + "Desc"] || "";
  }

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
    updatePhaseUI();
  }

  var toggleBtn = document.getElementById("langToggle");
  if (toggleBtn) {
    toggleBtn.addEventListener("click", function () {
      applyLang(currentLang === "zh" ? "en" : "zh");
    });
  }

  var pills = document.querySelectorAll(".cap-pill");
  for (var p = 0; p < pills.length; p++) {
    (function (idx) {
      pills[idx].addEventListener("click", function () {
        activePhase = idx;
        updatePhaseUI();
        restartCycle();
      });
    })(p);
  }

  function restartCycle() {
    if (cycleTimer) clearInterval(cycleTimer);
    var reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reduced) return;
    cycleTimer = setInterval(function () {
      activePhase = (activePhase + 1) % 4;
      updatePhaseUI();
    }, 3400);
  }

  applyLang(currentLang);
  restartCycle();

  fetch("downloads.json")
    .then(function (r) { return r.ok ? r.json() : null; })
    .then(function (meta) {
      if (!meta || !meta.releaseUrl) return;
      var btn = document.getElementById("downloadDmg");
      if (btn) btn.href = meta.releaseUrl;
    })
    .catch(function () {});
})();
