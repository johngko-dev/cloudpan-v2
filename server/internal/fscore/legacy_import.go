package fscore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"cloudpan/internal/model"
)

// LegacyImportReport 旧 POSIX 本地目录导入报告（供运维命令输出与演练核验）。
type LegacyImportReport struct {
	SourceRoot      string   `json:"sourceRoot"`
	PolicyID        uint     `json:"policyId"`
	DryRun          bool     `json:"dryRun"`
	Files           int64    `json:"files"`
	TotalBytes      int64    `json:"totalBytes"`
	ImportedFiles   int64    `json:"importedFiles"`
	ImportedBytes   int64    `json:"importedBytes"`
	ImportedObjects int64    `json:"importedObjects"`
	VerifiedFiles   int64    `json:"verifiedFiles"`
	VerifiedSamples int64    `json:"verifiedSamples"`
	SkippedDirs     []string `json:"skippedDirs"`
	SkippedFiles    []string `json:"skippedFiles"`
	Errors          []string `json:"errors,omitempty"`
}

type legacyImportFile struct {
	ownerID uint
	owner   string
	rel     string
	src     string
	size    int64
}

// ImportLegacyLocal 把旧版 POSIX 用户目录树一次性导入新内核：
// 文件内容流式写入不可变 Blob（相同内容自动去重），目录结构/属性写入 FsNode 元数据。
// 不修改或删除源目录；dryRun=true 只扫描统计。要求目标本地策略尚无元数据节点，避免混合污染。
func ImportLegacyLocal(p *model.Policy, sourceRoot string, dryRun bool, progress func(doneFiles, doneBytes, totalFiles, totalBytes int64)) (*LegacyImportReport, error) {
	if p == nil || p.Type != "local" {
		return nil, errors.New("仅支持本地存储策略")
	}
	report := &LegacyImportReport{SourceRoot: sourceRoot, PolicyID: p.ID, DryRun: dryRun}
	if strings.TrimSpace(sourceRoot) == "" {
		return nil, errors.New("旧数据目录不能为空")
	}
	absSrc, err := filepath.Abs(sourceRoot)
	if err != nil {
		return nil, err
	}
	report.SourceRoot = absSrc
	if st, serr := os.Stat(absSrc); serr != nil || !st.IsDir() {
		return nil, fmt.Errorf("旧数据目录不可用: %s", absSrc)
	}
	if !dryRun {
		var existing int64
		if err := model.DB.Model(&model.FsNode{}).Where("policy_id = ?", p.ID).Count(&existing).Error; err != nil {
			return nil, err
		}
		if existing > 0 {
			return nil, fmt.Errorf("策略 %d 已存在 %d 条元数据节点，拒绝重复导入；请先备份并清空旧节点后再导入", p.ID, existing)
		}
	}
	if err := InitBlobStore(p.RootPath); err != nil {
		return nil, err
	}
	if samePath(absSrc, p.RootPath) {
		// 目标根与源根相同（就地升级）：跳过新对象目录，避免把 objects 当作用户文件导入。
	}

	var users []model.User
	if err := model.DB.Find(&users).Error; err != nil {
		return nil, err
	}
	dirToUser := map[string]*model.User{}
	for i := range users {
		u := &users[i]
		dir := defaultLegacyDirName(u)
		var set model.UserSetting
		if model.DB.Where("user_id = ? AND `key` = ?", u.ID, "local_dir").First(&set).Error == nil && strings.TrimSpace(set.Value) != "" {
			dir = strings.TrimSpace(set.Value)
		}
		if dir == "" || strings.ContainsAny(dir, `/\\`) || dir == "." || dir == ".." {
			continue
		}
		dirToUser[dir] = u
	}

	var files []legacyImportFile
	err = filepath.WalkDir(absSrc, func(full string, de fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, rerr := filepath.Rel(absSrc, full)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		segs := strings.Split(relSlash, "/")
		top := segs[0]
		// 新内核对象目录、回收暂存等不属于用户文件。
		if len(segs) == 1 && top == "objects" && de.IsDir() {
			report.SkippedDirs = append(report.SkippedDirs, relSlash)
			return filepath.SkipDir
		}
		// 旧版历史版本目录与云盘隐藏回收目录不进入当前文件树（旧版本记录已随升级清理）。
		for _, seg := range segs {
			if seg == ".versions" || seg == CloudTrashDirName || seg == CloudVersionDirName {
				if de.IsDir() {
					report.SkippedDirs = append(report.SkippedDirs, relSlash)
					return filepath.SkipDir
				}
				return nil
			}
		}
		if de.IsDir() {
			if len(segs) == 1 {
				if _, ok := dirToUser[top]; !ok {
					report.SkippedDirs = append(report.SkippedDirs, relSlash)
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !de.Type().IsRegular() || strings.HasPrefix(de.Name(), ".cloudpan-op-") {
			report.SkippedFiles = append(report.SkippedFiles, relSlash)
			return nil
		}
		if len(segs) < 2 {
			report.SkippedFiles = append(report.SkippedFiles, relSlash)
			return nil
		}
		u := dirToUser[top]
		if u == nil {
			report.SkippedFiles = append(report.SkippedFiles, relSlash)
			return nil
		}
		info, ierr := de.Info()
		if ierr != nil {
			return ierr
		}
		files = append(files, legacyImportFile{ownerID: u.ID, owner: u.Username,
			rel: "/" + strings.Join(segs[1:], "/"), src: full, size: info.Size()})
		report.Files++
		report.TotalBytes += info.Size()
		return nil
	})
	if err != nil {
		return report, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	if dryRun {
		return report, nil
	}
	drivers := map[uint]*MetaDriver{}
	for uid := range ownersOf(files) {
		dr := &MetaDriver{PolicyID: p.ID, Root: absOfRoot(p.RootPath), OwnerID: uid}
		drivers[uid] = dr
	}
	step := int64(1)
	if report.Files > 20 {
		step = report.Files / 20
	}
	sampleIdx := map[int64]bool{}
	for i := int64(0); i < report.Files; i += step {
		sampleIdx[i] = true
		if len(sampleIdx) >= 20 {
			break
		}
	}
	seenHashes := map[string]bool{}
	for i := range files {
		f := &files[i]
		dr := drivers[f.ownerID]
		in, oerr := os.Open(f.src)
		if oerr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s/%s: %v", f.owner, f.rel, oerr))
			return report, oerr
		}
		cerr := dr.CreateFile(f.rel, in)
		_ = in.Close()
		if cerr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s/%s: %v", f.owner, f.rel, cerr))
			return report, cerr
		}
		report.ImportedFiles++
		report.ImportedBytes += f.size
		if n, nerr := dr.NodeAt(f.rel); nerr == nil && n != nil {
			seenHashes[n.BlobHash] = true
			if int64(i) == 0 || sampleIdx[int64(i)] {
				// 抽样校验：原始文件重新流式计算 SHA-256 必须与元数据记录一致，且对象可读大小一致。
				origHash, herr := fileSHA256(f.src)
				if herr != nil {
					return report, herr
				}
				if origHash != n.BlobHash {
					err := fmt.Errorf("抽样校验失败 %s/%s: 源哈希 %s != 导入哈希 %s", f.owner, f.rel, origHash, n.BlobHash)
					report.Errors = append(report.Errors, err.Error())
					return report, err
				}
				if verr := VerifyBlob(p.RootPath, n.BlobHash, n.Size); verr != nil {
					err := fmt.Errorf("抽样对象校验失败 %s/%s: %v", f.owner, f.rel, verr)
					report.Errors = append(report.Errors, err.Error())
					return report, err
				}
				report.VerifiedSamples++
			}
		}
		if progress != nil {
			progress(report.ImportedFiles, report.ImportedBytes, report.Files, report.TotalBytes)
		}
	}
	report.ImportedObjects = int64(len(seenHashes))
	// 全量核验节点数量与总大小
	var nodeCount, nodeBytes int64
	if err := model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND is_dir = ? AND trashed_at IS NULL", p.ID, false).
		Select("COUNT(*), COALESCE(SUM(size),0)").Row().Scan(&nodeCount, &nodeBytes); err != nil {
		return report, err
	}
	if nodeCount != report.Files || nodeBytes != report.TotalBytes {
		err := fmt.Errorf("导入核验不一致: 节点数 %d/%d, 字节数 %d/%d", nodeCount, report.Files, nodeBytes, report.TotalBytes)
		report.Errors = append(report.Errors, err.Error())
		return report, err
	}
	report.VerifiedFiles = nodeCount
	_, _, _, _ = ReconcileLocalPolicyUsage(p)
	_ = ReconcileAllUserQuotas()
	return report, nil
}

func ownersOf(files []legacyImportFile) map[uint]bool {
	m := map[uint]bool{}
	for _, f := range files {
		m[f.ownerID] = true
	}
	return m
}

func defaultLegacyDirName(u *model.User) string {
	if safeDirName(u.Username) {
		return u.Username
	}
	return fmt.Sprintf("user_%d", u.ID)
}

func absOfRoot(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		return root
	}
	return abs
}

func samePath(a, b string) bool {
	aa, _ := filepath.Abs(a)
	bb, _ := filepath.Abs(b)
	return filepath.Clean(aa) == filepath.Clean(bb)
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
