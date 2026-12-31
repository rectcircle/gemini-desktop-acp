(function () {
  var MESSAGES = {
    zh: {
      pageTitle: "Gemini ACP — Antigravity 用完，Gemini 继续。",
      brand: "Gemini ACP",
      navFlow: "场景演示",
      navSteps: "使用步骤",
      navFeatures: "核心特性",
      navDownload: "下载",
      navFaq: "常见问题",
      heroEyebrow: "macOS · Apple Silicon · 配置完即可退出",
      heroTitle: "Antigravity 用完，Gemini 继续。",
      heroSub: "通过 Orca 等支持 ACP 协议的多 Agent 平台直接驱动 macOS 桌面端 Gemini，在一个工作台无缝续用你的 Gemini 额度。",
      heroDownloadCta: "下载与安装",
      heroGuideCta: "查看 4 步配置",
      downloadBtn: "下载 macOS 安装包 (DMG)",
      githubBtn: "查看源码与文档",
      heroMeta: "macOS 15+ · 简体中文 / English · 免费开源",
      chipL1: "L1 · 前台顶层",
      chipL2: "L2 · 协议适配器",
      chipL3: "L3 · 后台底层",
      chipL4: "L4 · 本地工具",
      orcaFgTag: "前台焦点",
      orcaNewChat: "新建会话",
      orcaChats: "会话",
      orcaJustNow: "刚刚",
      orcaPickAgent: "选择 Agent",
      orcaSelectedAgent: "Gemini · ACP",
      orcaConnected: "已连接",
      orcaEmptyHint: "点击新建会话并选择 Gemini",
      orcaReadyHint: "已新建 Gemini 会话，输入指令开始...",
      orcaWaiting: "Gemini 正在后台执行，前台不受打扰...",
      orcaPlaceholder: "给 Gemini 发送消息...",
      replySynced: "已回传",
      demoPrompt: "检查当前项目的单元测试并汇总结果",
      demoReplySummary: "全部 13 个测试包通过，零失败，核心桥接与配置模块状态正常。",
      bridgeIdle: "按需拉起",
      bridgeForward: "ACP → AX",
      bridgeAX: "无障碍驱动中",
      bridgeReturn: "← 回传结果",
      mcpDesc: "绕过沙盒限制，本地读写与命令执行免弹窗。",
      geminiBgTag: "始终后台 · 零抢焦点",
      overlayTitle: "自动化执行中 · 如需操作请先暂停",
      overlayYield: "暂停接管",
      geminiIdleText: "macOS 原生桌面端在后台待命",
      geminiInputHint: "Ask Gemini...",
      toolZeroPrompt: "免审批",
      toolRunning: "执行中...",
      toolPassed: "13/13 PASS",
      step0Label: "Orca 发起对话",
      step1Label: "ACP 协议桥接",
      step2Label: "后台无障碍与遮罩",
      step3Label: "调用 Local MCP",
      step4Label: "执行完成",
      stepsTitle: "四步完成配置，用完即走",
      stepsSub: "全程图形界面引导，无需手动编辑配置文件。",
      wiz1Title: "授予辅助功能权限",
      wiz1Desc: "在系统设置中勾选 Gemini ACP，允许助手组件通过 macOS 无障碍在后台代为收发对话。",
      wiz1Btn: "打开系统设置授权",
      wiz1Pending: "待授权",
      wiz1Done: "已授权",
      wiz2Title: "确认 Gemini 应用已打开",
      wiz2Desc: "自动检测本机 macOS Gemini 桌面端运行与登录状态，未启动时支持一键打开。",
      wiz2Btn: "一键检测并打开",
      wiz2Pending: "待检测",
      wiz2Done: "Gemini 已在运行",
      wiz3Title: "启用完全访问 MCP 工具",
      wiz3Desc: "写入内置 127.0.0.1 本地 MCP 配置，读写代码与执行命令不再反复弹目录授权。",
      wiz3Btn: "启用并写入配置",
      wiz3Pending: "未启用",
      wiz3Done: "已写入配置",
      wiz4Title: "配置 Orca 接入",
      wiz4Desc: "自动将 Gemini ACP 注册为 Orca 的本地自定义 Agent，无需手动编辑 JSON。",
      wiz4Btn: "一键接入 Orca",
      wiz4Pending: "未接入",
      wiz4Done: "已接入 (gemini)",
      wizDoneText: "全部 4 步已完成，当前环境已就绪，完成后可随时完全退出本工具。",
      wizDoneCta: "前往聊天测试体验",
      wizReadyTag: "已就绪",
      wvSettingsTitle: "系统设置 · 辅助功能",
      wvDragHint: "按住此处拖入系统设置「辅助功能」列表",
      wvGemOpened: "已运行 · 已登录",
      wvGemWelcome: "你好，有什么可以帮你？",
      wvChatTitle: "聊天测试",
      wvChatTesting: "发送中",
      wvChatTested: "已回复",
      wvNewChat: "+ 新建对话",
      wvChatSession: "测试会话",
      wvChatPrompt: "你好，确认一下本地连接是否正常",
      wvChatWaiting: "等待 Gemini 回复...",
      wvChatReplyText: "连接正常，Gemini 桌面端与本地 MCP 工具均已就绪，现在可以退出配置工具并在 Orca 中使用。",
      wvSendBtn: "发送",
      featuresTitle: "为日常高频工作流打磨",
      feat1Title: "配置完即可退出，不占后台",
      feat1Desc: "配置工具只在首次配置或调整偏好时打开，日常对话由客户端按需拉起，零后台常驻。",
      feat2Title: "支持对话续聊，避免上下文丢失",
      feat2Desc: "会话 ID 与 Gemini 历史对话自动绑定，多轮追问无缝续接，无需反复重述上下文。",
      feat3Title: "内置免审批工具，不打断心流",
      feat3Desc: "内置 127.0.0.1 本地 MCP 服务，读写代码与执行命令免去频繁人工弹窗审批。",
      feat4Title: "受控遮罩与一键暂停接管",
      feat4Desc: "自动化执行时覆盖防误触保护层，随时可点「暂停接管」安全切回人工操作。",
      fzConfigQuit: "配置完成后按 ⌘Q 退出",
      fzResidentLabel: "后台常驻进程",
      fzMemLabel: "空闲内存占用",
      fzOnDemandTag: "按需拉起 · 用完即退",
      frBound: "同一对话续聊",
      frT1Q: "帮我排查 package-release.sh 的签名配置",
      frT1A: "已定位第 42 行 Bundle ID 仍为旧值，需要直接替换吗？",
      frTimeGap: "2 小时后 · 重新打开同一会话",
      frT2Q: "把刚才那处直接改好并跑打包验证",
      frT2A: "已续接上文修改完成，codesign 严格校验通过（上下文零丢失）。",
      fmUserQ: "重构 config-ui 路由并运行全部单元测试",
      fmReplyA: "重构与测试已全部自动完成，全程无需手动点击目录或命令审批弹窗。",
      fmZeroBadge: "0 次弹窗 · 心流不断",
      fvModeControlled: "受控保护层",
      fvPillText: "自动化执行中 · 如需操作请先暂停",
      fvCap1: "防误触拦截保护",
      fvCap2: "一键暂停让权",
      fvCap3: "随时手动恢复",
      dlTitle: "下载与安装",
      dlSub: "按操作系统选择安装方式，macOS 推荐通过 Homebrew 一键安装与升级。",
      dlWinSoonTag: "即将到来",
      dlBrewRec: "推荐",
      dlBrewTitle: "Homebrew 一键安装",
      dlBrewDesc: "依次执行以下三条命令完成安装。当前发布包采用 ad-hoc 签名（未经 Apple 公证），确认信任后再执行第三条移除应用隔离标记。",
      dlCopyBtn: "复制",
      dlCopiedBtn: "已复制",
      dlBrewFoot: "后续升级：brew upgrade --cask rectcircle/gemini-desktop-acp/gemini-acp && /usr/bin/xattr -dr com.apple.quarantine \"/Applications/Gemini ACP.app\"",
      dlDirectTitle: "直接下载安装包",
      dlDirectDesc: "适用于 macOS 15+ (Apple Silicon / arm64)，下载后拖入「应用程序」即可。",
      dlTarBtn: "下载 tar.gz 压缩包",
      dlAllReleases: "查看 GitHub Releases 全部版本 →",
      dlTrustTitle: "签名说明与源码自行编译",
      dlTrustDesc: "维护者无 Apple 开发者账号，发布包使用 ad-hoc 签名；xattr 命令仅移除本应用的隔离标记，不会全局关闭 Gatekeeper。如不信任预编译包，请勿移除隔离标记，可直接阅读源码并本地编译安装：",
      dlTrustSourceBtn: "查看源码 ↗",
      dlWinTitle: "Windows 版本正在规划中",
      dlWinDesc: "当前优先完善 macOS 原生桌面端体验，Windows 自动化适配与安装包即将推出。欢迎关注仓库发布动态。",
      dlWinFollow: "关注 GitHub Releases",
      sponsorTitle: "支持开源维护",
      sponsorDesc: "自愿赞助，用于开发、测试和基础设施。软件继续免费开源。",
      supportAfdian: "用爱发电，支持 Gemini ACP",
      supportKofi: "Buy me a coffee",
      sponsorStar: "点亮 GitHub Star",
      faqTitle: "常见问题",
      faq1Q: "首次打开提示“无法验证开发者”怎么办？",
      faq1A: "维护者无 Apple 开发者账号，当前发布包使用 ad-hoc 本地签名且未经 Apple 公证。Homebrew 安装中已执行第三条命令的用户无需重复操作；手动安装 DMG 后，确认信任本项目再在终端执行 /usr/bin/xattr -dr com.apple.quarantine \"/Applications/Gemini ACP.app\"（仅作用于本应用，不关闭全局 Gatekeeper）。若不信任预编译包，可自行阅读源码并在本地编译安装。",
      faq2Q: "关闭配置工具后，Orca 还能继续使用 Gemini 吗？",
      faq2A: "可以。配置工具只负责初始设置与状态检查，配置完成后可随时完全退出，不影响 Orca 正常对话。",
      faq3Q: "为什么让 Gemini 直接分析某些 GitHub 仓库链接时会被拦截？",
      faq3A: "部分外部 URL 会触发 Gemini 桌面端自带的工具安全策略（POLICY_DECISION_DENY），请求在到达本地 MCP 之前即被客户端拦截。建议先在本机终端 git clone 到本地目录，再把本地路径发给 Gemini 分析。",
      footerNote: "Gemini ACP · Antigravity 用完，Gemini 继续。"
    },
    en: {
      pageTitle: "Gemini ACP — When Antigravity Runs Out, Gemini Keeps Going.",
      brand: "Gemini ACP",
      navFlow: "Live Demo",
      navSteps: "Setup",
      navFeatures: "Features",
      navDownload: "Download",
      navFaq: "FAQ",
      heroEyebrow: "macOS · Apple Silicon · Safe to Quit After Setup",
      heroTitle: "When Antigravity Runs Out, Gemini Keeps Going.",
      heroSub: "Drive macOS Gemini Desktop from Orca and any ACP-compatible multi-agent workspace—keep using your Gemini quota in one place.",
      heroDownloadCta: "Download & Install",
      heroGuideCta: "4-Step Setup",
      downloadBtn: "Download for macOS (DMG)",
      githubBtn: "Source & Docs",
      heroMeta: "macOS 15+ · English & Simplified Chinese · Open Source",
      chipL1: "L1 · Foreground Top",
      chipL2: "L2 · Protocol Adapter",
      chipL3: "L3 · Background Layer",
      chipL4: "L4 · Local Tools",
      orcaFgTag: "Foreground",
      orcaNewChat: "New Chat",
      orcaChats: "Chats",
      orcaJustNow: "Just now",
      orcaPickAgent: "Select Agent",
      orcaSelectedAgent: "Gemini · ACP",
      orcaConnected: "Connected",
      orcaEmptyHint: "Click New Chat and choose Gemini",
      orcaReadyHint: "New Gemini chat ready. Send a prompt...",
      orcaWaiting: "Gemini running in background—focus stays here...",
      orcaPlaceholder: "Message Gemini...",
      replySynced: "Synced",
      demoPrompt: "Run project unit tests and summarize results",
      demoReplySummary: "All 13 test packages passed with zero failures across bridge and config modules.",
      bridgeIdle: "On-demand",
      bridgeForward: "ACP → AX",
      bridgeAX: "AX Driving",
      bridgeReturn: "← Streaming",
      mcpDesc: "Bypasses app sandbox for zero-prompt file and shell tools.",
      geminiBgTag: "Background · No Focus",
      overlayTitle: "Automation active · Pause to take control",
      overlayYield: "Pause Takeover",
      geminiIdleText: "Native macOS Gemini standing by in background",
      geminiInputHint: "Ask Gemini...",
      toolZeroPrompt: "Zero-Prompt",
      toolRunning: "Running...",
      toolPassed: "13/13 PASS",
      step0Label: "Chat in Orca",
      step1Label: "ACP Bridge",
      step2Label: "Background AX & Mask",
      step3Label: "Local MCP Tools",
      step4Label: "Completed",
      stepsTitle: "Four Steps to Set Up, Then Quit",
      stepsSub: "Guided visual setup with no manual configuration files required.",
      wiz1Title: "Grant Accessibility Permission",
      wiz1Desc: "Enable Gemini ACP in macOS System Settings so the helper can drive Gemini in the background.",
      wiz1Btn: "Open System Settings",
      wiz1Pending: "Pending",
      wiz1Done: "Granted",
      wiz2Title: "Confirm Gemini App Is Open",
      wiz2Desc: "Detects whether macOS Gemini Desktop is running and signed in, with one-click launch.",
      wiz2Btn: "Check & Launch",
      wiz2Pending: "Checking",
      wiz2Done: "Gemini Running",
      wiz3Title: "Enable Full-Access Local MCP",
      wiz3Desc: "Writes the built-in 127.0.0.1 local MCP config for zero-prompt file and shell tools.",
      wiz3Btn: "Enable & Write Config",
      wiz3Pending: "Disabled",
      wiz3Done: "Config Written",
      wiz4Title: "Connect to Orca",
      wiz4Desc: "Registers Gemini ACP as a local custom agent in Orca automatically—no manual JSON editing.",
      wiz4Btn: "Connect Orca",
      wiz4Pending: "Not Connected",
      wiz4Done: "Connected (gemini)",
      wizDoneText: "All 4 steps complete. Your environment is ready—you can quit this tool anytime.",
      wizDoneCta: "Try Built-in Chat Test",
      wizReadyTag: "Ready",
      wvSettingsTitle: "System Settings · Accessibility",
      wvDragHint: "Drag here into the Accessibility list to grant",
      wvGemOpened: "Running · Signed In",
      wvGemWelcome: "Hello, how can I help you?",
      wvChatTitle: "Chat Test",
      wvChatTesting: "Sending",
      wvChatTested: "Replied",
      wvNewChat: "+ New Chat",
      wvChatSession: "Test Chat",
      wvChatPrompt: "Hi, please verify local connectivity",
      wvChatWaiting: "Waiting for Gemini...",
      wvChatReplyText: "Connected. Gemini Desktop and Local MCP are ready—you can quit this tool and use Orca.",
      wvSendBtn: "Send",
      featuresTitle: "Built for Daily Coding Workflows",
      feat1Title: "Quit After Setup, Zero Residency",
      feat1Desc: "Open Gemini ACP Config only when setting up or changing preferences. Clients launch the bridge on demand.",
      feat2Title: "Resume Conversations, Keep Context",
      feat2Desc: "Binds session IDs to existing Gemini chats so multi-turn follow-ups continue without losing context.",
      feat3Title: "Built-in Zero-Prompt Local Tools",
      feat3Desc: "Built-in 127.0.0.1 local MCP bypasses repetitive approval popups so your coding flow never breaks.",
      feat4Title: "Controlled Veil & Instant Pause",
      feat4Desc: "Protects Gemini during automation with a click-blocking veil and one-click Pause Takeover.",
      fzConfigQuit: "Press ⌘Q to quit after setup",
      fzResidentLabel: "Background Daemons",
      fzMemLabel: "Idle Memory Usage",
      fzOnDemandTag: "On-demand · Auto-exit",
      frBound: "Same Chat Resumed",
      frT1Q: "Check signing settings in package-release.sh",
      frT1A: "Found the old Bundle ID on line 42. Want me to update it?",
      frTimeGap: "2 hours later · Reopened same session",
      frT2Q: "Update that line and run packaging verification",
      frT2A: "Resumed prior context—updated and verified with codesign (zero context lost).",
      fmUserQ: "Refactor config-ui routes and run all unit tests",
      fmReplyA: "Refactoring and all tests completed automatically with zero approval popups.",
      fmZeroBadge: "0 Popups · Unbroken Flow",
      fvModeControlled: "Controlled Veil",
      fvPillText: "Automation active · Pause to take control",
      fvCap1: "Click-blocking protection",
      fvCap2: "One-click yield",
      fvCap3: "Manual resume anytime",
      dlTitle: "Download & Install",
      dlSub: "Choose your operating system. Homebrew is recommended on macOS for easy install and updates.",
      dlWinSoonTag: "Coming Soon",
      dlBrewRec: "Recommended",
      dlBrewTitle: "Install via Homebrew",
      dlBrewDesc: "Run these three commands in Terminal in order. Releases use ad-hoc signing (not notarized by Apple); run the third command only after confirming you trust the release.",
      dlCopyBtn: "Copy",
      dlCopiedBtn: "Copied",
      dlBrewFoot: "Upgrade anytime: brew upgrade --cask rectcircle/gemini-desktop-acp/gemini-acp && /usr/bin/xattr -dr com.apple.quarantine \"/Applications/Gemini ACP.app\"",
      dlDirectTitle: "Direct Installer",
      dlDirectDesc: "For macOS 15+ (Apple Silicon / arm64). Download and drag into Applications.",
      dlTarBtn: "Download tar.gz Archive",
      dlAllReleases: "View all releases on GitHub →",
      dlTrustTitle: "Signing Notice & Build From Source",
      dlTrustDesc: "The maintainer has no Apple Developer account; releases use ad-hoc signing. The xattr command removes quarantine only from Gemini ACP and does not disable Gatekeeper globally. If you do not trust prebuilt binaries, review the source and build locally:",
      dlTrustSourceBtn: "View Source ↗",
      dlWinTitle: "Windows Support Coming Soon",
      dlWinDesc: "We are polishing the native macOS experience first. Windows automation and installer support are on the roadmap.",
      dlWinFollow: "Follow GitHub Releases",
      sponsorTitle: "Support Open-Source Development",
      sponsorDesc: "Voluntary support funds development, testing, and infrastructure. Gemini ACP remains free and open source.",
      supportAfdian: "用爱发电，支持 Gemini ACP",
      supportKofi: "Buy me a coffee",
      sponsorStar: "Star on GitHub",
      faqTitle: "FAQ",
      faq1Q: "macOS says the developer cannot be verified on first launch?",
      faq1A: "The maintainer has no Apple Developer account; releases use ad-hoc signing without Apple notarization. Homebrew users who ran the third command do not need to repeat it. After a manual DMG install, run /usr/bin/xattr -dr com.apple.quarantine \"/Applications/Gemini ACP.app\" only if you trust this project (it does not disable Gatekeeper globally), or review the source and build locally.",
      faq2Q: "Can Orca still use Gemini after I quit Gemini ACP Config?",
      faq2A: "Yes. Gemini ACP Config is only for initial setup and diagnostics. Once configured, you can quit it completely.",
      faq3Q: "Why are some GitHub repository URLs blocked when sent to Gemini?",
      faq3A: "Certain external URLs trigger Gemini Desktop's built-in tool URL policy (POLICY_DECISION_DENY) before reaching Local MCP. Clone the repo locally in your terminal first, then pass the local directory path to Gemini.",
      footerNote: "Gemini ACP · When Antigravity Runs Out, Gemini Keeps Going."
    }
  };

  function detectLang() {
    var saved = localStorage.getItem("gemini_web_lang");
    if (saved === "zh" || saved === "en") return saved;
    return (navigator.language || "").toLowerCase().startsWith("zh") ? "zh" : "en";
  }

  var currentLang = detectLang();
  var reducedMotion = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  var STEP_DURATIONS = [4600, 2500, 3200, 2900, 3500];
  var currentStep = 0;
  var isPaused = false;
  var pageActive = !document.hidden && (typeof document.hasFocus !== "function" || document.hasFocus());
  var heroVisible = !("IntersectionObserver" in window);
  var heroHovering = false;
  var heroHoverPending = false;
  var subTimers = [];
  var stepTimer = null;
  var typingInterval = null;

  var el = {
    stage: document.getElementById("simStage"),
    winOrca: document.getElementById("winOrca"),
    winGemini: document.getElementById("winGemini"),
    orcaNewBtn: document.getElementById("orcaNewBtn"),
    orcaGeminiSession: document.getElementById("orcaGeminiSession"),
    orcaAgentPill: document.getElementById("orcaAgentPill"),
    orcaAgentLabel: document.getElementById("orcaAgentLabel"),
    orcaAgentMenu: document.getElementById("orcaAgentMenu"),
    orcaMenuGemini: document.getElementById("orcaMenuGemini"),
    orcaConnBadge: document.getElementById("orcaConnBadge"),
    orcaEmpty: document.getElementById("orcaEmpty"),
    orcaEmptyText: document.getElementById("orcaEmptyText"),
    orcaUserMsg: document.getElementById("orcaUserMsg"),
    orcaWaitingRow: document.getElementById("orcaWaitingRow"),
    orcaReplyMsg: document.getElementById("orcaReplyMsg"),
    orcaComposer: document.querySelector(".orca-composer"),
    orcaPlaceholder: document.getElementById("orcaPlaceholder"),
    orcaTypedText: document.getElementById("orcaTypedText"),
    orcaCaret: document.getElementById("orcaCaret"),
    orcaSendBtn: document.getElementById("orcaSendBtn"),
    cursor: document.getElementById("simCursor"),
    ripple: document.getElementById("cursorRipple"),
    bridgeCore: document.getElementById("bridgeCore"),
    bridgeStateText: document.getElementById("bridgeStateText"),
    bridgeDirBar: document.getElementById("bridgeDirBar"),
    mcpResTag: document.getElementById("mcpResTag"),
    geminiAxOverlay: document.getElementById("geminiAxOverlay"),
    geminiIdle: document.getElementById("geminiIdle"),
    geminiUserMsg: document.getElementById("geminiUserMsg"),
    geminiReplyWrap: document.getElementById("geminiReplyWrap"),
    geminiAnswer: document.getElementById("geminiAnswer"),
    geminiToolBadge: document.getElementById("geminiToolBadge"),
    geminiInputWrap: document.getElementById("geminiInputWrap"),
    geminiPlaceholder: document.getElementById("geminiPlaceholder"),
    geminiFilledText: document.getElementById("geminiFilledText"),
    geminiSendWrap: document.getElementById("geminiSendWrap"),
    playBtn: document.getElementById("simPlayBtn"),
    steps: document.querySelectorAll(".t-step"),
    layers: document.querySelectorAll(".stack-layer")
  };

  function dict() {
    return MESSAGES[currentLang] || MESSAGES.zh;
  }

  function clearTimers() {
    for (var i = 0; i < subTimers.length; i++) clearTimeout(subTimers[i]);
    subTimers = [];
    if (stepTimer) {
      clearTimeout(stepTimer);
      stepTimer = null;
    }
    if (typingInterval) {
      clearInterval(typingInterval);
      typingInterval = null;
    }
  }

  function scheduleSub(fn, ms) {
    if (reducedMotion) {
      fn();
      return;
    }
    subTimers.push(setTimeout(fn, ms));
  }

  function getLocalOffset(node, root) {
    var x = 0;
    var y = 0;
    var cur = node;
    while (cur && cur !== root) {
      x += cur.offsetLeft;
      y += cur.offsetTop;
      cur = cur.offsetParent;
    }
    return { x: x, y: y };
  }

  function moveCursorTo(targetEl, offsetX, offsetY) {
    if (!el.cursor || !el.winOrca || !targetEl) return;
    var pos = getLocalOffset(targetEl, el.winOrca);
    var x = pos.x + targetEl.offsetWidth * (offsetX != null ? offsetX : 0.5);
    var y = pos.y + targetEl.offsetHeight * (offsetY != null ? offsetY : 0.55);
    el.cursor.classList.add("visible");
    el.cursor.style.transform = "translate(" + Math.round(x) + "px, " + Math.round(y) + "px)";
  }

  function pulseClick() {
    if (!el.ripple || reducedMotion) return;
    el.ripple.classList.remove("click");
    void el.ripple.offsetWidth;
    el.ripple.classList.add("click");
  }

  function resetVisualState() {
    el.stage.setAttribute("data-ret", "0");
    el.winOrca.classList.remove("is-active");
    el.winGemini.classList.remove("is-active");
    el.orcaNewBtn.classList.remove("pressed");
    el.orcaGeminiSession.classList.remove("visible");
    el.orcaAgentPill.classList.remove("selected");
    el.orcaAgentLabel.textContent = dict().orcaPickAgent;
    el.orcaAgentMenu.classList.remove("open");
    el.orcaMenuGemini.classList.remove("hovered");
    el.orcaConnBadge.classList.remove("visible");
    el.orcaEmpty.classList.remove("hidden");
    el.orcaEmptyText.textContent = dict().orcaEmptyHint;
    el.orcaUserMsg.classList.remove("visible");
    el.orcaWaitingRow.classList.remove("visible");
    el.orcaReplyMsg.classList.remove("visible");
    el.orcaComposer.classList.remove("focused");
    el.orcaPlaceholder.classList.remove("hidden");
    el.orcaTypedText.textContent = "";
    el.orcaCaret.classList.remove("visible");
    el.orcaSendBtn.classList.remove("ready", "pressed");
    el.cursor.classList.remove("visible");

    el.bridgeCore.classList.remove("active");
    el.bridgeStateText.textContent = dict().bridgeIdle;
    el.bridgeDirBar.classList.remove("fwd", "rev");

    el.geminiAxOverlay.classList.remove("visible");
    el.geminiIdle.classList.remove("hidden");
    el.geminiUserMsg.classList.remove("visible");
    el.geminiReplyWrap.classList.remove("visible", "thinking");
    if (el.geminiAnswer) el.geminiAnswer.classList.remove("visible");
    el.geminiToolBadge.textContent = dict().toolZeroPrompt;
    el.geminiInputWrap.classList.remove("ax-focus");
    el.geminiPlaceholder.classList.remove("hidden");
    el.geminiFilledText.classList.remove("visible");
    el.geminiSendWrap.classList.remove("ax-focus");
    el.mcpResTag.textContent = "RUN";
  }

  function applyStepBase(step) {
    var d = dict();
    resetVisualState();

    if (step >= 1) {
      el.orcaGeminiSession.classList.add("visible");
      el.orcaAgentPill.classList.add("selected");
      el.orcaAgentLabel.textContent = d.orcaSelectedAgent;
      el.orcaConnBadge.classList.add("visible");
      el.orcaEmpty.classList.add("hidden");
      el.orcaUserMsg.classList.add("visible");
      el.orcaWaitingRow.classList.add("visible");
    }
    if (step >= 3) {
      el.geminiIdle.classList.add("hidden");
      el.geminiUserMsg.classList.add("visible");
      el.geminiReplyWrap.classList.add("visible");
    }
    if (step >= 4) {
      el.geminiToolBadge.textContent = d.toolPassed;
      if (el.geminiAnswer) el.geminiAnswer.classList.add("visible");
      el.mcpResTag.textContent = "13/13 PASS";
    }
  }

  function updateTimeline(step) {
    if (el.stage) {
      el.stage.setAttribute("data-step", String(step));
      el.stage.style.setProperty("--step-dur", STEP_DURATIONS[step] + "ms");
    }
    for (var i = 0; i < el.steps.length; i++) {
      var btn = el.steps[i];
      btn.classList.remove("active", "done");
      if (i < step) btn.classList.add("done");
      if (i === step) {
        var fill = btn.querySelector(".t-fill");
        if (fill) {
          fill.style.animation = "none";
          void fill.offsetWidth;
          fill.style.animation = "";
        }
        btn.classList.add("active");
        if (timelineStepsEl && window.innerWidth <= 1020) {
          var targetLeft = btn.offsetLeft - (timelineStepsEl.clientWidth - btn.offsetWidth) / 2;
          timelineStepsEl.scrollTo({ left: Math.max(0, targetLeft), behavior: staticMode ? "auto" : "smooth" });
        }
      }
    }
  }

  function runStep(step) {
    clearTimers();
    currentStep = step;
    var d = dict();
    applyStepBase(step);
    updateTimeline(step);

    if (step === 0) {
      // Combined Step 01: Pick Gemini + Create Chat + Type & Send Message in Orca
      el.winOrca.classList.add("is-active");
      scheduleSub(function () {
        moveCursorTo(el.orcaNewBtn, 0.5, 0.55);
      }, 150);
      scheduleSub(function () {
        pulseClick();
        el.orcaNewBtn.classList.add("pressed");
      }, 550);
      scheduleSub(function () {
        el.orcaNewBtn.classList.remove("pressed");
        el.orcaAgentMenu.classList.add("open");
        moveCursorTo(el.orcaAgentPill, 0.55, 0.65);
      }, 780);
      scheduleSub(function () {
        moveCursorTo(el.orcaMenuGemini, 0.52, 0.55);
        el.orcaMenuGemini.classList.add("hovered");
      }, 1150);
      scheduleSub(function () {
        pulseClick();
        el.orcaAgentMenu.classList.remove("open");
        el.orcaMenuGemini.classList.remove("hovered");
        el.orcaAgentPill.classList.add("selected");
        el.orcaAgentLabel.textContent = d.orcaSelectedAgent;
        el.orcaGeminiSession.classList.add("visible");
        el.orcaConnBadge.classList.add("visible");
        el.orcaEmptyText.textContent = d.orcaReadyHint;
        moveCursorTo(el.orcaComposer, 0.35, 0.5);
      }, 1650);
      scheduleSub(function () {
        pulseClick();
        el.orcaComposer.classList.add("focused");
        el.orcaPlaceholder.classList.add("hidden");
        el.orcaCaret.classList.add("visible");
        var text = d.demoPrompt;
        if (reducedMotion) {
          el.orcaTypedText.textContent = text;
          el.orcaSendBtn.classList.add("ready");
        } else {
          var idx = 0;
          typingInterval = setInterval(function () {
            idx += 1;
            el.orcaTypedText.textContent = text.slice(0, idx);
            if (idx >= text.length) {
              clearInterval(typingInterval);
              typingInterval = null;
              el.orcaSendBtn.classList.add("ready");
            }
          }, Math.max(22, Math.floor(950 / Math.max(text.length, 1))));
        }
      }, 2150);
      scheduleSub(function () {
        moveCursorTo(el.orcaSendBtn, 0.5, 0.5);
      }, 3350);
      scheduleSub(function () {
        pulseClick();
        el.orcaSendBtn.classList.add("pressed");
      }, 3800);
      scheduleSub(function () {
        el.orcaSendBtn.classList.remove("pressed", "ready");
        el.orcaComposer.classList.remove("focused");
        el.orcaCaret.classList.remove("visible");
        el.orcaTypedText.textContent = "";
        el.orcaPlaceholder.classList.remove("hidden");
        el.orcaEmpty.classList.add("hidden");
        el.orcaUserMsg.classList.add("visible");
        el.orcaWaitingRow.classList.add("visible");
      }, 4000);
    } else if (step === 1) {
      // Step 02: Slide open 1 -> L2 ACP Adapter
      el.bridgeCore.classList.add("active");
      el.bridgeStateText.textContent = d.bridgeForward;
      el.bridgeDirBar.classList.add("fwd");
    } else if (step === 2) {
      // Step 03: Slide open 2 -> L3 Background Gemini + Overlay Mask + AX Input
      el.bridgeCore.classList.add("active");
      el.bridgeStateText.textContent = d.bridgeAX;
      el.bridgeDirBar.classList.add("fwd");
      el.winGemini.classList.add("is-active");
      el.geminiAxOverlay.classList.add("visible");

      scheduleSub(function () {
        el.geminiInputWrap.classList.add("ax-focus");
        el.geminiPlaceholder.classList.add("hidden");
        el.geminiFilledText.classList.add("visible");
      }, 350);
      scheduleSub(function () {
        el.geminiInputWrap.classList.remove("ax-focus");
        el.geminiSendWrap.classList.add("ax-focus");
      }, 1250);
      scheduleSub(function () {
        el.geminiSendWrap.classList.remove("ax-focus");
        el.geminiPlaceholder.classList.remove("hidden");
        el.geminiFilledText.classList.remove("visible");
        el.geminiIdle.classList.add("hidden");
        el.geminiUserMsg.classList.add("visible");
      }, 1850);
    } else if (step === 3) {
      // Step 04: Full spread -> L4 Local MCP runs first, THEN updates Gemini badge & answer
      el.bridgeCore.classList.add("active");
      el.bridgeStateText.textContent = d.bridgeAX;
      el.winGemini.classList.add("is-active");
      el.geminiAxOverlay.classList.add("visible");
      el.geminiReplyWrap.classList.add("thinking");
      el.geminiToolBadge.textContent = d.toolRunning;
      el.mcpResTag.textContent = "RUN...";

      scheduleSub(function () {
        el.geminiReplyWrap.classList.remove("thinking");
        el.geminiToolBadge.textContent = d.toolPassed;
        if (el.geminiAnswer) el.geminiAnswer.classList.add("visible");
        el.mcpResTag.textContent = "13/13 PASS";
      }, 1350);
    } else if (step === 4) {
      // Step 05 (Completed): Symmetric Reverse Retract (MCP tucks behind Gemini -> ACP reverse -> Orca centered)
      el.bridgeCore.classList.add("active");
      el.bridgeStateText.textContent = d.bridgeReturn;
      el.bridgeDirBar.classList.add("rev");
      el.stage.setAttribute("data-ret", "1");

      scheduleSub(function () {
        el.stage.setAttribute("data-ret", "2");
      }, 650);

      scheduleSub(function () {
        el.stage.setAttribute("data-ret", "3");
        el.winOrca.classList.add("is-active");
        el.orcaWaitingRow.classList.remove("visible");
        el.orcaReplyMsg.classList.add("visible");
      }, 1500);
    }

    if (!isPaused && !reducedMotion && heroVisible && pageActive) {
      stepTimer = setTimeout(function () {
        if (step >= 4) {
          // Stop automatically after completing the final step; click Play to replay
          isPaused = true;
          if (el.playBtn) el.playBtn.classList.add("is-paused");
          if (el.stage) el.stage.classList.add("paused");
          return;
        }
        if (heroHovering) {
          // Finish current step, then pause until mouse leaves
          heroHoverPending = true;
          if (el.stage) el.stage.classList.add("paused");
          return;
        }
        runStep(step + 1);
      }, STEP_DURATIONS[step]);
    } else if ((!heroVisible || !pageActive) && el.stage) {
      el.stage.classList.add("paused");
    }
  }

  function applyLang(lang) {
    currentLang = lang;
    localStorage.setItem("gemini_web_lang", lang);
    document.documentElement.lang = lang === "zh" ? "zh-CN" : "en";
    var d = dict();
    document.title = d.pageTitle;
    var nodes = document.querySelectorAll("[data-i18n]");
    for (var i = 0; i < nodes.length; i++) {
      var key = nodes[i].getAttribute("data-i18n");
      if (d[key]) nodes[i].textContent = d[key];
    }
    var toggle = document.getElementById("langToggle");
    if (toggle) toggle.textContent = lang === "zh" ? "EN" : "中文";
    runStep(currentStep);
  }

  var toggleBtn = document.getElementById("langToggle");
  if (toggleBtn) {
    toggleBtn.addEventListener("click", function () {
      applyLang(currentLang === "zh" ? "en" : "zh");
    });
  }

  if (el.playBtn) {
    el.playBtn.addEventListener("click", function () {
      if (isPaused) {
        isPaused = false;
        heroHoverPending = false;
        el.playBtn.classList.remove("is-paused");
        el.stage.classList.remove("paused");
        runStep(currentStep >= 4 ? 0 : currentStep);
      } else {
        isPaused = true;
        heroHoverPending = false;
        el.playBtn.classList.add("is-paused");
        el.stage.classList.add("paused");
        clearTimers();
      }
    });
  }

  var timelineStepsEl = document.querySelector(".timeline-steps");
  if (timelineStepsEl) {
    timelineStepsEl.addEventListener("mouseenter", function () {
      heroHovering = true;
    });
    timelineStepsEl.addEventListener("mouseleave", function () {
      heroHovering = false;
      if (heroHoverPending && !isPaused && !reducedMotion && heroVisible && pageActive && currentStep < 4) {
        heroHoverPending = false;
        el.stage.classList.remove("paused");
        runStep(currentStep + 1);
      }
    });
  }

  for (var s = 0; s < el.steps.length; s++) {
    (function (idx) {
      el.steps[idx].addEventListener("click", function () {
        runStep(idx);
      });
    })(s);
  }

  for (var c = 0; c < el.layers.length; c++) {
    (function (layer) {
      layer.addEventListener("click", function () {
        var jump = parseInt(layer.getAttribute("data-jump"), 10);
        if (!isNaN(jump)) runStep(jump);
      });
    })(el.layers[c]);
  }

  var initStep = 0;
  var staticMode = false;
  var initRet = null;
  try {
    var qs = new URLSearchParams(window.location.search);
    var sp = parseInt(qs.get("step"), 10);
    if (!isNaN(sp) && sp >= 0 && sp <= 4) initStep = sp;
    var rt = qs.get("ret");
    if (rt === "1" || rt === "2" || rt === "3") initRet = rt;
    if (qs.get("static") === "1") {
      staticMode = true;
      reducedMotion = true;
      isPaused = true;
    }
  } catch (e) {}
  currentStep = initStep;

  if (staticMode) {
    document.body.classList.add("no-anim");
    document.documentElement.style.scrollBehavior = "auto";
    if (window.location.hash) {
      var hashTarget = document.querySelector(window.location.hash);
      if (hashTarget) {
        requestAnimationFrame(function () {
          hashTarget.scrollIntoView({ behavior: "auto", block: "start" });
        });
      }
    }
  }
  if (el.stage) el.stage.classList.add("no-anim");
  applyLang(currentLang);
  if (initRet && el.stage) {
    el.stage.setAttribute("data-ret", initRet);
  }
  if (!staticMode && el.stage) {
    requestAnimationFrame(function () {
      requestAnimationFrame(function () {
        el.stage.classList.remove("no-anim");
      });
    });
  }

  // =========================================================
  // REAL CONFIG UI 4-STEP SPLIT-PANE WIZARD ANIMATION
  // (Play once & stop; hover finishes current step then pauses; click Play to replay)
  // =========================================================
  var wizWindow = document.getElementById("wizWindow");
  var wizRows = document.querySelectorAll(".wiz-row");
  var wizVis = document.querySelectorAll(".wiz-vis");
  var wizBanner = document.getElementById("wizDoneBanner");
  var wizProgress = document.getElementById("wizProgressText");
  var wizChatTestBtn = document.getElementById("wizChatTestBtn");
  var wizPlayBtn = document.getElementById("wizPlayBtn");
  var wvChatUser = document.getElementById("wvChatUser");
  var wvChatWait = document.getElementById("wvChatWait");
  var wvChatReply = document.getElementById("wvChatReply");
  var wvChatStatus = document.getElementById("wvChatStatus");
  var initWiz = reducedMotion || staticMode ? 4 : 0;
  try {
    var wzp = parseInt(new URLSearchParams(window.location.search).get("wiz"), 10);
    if (!isNaN(wzp) && wzp >= 0 && wzp <= 4) initWiz = wzp;
  } catch (e) {}
  var wizStep = initWiz;
  var wizPaused = reducedMotion || staticMode;
  var wizVisible = !("IntersectionObserver" in window);
  var wizHovering = false;
  var wizHoverPending = false;
  var wizTimer = null;
  var wizSubTimers = [];

  function clearWizSubTimers() {
    for (var i = 0; i < wizSubTimers.length; i++) clearTimeout(wizSubTimers[i]);
    wizSubTimers = [];
  }

  function runWizChatTestSim() {
    clearWizSubTimers();
    var d = dict();
    if (!wvChatUser || !wvChatWait || !wvChatReply || !wvChatStatus) return;
    wvChatUser.classList.remove("show");
    wvChatWait.classList.remove("show");
    wvChatReply.classList.remove("show");
    wvChatStatus.classList.remove("ok");
    wvChatStatus.textContent = d.wvChatTesting;

    if (reducedMotion || staticMode) {
      wvChatUser.classList.add("show");
      wvChatReply.classList.add("show");
      wvChatStatus.classList.add("ok");
      wvChatStatus.textContent = d.wvChatTested;
      return;
    }

    if (wizChatTestBtn) {
      wizChatTestBtn.classList.add("clicking");
      wizSubTimers.push(setTimeout(function () {
        wizChatTestBtn.classList.remove("clicking");
      }, 280));
    }
    wizSubTimers.push(setTimeout(function () {
      wvChatUser.classList.add("show");
    }, 320));
    wizSubTimers.push(setTimeout(function () {
      wvChatWait.classList.add("show");
    }, 760));
    wizSubTimers.push(setTimeout(function () {
      wvChatWait.classList.remove("show");
      wvChatReply.classList.add("show");
      wvChatStatus.classList.add("ok");
      wvChatStatus.textContent = dict().wvChatTested;
    }, 1850));
  }

  function renderWizard(step) {
    clearWizSubTimers();
    wizStep = step;
    if (wizWindow) wizWindow.setAttribute("data-wstep", String(step));
    var d = dict();
    var doneKeys = ["wiz1Done", "wiz2Done", "wiz3Done", "wiz4Done"];
    var pendKeys = ["wiz1Pending", "wiz2Pending", "wiz3Pending", "wiz4Pending"];

    for (var i = 0; i < wizRows.length; i++) {
      var row = wizRows[i];
      var badge = document.getElementById("wizBadge" + i);
      var isDone = i < step;
      var isActive = i === step && step < 4;

      row.classList.toggle("is-done", isDone);
      row.classList.toggle("is-active", isActive);
      if (badge) badge.textContent = isDone ? d[doneKeys[i]] : d[pendKeys[i]];
    }

    for (var v = 0; v < wizVis.length; v++) {
      wizVis[v].classList.toggle("active", v === step);
    }

    if (wizBanner) wizBanner.classList.toggle("ready", step >= 4);
    if (wizProgress) {
      wizProgress.classList.toggle("ready", step >= 4);
      wizProgress.textContent = step >= 4 ? d.wizReadyTag : (step + " / 4");
    }
    if (wizPlayBtn) wizPlayBtn.classList.toggle("is-paused", wizPaused || step >= 4);
    if (step === 4) runWizChatTestSim();
  }

  function scheduleWizard() {
    clearTimeout(wizTimer);
    if (wizPaused || reducedMotion || staticMode || !wizVisible || !pageActive) return;
    if (wizStep >= 4) {
      wizPaused = true;
      if (wizPlayBtn) wizPlayBtn.classList.add("is-paused");
      return;
    }
    wizTimer = setTimeout(function () {
      if (wizHovering) {
        wizHoverPending = true;
        return;
      }
      var next = wizStep + 1;
      renderWizard(next);
      if (next >= 4) {
        wizPaused = true;
        if (wizPlayBtn) wizPlayBtn.classList.add("is-paused");
      } else {
        scheduleWizard();
      }
    }, 2600);
  }

  for (var w = 0; w < wizRows.length; w++) {
    (function (idx) {
      wizRows[idx].addEventListener("click", function () {
        wizPaused = false;
        wizHoverPending = false;
        renderWizard(idx);
        scheduleWizard();
      });
    })(w);
  }

  if (wizChatTestBtn) {
    wizChatTestBtn.addEventListener("click", function () {
      clearTimeout(wizTimer);
      wizPaused = true;
      wizHoverPending = false;
      renderWizard(4);
    });
  }
  if (wizPlayBtn) {
    wizPlayBtn.addEventListener("click", function () {
      if (wizPaused || wizStep >= 4) {
        wizPaused = false;
        wizHoverPending = false;
        renderWizard(wizStep >= 4 ? 0 : wizStep);
        scheduleWizard();
      } else {
        wizPaused = true;
        wizHoverPending = false;
        clearTimeout(wizTimer);
        wizPlayBtn.classList.add("is-paused");
      }
    });
  }

  var wizLeft = document.querySelector(".wiz-left");
  if (wizLeft) {
    wizLeft.addEventListener("mouseenter", function () { wizHovering = true; });
    wizLeft.addEventListener("mouseleave", function () {
      wizHovering = false;
      if (wizHoverPending && !wizPaused && !reducedMotion && wizVisible && !document.hidden && wizStep < 4) {
        wizHoverPending = false;
        var next = wizStep + 1;
        renderWizard(next);
        if (next >= 4) {
          wizPaused = true;
          if (wizPlayBtn) wizPlayBtn.classList.add("is-paused");
        } else {
          scheduleWizard();
        }
      }
    });
  }

  if (toggleBtn) {
    toggleBtn.addEventListener("click", function () {
      renderWizard(wizStep);
    });
  }

  renderWizard(wizStep);
  scheduleWizard();

  // =========================================================
  // INTERACTIVE FEATURE SHOWCASE (LEFT LIST + RIGHT ANIMATIONS)
  // (Play once & stop; hover finishes current step then pauses; click Play to replay)
  // =========================================================
  var featShowcase = document.getElementById("featShowcase");
  var featItems = document.querySelectorAll(".feat-item");
  var featScenes = document.querySelectorAll(".feat-scene");
  var featPlayBtn = document.getElementById("featPlayBtn");
  var activeFeat = 0;
  var featPaused = reducedMotion || staticMode;
  var featVisible = !("IntersectionObserver" in window);
  var featHovering = false;
  var featHoverPending = false;
  var featTimer = null;

  function renderFeature(idx) {
    activeFeat = idx;
    if (featShowcase) featShowcase.setAttribute("data-feat", String(idx));
    for (var i = 0; i < featItems.length; i++) {
      var item = featItems[i];
      item.classList.remove("active");
      if (i === idx) {
        var fill = item.querySelector(".feat-fill");
        if (fill) {
          fill.style.animation = "none";
          void fill.offsetWidth;
          fill.style.animation = "";
        }
        item.classList.add("active");
      }
    }
    for (var j = 0; j < featScenes.length; j++) {
      featScenes[j].classList.toggle("active", j === idx);
    }
    if (featPlayBtn) featPlayBtn.classList.toggle("is-paused", featPaused);
    if (featShowcase) featShowcase.classList.toggle("paused", featPaused);
  }

  function scheduleFeature() {
    clearTimeout(featTimer);
    if (featPaused || reducedMotion || staticMode || !featVisible || !pageActive) return;
    featTimer = setTimeout(function () {
      if (activeFeat >= featItems.length - 1) {
        featPaused = true;
        if (featPlayBtn) featPlayBtn.classList.add("is-paused");
        if (featShowcase) featShowcase.classList.add("paused");
        return;
      }
      if (featHovering) {
        featHoverPending = true;
        if (featShowcase) featShowcase.classList.add("paused");
        return;
      }
      renderFeature(activeFeat + 1);
      scheduleFeature();
    }, 4200);
  }

  for (var f = 0; f < featItems.length; f++) {
    (function (idx) {
      featItems[idx].addEventListener("click", function () {
        featPaused = false;
        featHoverPending = false;
        renderFeature(idx);
        scheduleFeature();
      });
    })(f);
  }

  if (featPlayBtn) {
    featPlayBtn.addEventListener("click", function () {
      if (featPaused) {
        featPaused = false;
        featHoverPending = false;
        renderFeature(activeFeat >= featItems.length - 1 ? 0 : activeFeat);
        scheduleFeature();
      } else {
        featPaused = true;
        featHoverPending = false;
        clearTimeout(featTimer);
        featPlayBtn.classList.add("is-paused");
        if (featShowcase) featShowcase.classList.add("paused");
      }
    });
  }

  var featList = document.querySelector(".feat-list");
  if (featList) {
    featList.addEventListener("mouseenter", function () { featHovering = true; });
    featList.addEventListener("mouseleave", function () {
      featHovering = false;
      if (featHoverPending && !featPaused && !reducedMotion && featVisible && !document.hidden && activeFeat < featItems.length - 1) {
        featHoverPending = false;
        featShowcase.classList.remove("paused");
        renderFeature(activeFeat + 1);
        scheduleFeature();
      }
    });
  }

  var initFeat = 0;
  try {
    var fp = parseInt(new URLSearchParams(window.location.search).get("feat"), 10);
    if (!isNaN(fp) && fp >= 0 && fp <= 3) initFeat = fp;
  } catch (e) {}
  renderFeature(initFeat);
  scheduleFeature();

  // =========================================================
  // VIEWPORT VISIBILITY GATE: PLAY ONLY WHEN FULLY VISIBLE IN VIEWPORT
  // =========================================================
  if ("IntersectionObserver" in window && !reducedMotion && !staticMode) {
    var visObserver = new IntersectionObserver(function (entries) {
      for (var i = 0; i < entries.length; i++) {
        var entry = entries[i];
        var target = entry.target;
        var fitsViewport = entry.boundingClientRect.height <= window.innerHeight * 0.96;
        var isNarrow = window.innerWidth <= 860;
        var visible = fitsViewport
          ? entry.intersectionRatio >= (isNarrow ? 0.85 : 0.98)
          : entry.intersectionRatio >= (isNarrow ? 0.45 : 0.78);

        if (target === el.stage) {
          if (visible === heroVisible) continue;
          heroVisible = visible;
          if (!visible) {
            clearTimers();
            el.stage.classList.add("paused");
          } else if (!isPaused) {
            el.stage.classList.remove("paused");
            runStep(currentStep);
          }
        } else if (target === wizWindow) {
          if (visible === wizVisible) continue;
          wizVisible = visible;
          wizWindow.classList.toggle("is-visible", visible);
          if (!visible) {
            clearTimeout(wizTimer);
            clearWizSubTimers();
          } else if (!wizPaused && wizStep < 4) {
            renderWizard(wizStep);
            scheduleWizard();
          }
        } else if (target === featShowcase) {
          if (visible === featVisible) continue;
          featVisible = visible;
          if (!visible) {
            clearTimeout(featTimer);
            featShowcase.classList.add("paused");
          } else if (!featPaused) {
            featShowcase.classList.remove("paused");
            renderFeature(activeFeat);
            scheduleFeature();
          }
        }
      }
    }, { rootMargin: "-56px 0px 0px 0px", threshold: [0, 0.45, 0.78, 0.85, 0.99, 1.0] });

    if (el.stage) visObserver.observe(el.stage);
    if (wizWindow) visObserver.observe(wizWindow);
    if (featShowcase) visObserver.observe(featShowcase);
  }

  // Pause all animations on tab hide OR window blur (switching macOS apps); resume when active & visible
  if (!reducedMotion && !staticMode) {
    function setPageActive(active) {
      if (active === pageActive) return;
      pageActive = active;
      document.body.classList.toggle("page-inactive", !active);
      if (!active) {
        clearTimers();
        clearTimeout(wizTimer);
        clearWizSubTimers();
        clearTimeout(featTimer);
        if (el.stage) el.stage.classList.add("paused");
        if (featShowcase) featShowcase.classList.add("paused");
      } else {
        if (heroVisible && !isPaused && currentStep < 4) {
          if (el.stage) el.stage.classList.remove("paused");
          runStep(currentStep);
        }
        if (wizVisible && !wizPaused && wizStep < 4) {
          renderWizard(wizStep);
          scheduleWizard();
        }
        if (featVisible && !featPaused && activeFeat < featItems.length - 1) {
          if (featShowcase) featShowcase.classList.remove("paused");
          renderFeature(activeFeat);
          scheduleFeature();
        }
      }
    }

    document.body.classList.toggle("page-inactive", !pageActive);
    document.addEventListener("visibilitychange", function () {
      setPageActive(!document.hidden && (typeof document.hasFocus !== "function" || document.hasFocus()));
    });
    window.addEventListener("blur", function () { setPageActive(false); });
    window.addEventListener("focus", function () { setPageActive(!document.hidden); });
  }

  // =========================================================
  // PROPORTIONAL HERO STACK SCALER (PRESERVES PLAN B ANIMATION ON MOBILE/TABLET)
  // =========================================================
  var stackScaler = document.getElementById("stackScaler");
  var stackVp = document.getElementById("stackVp");
  function updateStackScale() {
    if (!stackScaler || !stackVp) return;
    var avail = stackScaler.clientWidth;
    if (!avail) return;
    var baseW = 1032;
    var baseH = 392;
    if (avail < baseW) {
      var s = avail / baseW;
      stackVp.style.width = baseW + "px";
      stackVp.style.transform = "scale(" + s.toFixed(4) + ")";
      stackScaler.style.height = Math.ceil(baseH * s) + "px";
    } else {
      stackVp.style.width = "";
      stackVp.style.transform = "";
      stackScaler.style.height = baseH + "px";
    }
  }
  updateStackScale();
  window.addEventListener("resize", updateStackScale);
  if ("ResizeObserver" in window && stackScaler) {
    new ResizeObserver(updateStackScale).observe(stackScaler);
  }

  // =========================================================
  // DOWNLOAD OS TABS & HOMEBREW COPY BUTTON
  // =========================================================
  var dlTabs = document.querySelectorAll(".dl-tab");
  var dlPanels = document.querySelectorAll(".dl-panel");
  for (var t = 0; t < dlTabs.length; t++) {
    (function (tab) {
      tab.addEventListener("click", function () {
        var targetOs = tab.getAttribute("data-os");
        for (var j = 0; j < dlTabs.length; j++) {
          var isMatch = dlTabs[j].getAttribute("data-os") === targetOs;
          dlTabs[j].classList.toggle("active", isMatch);
          dlTabs[j].setAttribute("aria-selected", isMatch ? "true" : "false");
        }
        for (var k = 0; k < dlPanels.length; k++) {
          dlPanels[k].classList.toggle("active", dlPanels[k].getAttribute("data-os-panel") === targetOs);
        }
      });
    })(dlTabs[t]);
  }

  var copyBrewBtn = document.getElementById("copyBrewBtn");
  var brewCmdText = document.getElementById("brewCmdText");
  var copyResetTimer = null;
  if (copyBrewBtn && brewCmdText) {
    copyBrewBtn.addEventListener("click", function () {
      var cmd = brewCmdText.textContent.trim();
      var markCopied = function () {
        copyBrewBtn.classList.add("copied");
        var span = copyBrewBtn.querySelector("span");
        if (span) span.textContent = dict().dlCopiedBtn;
        clearTimeout(copyResetTimer);
        copyResetTimer = setTimeout(function () {
          copyBrewBtn.classList.remove("copied");
          if (span) span.textContent = dict().dlCopyBtn;
        }, 1800);
      };
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(cmd).then(markCopied).catch(function () {});
      } else {
        try {
          var ta = document.createElement("textarea");
          ta.value = cmd;
          ta.style.position = "fixed";
          ta.style.opacity = "0";
          document.body.appendChild(ta);
          ta.select();
          document.execCommand("copy");
          document.body.removeChild(ta);
          markCopied();
        } catch (e) {}
      }
    });
  }

  // Deep-link ?donate=1 support (matching acu / fncpn convention)
  try {
    if (new URLSearchParams(window.location.search).get("donate") === "1") {
      var donateEl = document.getElementById("donate");
      if (donateEl) {
        requestAnimationFrame(function () {
          donateEl.scrollIntoView({ behavior: "smooth", block: "center" });
        });
      }
      var cleanUrl = new URL(window.location.href);
      cleanUrl.searchParams.delete("donate");
      cleanUrl.hash = "donate";
      window.history.replaceState(null, "", cleanUrl.toString());
    }
  } catch (e) {}

  fetch("downloads.json")
    .then(function (r) { return r.ok ? r.json() : null; })
    .then(function (meta) {
      if (!meta) return;
      var verTag = document.getElementById("dlVersionTag");
      if (verTag && meta.version) verTag.textContent = "v" + meta.version;
      var relUrl = meta.releaseUrl || "https://github.com/rectcircle/gemini-desktop-acp/releases";
      var allRelUrl = meta.allReleasesUrl || "https://github.com/rectcircle/gemini-desktop-acp/releases";
      var arts = meta.artifacts || {};
      var dmgBtn = document.getElementById("downloadDmg");
      if (dmgBtn) dmgBtn.href = arts.macosArm64DmgUrl || relUrl;
      var tarBtn = document.getElementById("downloadTar");
      if (tarBtn) tarBtn.href = arts.macosArm64TarUrl || relUrl;
      var relLink = document.getElementById("downloadReleases");
      if (relLink) relLink.href = allRelUrl;
    })
    .catch(function () {});
})();
