class Nyxo < Formula
  desc "AI-era cyberpunk-naturalist digital creature atlas & terminal companion CLI"
  homepage "https://github.com/1vk3y/nyxo"
  version "__VERSION__"
  license "AGPL-3.0-only"

  on_macos do
    url "https://github.com/1vk3y/nyxo/releases/download/v__VERSION__/nyxo___VERSION___darwin_universal.tar.gz"
    sha256 "__SHA256__"
  end

  def install
    bin.install "nyxo"
  end

  def caveats
    <<~EOS
      To wire your AI coding CLI hooks:
        nyxo init agy       # or: claude | codex | opencode
        nyxo start          # choose your starter or adopt a Mystery Egg

      For the native macOS menu-bar overlay app (which already bundles the `nyxo` CLI):
        brew uninstall nyxo && brew install --cask 1vk3y/nyxo/nyxo-app
    EOS
  end

  test do
    assert_match "nyxo", shell_output("#{bin}/nyxo --version")
    assert_match "astra", shell_output("#{bin}/nyxo list")
  end
end
