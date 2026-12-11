cask "nyxo-app" do
  version "__VERSION__"
  sha256 "__SHA256__"

  url "https://github.com/1vk3y/nyxo/releases/download/v#{version}/Nyxo-#{version}-universal.dmg"
  name "Nyxo"
  desc "Split-free macOS desktop companion & 32x32 pixel creative workshop for AI coding CLIs"
  homepage "https://github.com/1vk3y/nyxo"

  depends_on macos: ">= :ventura"

  app "Nyxo.app"
  binary "#{appdir}/Nyxo.app/Contents/Resources/bin/nyxo"

  caveats <<~EOS
    Nyxo.app already bundles the `nyxo` CLI into your PATH (no need to install the `nyxo` formula separately).
    Wire your AI coding CLI hooks and choose your first partner:
      nyxo init claude   # or: agy | codex | gemini | opencode
      nyxo start
  EOS

  zap trash: [
    "~/Library/LaunchAgents/dev.nyxo.app.plist",
    "~/.cache/nyxo",
  ]
end
