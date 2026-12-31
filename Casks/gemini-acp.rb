cask "gemini-acp" do
  version "0.1.0"
  sha256 "35a41bd95d536ee5f466e989d888baa09140209644dfae1832595794f31377a3"

  url "https://github.com/rectcircle/gemini-desktop-acp/releases/download/v#{version}/GeminiACP-#{version}-macos-arm64.tar.gz"
  name "Gemini ACP"
  desc "Drive macOS Gemini Desktop from Orca and ACP-compatible multi-agent workspaces"
  homepage "https://gemini-acp.rectcircle.cn/"

  depends_on arch: :arm64
  depends_on macos: ">= :sequoia"

  app "Gemini ACP.app"

  zap launchctl: "cn.rectcircle.geminidesktopacp.updater",
      trash:     [
        "~/.local/share/gemini-desktop-acp",
        "~/Library/LaunchAgents/cn.rectcircle.geminidesktopacp.updater.plist",
        "~/Library/Preferences/cn.rectcircle.geminidesktopacp.plist",
      ]

  caveats <<~EOS
    Gemini ACP is ad-hoc signed and is not notarized by Apple (the maintainer
    does not have an Apple Developer account). If you trust this tap and its
    release artifacts, remove quarantine after installation with:
      /usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"

    If you do not trust the prebuilt artifacts, do not remove quarantine;
    review the source and build locally from:
      https://github.com/rectcircle/gemini-desktop-acp
  EOS
end
