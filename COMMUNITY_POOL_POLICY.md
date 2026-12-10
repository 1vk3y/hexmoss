# Nyxo Community Egg Pool & Creator Submission Policy

Nyxo's `nyxo forge` workshop and Community Egg Pool (`pool-index.json`) celebrate **100% original** pixel-art creatures created by developers and pixel artists.

## 1. Creator Ownership & Attribution

- Creators retain full copyright over original species packs they design or forge.
- By submitting a pack to an official Community Egg Pool, you grant Nyxo users a non-exclusive, worldwide, royalty-free license (`CC-BY-4.0`) to download, hatch, display, and trade that creature pack inside Nyxo with your **Creator Tag** (`handle`, `tag`, and Ed25519 `pubkey_short`) permanently preserved.

## 2. Strict Originality & Zero Third-Party IP Infringement

Every submission MUST be 100% original:

- **No copyrighted characters or lookalikes**: Submissions must NOT imitate, trace, recolor, or evoke commercial video game, anime, manga, cartoon, or mascot franchises (including Nintendo / monster-catching franchises, Digimon, Mario, Sanrio, Disney, etc.).
- **Automated Gate**: Community Egg Pool pull requests run Nyxo's sandbox validator (`nyxo forge validate`) plus automated multimodal Vision originality screening (`risk_score <= 54`, hard reject `>= 72`).
- **No Harmful / Offensive Content**: No NSFW, hate symbols, ANSI/terminal injection payloads, or misleading metadata.

## 3. Notice & Takedown (DMCA Compliance)

If you believe a community-submitted species pack infringes your copyright or trademark, please open an issue or contact `@1vk3y` at `https://github.com/1vk3y/nyxo` with the pack slug, SHA-256 `genome_hash`, and proof of rights. Verified claims will be removed promptly from official pool indexes.
