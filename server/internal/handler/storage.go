package handler

import (
	"path"
	"sort"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

// ---- 存储分析（只读）----
//
// 回答"空间被什么占了、哪些能放心删"：遍历当前用户在指定盘上的可见文件，
// 聚合出「按类型 / 按顶层目录 / 大文件排行」；本地盘再补「同内容多副本」。
//
// 安全：只遍历当前用户可见的目录（走 Driver 接口，天然受用户隔离约束）；
// 重复文件一节只按"该用户自己的物理目录"过滤台账，且**只回传虚拟路径**，
// 不把服务器绝对路径暴露给前端。

// dupGroup 同内容多副本的一组。
type dupGroup struct {
	Hash  string `json:"hash"`
	Size  int64  `json:"size"`
	Count int    `json:"count"`
	// HardLinked 为真表示这些副本是同一 inode 的硬链接（秒传产物），不额外占空间。
	// 前端据此提示"整理用，不省空间"，避免误导。
	HardLinked bool     `json:"hardLinked"`
	Paths      []string `json:"paths"` // 虚拟路径，最多 maxDupPaths 条
}

type storageAnalysisOut struct {
	fscore.Analysis
	// Duplicates 同内容多副本（仅本地盘；非本地盘为空数组）
	Duplicates []dupGroup `json:"duplicates"`
	// Scanned 实际参与统计的文件数（与 TotalFiles 同值，单独给出便于前端提示"已扫描 N 个文件"）
	Scanned int `json:"scanned"`
}

const (
	anaMaxEntries = 200000 // 遍历条目上限：触顶即标记 truncated，宁可统计不全也不拖死请求
	anaMaxDepth   = 12
	anaLargestN   = 50
	dupMaxGroups  = 200
	dupMaxPaths   = 20
)

// StorageAnalysis GET /fs/analysis?policyId=
func (h *SiteHandler) StorageAnalysis(c *gin.Context) {
	p, d, ok := h.resolve(c)
	if !ok {
		return
	}
	x := ctxOf(c)

	entries, truncated, err := fscore.WalkEntries(d, "/", anaMaxEntries, anaMaxDepth)
	if err != nil {
		dto.Fail(c, 500, "目录遍历失败："+err.Error())
		return
	}
	an := fscore.BuildAnalysis(entries, anaLargestN)
	an.Truncated = truncated

	dups := localDuplicateGroups(p, x.user)

	dto.OK(c, storageAnalysisOut{
		Analysis:   an,
		Duplicates: dups,
		Scanned:    len(entries),
	})
}

// localDuplicateGroups 只处理本地元数据盘：按逻辑节点聚合同内容副本。
// 新内核中同内容共享同一个不可变 Blob，物理只存一份，因此 HardLinked 恒为 true
// （前端提示“整理用，不省物理空间”）。只统计当前用户自己的命名空间，不泄露他人路径。
func localDuplicateGroups(p *model.Policy, u *model.User) []dupGroup {
	out := []dupGroup{}
	if p == nil || p.Type != "local" || p.RootPath == "" || u == nil {
		return out
	}
	var nodes []model.FsNode
	if err := model.DB.Where("policy_id = ? AND owner_id = ? AND trashed_at IS NULL", p.ID, u.ID).Find(&nodes).Error; err != nil {
		return out
	}
	byID := make(map[uint]*model.FsNode, len(nodes))
	children := map[uint][]uint{}
	for i := range nodes {
		n := &nodes[i]
		byID[n.ID] = n
		children[n.ParentID] = append(children[n.ParentID], n.ID)
	}
	// 递归拼出虚拟路径，按 parent 链构造（最多 256 层防御异常环）。
	var nodePath func(id uint) string
	nodePath = func(id uint) string {
		parts := []string{}
		seen := map[uint]bool{}
		for cur := id; cur != 0 && len(parts) < 256; {
			if seen[cur] {
				return ""
			}
			seen[cur] = true
			n := byID[cur]
			if n == nil {
				return ""
			}
			parts = append(parts, n.Name)
			cur = n.ParentID
		}
		for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
			parts[i], parts[j] = parts[j], parts[i]
		}
		return "/" + path.Join(parts...)
	}
	groups := map[string][]string{}
	sizes := map[string]int64{}
	for i := range nodes {
		n := &nodes[i]
		if n.IsDir || n.BlobHash == "" {
			continue
		}
		if len(groups[n.BlobHash]) >= dupMaxPaths {
			continue
		}
		if vp := nodePath(n.ID); vp != "" {
			groups[n.BlobHash] = append(groups[n.BlobHash], vp)
			sizes[n.BlobHash] = n.Size
		}
	}
	for h, paths := range groups {
		if len(paths) < 2 {
			continue
		}
		out = append(out, dupGroup{Hash: h, Size: sizes[h], Count: len(paths), HardLinked: true, Paths: paths})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Size != out[j].Size {
			return out[i].Size > out[j].Size
		}
		return out[i].Count > out[j].Count
	})
	if len(out) > dupMaxGroups {
		out = out[:dupMaxGroups]
	}
	return out
}
