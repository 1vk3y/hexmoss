cask "hexmoss-app" do
  version "__VERSION__"
  sha256 "__SHA256__"

  url "https://github.com/1vk3y/hexmoss/releases/download/v#{version}/Hexmoss-#{version}-universal.dmg"
  name "Hexmoss"
  desc "Split-free macOS desktop companion & 32x32 pixel creative workshop for AI coding CLIs"
  homepage "https://github.com/1vk3y/hexmoss"

  depends_on macos: ">= :ventura"
  depends_on formula: "1vk3y/hexmoss/hexmoss"

  app "Hexmoss.app"

  caveats <<~EOS
    This cask installs Hexmoss.app and automatically installs the `hexmoss` CLI via the
    `1vk3y/hexmoss/hexmoss` formula (with zero binary path conflicts).
    Wire your AI coding CLI hooks and choose your first partner:
      hexmoss init claude   # or: agy | codex | gemini | opencode
      hexmoss start
  EOS

  zap trash: [
    "~/Library/LaunchAgents/dev.hexmoss.app.plist",
    "~/.cache/hexmoss",
  ]
end
