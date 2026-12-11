cask "nyxo-app" do
  version "__VERSION__"
  sha256 "__SHA256__"

  url "https://github.com/1vk3y/nyxo/releases/download/v#{version}/Nyxo-#{version}-universal.dmg"
  name "Nyxo"
  desc "Split-free macOS desktop companion & 32x32 pixel creative workshop for AI coding CLIs"
  homepage "https://github.com/1vk3y/nyxo"

  depends_on macos: ">= :ventura"
  depends_on formula: "1vk3y/nyxo/nyxo"

  app "Nyxo.app"

  caveats <<~EOS
    This cask installs Nyxo.app and automatically installs the `nyxo` CLI via the
    `1vk3y/nyxo/nyxo` formula (with zero binary path conflicts).
    Wire your AI coding CLI hooks and choose your first partner:
      nyxo init claude   # or: agy | codex | gemini | opencode
      nyxo start
  EOS

  zap trash: [
    "~/Library/LaunchAgents/dev.nyxo.app.plist",
    "~/.cache/nyxo",
  ]
end
