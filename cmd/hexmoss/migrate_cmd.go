package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/1vk3y/hexmoss/pkg/config"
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
	if len(rep.Copied) == 0 {
		fmt.Fprintf(stdout, "未发现需要迁移的新文件（如已有 Hexmoss 文件则保持原样未覆盖）。\n")
		if len(rep.Skipped) > 0 {
			fmt.Fprintf(stdout, "已跳过 %d 项（已存在或非普通文件）。\n", len(rep.Skipped))
		}
		return 0
	}
	fmt.Fprintf(stdout, "✓ 已无损迁移 %d 个旧版文件至 Hexmoss 目录（原始旧目录已完整保留）：\n", len(rep.Copied))
	for _, p := range rep.Copied {
		fmt.Fprintf(stdout, "  • %s\n", p)
	}
	if len(rep.Skipped) > 0 {
		fmt.Fprintf(stdout, "  （另跳过 %d 项已存在或非普通文件）\n", len(rep.Skipped))
	}
	fmt.Fprintf(stdout, "  提示：如使用 macOS Keychain 保存过 API Key，Hexmoss 会在下次读取时自动安全迁移。\n")
	return 0
}
