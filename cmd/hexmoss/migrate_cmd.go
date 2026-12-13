package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/forge"
)

func runMigrateLegacyCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("migrate-legacy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected arguments: %v\n", fs.Args())
		return 2
	}

	legCfg, dstCfg, legCache, dstCache, err := config.DefaultLegacyNyxoDirs()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	rep, err := config.MigrateLegacyNyxoDirs(legCfg, dstCfg, legCache, dstCache)
	if err != nil {
		fmt.Fprintf(stderr, "error migrating legacy data: %v\n", err)
		return 1
	}

	partialUpgradeErr := false
	upRep, uerr := forge.UpgradeMigratedLegacyPacks(
		filepath.Join(dstCfg, "packs"),
		filepath.Join(dstCfg, "creator_ed25519.key"),
	)
	if uerr != nil {
		partialUpgradeErr = true
		fmt.Fprintf(stderr, "error: legacy pack signature upgrade incomplete (re-run `hexmoss migrate-legacy` to retry): %v\n", uerr)
	}

	// Only inspect forge.json when it was actually copied during this run, and do
	// so via an ancestor-verified *os.Root + O_NOFOLLOW|O_NONBLOCK bounded read so
	// symlinks and FIFOs are never followed or waited on.
	if rep.CopiedForgeConfig {
		if verr := forge.ValidateMigratedForgeConfigInDir(dstCfg); verr != nil {
			fmt.Fprintf(stderr, "warning: 迁移后的 forge.json 包含不合法或含敏感查询/凭据的端点地址 (%v)；请运行 `hexmoss forge config --base-url default --image-base-url default` 重置并通过环境变量或 macOS Keychain 保存密钥。\n", verr)
		}
	}

	if len(rep.Copied) == 0 && len(rep.ArchivedTrades) == 0 && len(upRep.ResignedOwned) == 0 && len(upRep.ThirdPartyLegacy) == 0 {
		if partialUpgradeErr {
			return 1
		}
		fmt.Fprintf(stdout, "未发现需要迁移的新文件（如已有 Hexmoss 文件则保持原样未覆盖）。\n")
		if len(rep.Skipped) > 0 {
			fmt.Fprintf(stdout, "已跳过 %d 项（已存在或非普通文件）。\n", len(rep.Skipped))
		}
		return 0
	}

	if len(rep.Copied) > 0 {
		fmt.Fprintf(stdout, "✓ 已无损迁移 %d 个旧版文件至 Hexmoss 目录（原始旧目录已完整保留）：\n", len(rep.Copied))
		for _, p := range rep.Copied {
			fmt.Fprintf(stdout, "  • %s\n", p)
		}
	}
	if len(upRep.ResignedOwned) > 0 {
		fmt.Fprintf(stdout, "✓ 已使用本人 Ed25519 密钥将 %d 个自有旧版物种签名升级至 hexmoss:creator:v2：\n", len(upRep.ResignedOwned))
		for _, name := range upRep.ResignedOwned {
			fmt.Fprintf(stdout, "  • %s\n", name)
		}
	}
	if len(upRep.ThirdPartyLegacy) > 0 {
		fmt.Fprintf(stdout, "ℹ 保留 %d 个第三方旧版签名物种的原始作者归属（本地可继续游玩，未改动签名；如需在 Hexmoss 中交易，请向原作者获取新版签名包或重装官方示例 DLC）：\n", len(upRep.ThirdPartyLegacy))
		for _, name := range upRep.ThirdPartyLegacy {
			fmt.Fprintf(stdout, "  • %s\n", name)
		}
	}
	if len(rep.ArchivedTrades) > 0 {
		fmt.Fprintf(stdout, "ℹ 已将 %d 条旧版 Nyxo 交易记录隔离归档至 trades/legacy_nyxo/（旧版 NXO1/NXA1/NXF1 未完成交易无法在 Hexmoss HMO1/HMA1/HMF1 协议下继续结算或导出）：\n", len(rep.ArchivedTrades))
		for _, p := range rep.ArchivedTrades {
			fmt.Fprintf(stdout, "  • %s\n", p)
		}
	}
	if len(rep.Skipped) > 0 {
		fmt.Fprintf(stdout, "  （另跳过 %d 项已存在或非普通文件）\n", len(rep.Skipped))
	}
	fmt.Fprintf(stdout, "  提示：如使用 macOS Keychain 保存过 API Key，Hexmoss 会在下次读取或运行 `hexmoss forge config --migrate-keychain` 时安全迁移。\n")
	if partialUpgradeErr {
		return 1
	}
	return 0
}
