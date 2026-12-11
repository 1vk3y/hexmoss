# Engine source code: GNU AGPL-3.0-only (see LICENSE).
# Bundled official Core Atlas pixel art & branding: proprietary copyright (see ASSETS_LICENSE.md).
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
    prefix.install "LICENSE", "ASSETS_LICENSE.md", "NOTICE", "THIRD_PARTY_NOTICES.md"
  end

  def caveats
    <<~EOS
      To wire your AI coding CLI hooks:
        nyxo init agy       # or: claude | codex | gemini | opencode
        nyxo start          # choose your starter or adopt a Mystery Egg

      For the native macOS menu-bar overlay app (zero split panes):
        brew install --cask 1vk3y/nyxo/nyxo-app

      Licensing: engine source is AGPL-3.0-only; embedded official Core Atlas art
      is governed by ASSETS_LICENSE.md (installed in #{opt_prefix}).
    EOS
  end

  test do
    assert_match "nyxo", shell_output("#{bin}/nyxo --version")
    assert_match "astra", shell_output("#{bin}/nyxo list")
  end
end
