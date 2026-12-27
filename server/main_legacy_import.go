package main

import (
	"fmt"
	"strconv"
	"strings"

	"cloudpan/internal/config"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

// import-legacy 运维子命令：一次性把旧 POSIX 本地策略目录导入新内核（FsNode + 不可变 Blob）。
// 用法: cloudpan import-legacy <policyId> [--source <旧目录>] [--dry-run]
// 建议停服后执行（或确认期间无任何写入）；导入器不修改/删除源目录，校验失败会停止并给出报告。
func runImportLegacy(args []string) int {
	if len(args) < 1 {
		fmt.Println("用法: cloudpan import-legacy <policyId> [--source <旧目录>] [--dry-run]")
		return 2
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(args[0]), 10, 64)
	if err != nil || pid == 0 {
		fmt.Println("无效的 policyId:", args[0])
		return 2
	}
	source := ""
	dryRun := false
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--dry-run":
			dryRun = true
		case "--source":
			if i+1 >= len(args) {
				fmt.Println("--source 缺少目录")
				return 2
			}
			i++
			source = args[i]
		default:
			fmt.Println("未知参数:", args[i])
			return 2
		}
	}
	cfg := config.Load()
	model.InitDB(cfg.DataDir)
	var p model.Policy
	if err := model.DB.First(&p, pid).Error; err != nil {
		fmt.Println("读取存储策略失败:", err)
		return 1
	}
	if source == "" {
		source = p.RootPath
	}
	lastPrinted := int64(0)
	report, err := fscore.ImportLegacyLocal(&p, source, dryRun, func(doneFiles, doneBytes, totalFiles, totalBytes int64) {
		// 每增长约 2% 输出一次进度（避免刷屏）
		if totalFiles <= 0 || doneFiles-lastPrinted >= totalFiles/50+1 {
			lastPrinted = doneFiles
			fmt.Printf("导入进度: %d/%d 文件, %.1f/%.1f MB\n", doneFiles, totalFiles, float64(doneBytes)/1048576, float64(totalBytes)/1048576)
		}
	})
	if report != nil {
		fmt.Printf("策略 %d 源 %s: 扫描 %d 文件 / %d 字节，导入 %d 文件 / %d 字节，去重后物理对象 %d，抽样校验 %d，全量核验 %d\n",
			report.PolicyID, report.SourceRoot, report.Files, report.TotalBytes, report.ImportedFiles, report.ImportedBytes,
			report.ImportedObjects, report.VerifiedSamples, report.VerifiedFiles)
		if len(report.SkippedDirs) > 0 {
			fmt.Println("跳过目录:", report.SkippedDirs)
		}
		if len(report.SkippedFiles) > 0 {
			fmt.Printf("跳过非普通文件 %d 个\n", len(report.SkippedFiles))
		}
		if dryRun {
			fmt.Println("（dry-run：未写入元数据或 Blob）")
		}
	}
	if err != nil {
		fmt.Println("导入失败:", err)
		return 1
	}
	return 0
}
