cask "gemini-acp" do
  version "0.1.0"
  sha256 :no_check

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
    Gemini ACP is ad-hoc signed and is not notarized by Apple. If you trust this
    tap and its release artifacts, remove quarantine after installation with:
      /usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"
  EOS
end
