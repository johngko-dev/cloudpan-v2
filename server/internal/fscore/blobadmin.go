package fscore

import (
	"errors"
	"fmt"
	"io/fs"

	"path/filepath"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"cloudpan/internal/model"
)

// ---- 管理端 Blob 存储内核只读视图与维护 ----
// 设计原则：
//   - 只统计本地策略（云盘策略没有内容寻址对象，不应混入 Blob 口径）；
//   - 物理口径与仪表盘一致使用 PhysicalUsageWithStaging（含上传暂存目录）；
//   - 引用数与引用来源按 blob_refs 实时核对，不盲信 blob_objects.ref_count 缓存字段；
//   - 只读校验不做任何自动修改；GC 是显式管理员操作并记录审计日志。

type BlobPolicyStats struct {
	PolicyID        uint   `json:"policyId"`
	Name            string `json:"name"`
	Letter          string `json:"letter"`
	RootPath        string `json:"rootPath"`
	QuotaBytes      int64  `json:"quotaBytes"`
	ObjectCount     int64  `json:"objectCount"`
	ObjectBytes     int64  `json:"objectBytes"`
	PhysicalBytes   int64  `json:"physicalBytes"`
	StagingBytes    int64  `json:"stagingBytes"`
	ActiveCount     int64  `json:"activeCount"`
	PendingCount    int64  `json:"pendingCount"`
	PendingBytes    int64  `json:"pendingBytes"`
	ZeroRefCount    int64  `json:"zeroRefCount"`
	ZeroRefBytes    int64  `json:"zeroRefBytes"`
	RefCount        int64  `json:"refCount"`
	LogicalRefBytes int64  `json:"logicalRefBytes"`
	DedupSavedBytes int64  `json:"dedupSavedBytes"`
}

type BlobOverview struct {
	LocalPolicies   []BlobPolicyStats `json:"localPolicies"`
	ObjectCount     int64             `json:"objectCount"`
	ObjectBytes     int64             `json:"objectBytes"`
	PhysicalBytes   int64             `json:"physicalBytes"`
	StagingBytes    int64             `json:"stagingBytes"`
	ActiveCount     int64             `json:"activeCount"`
	PendingCount    int64             `json:"pendingCount"`
	PendingBytes    int64             `json:"pendingBytes"`
	ZeroRefCount    int64             `json:"zeroRefCount"`
	ZeroRefBytes    int64             `json:"zeroRefBytes"`
	RefCount        int64             `json:"refCount"`
	LogicalRefBytes int64             `json:"logicalRefBytes"`
	DedupSavedBytes int64             `json:"dedupSavedBytes"`
	DedupRate       float64           `json:"dedupRate"` // 去重节省 / 引用逻辑总量，百分比 0-100
	ScannedAt       time.Time         `json:"scannedAt"`
}

type BlobObjectView struct {
	PolicyID       uint       `json:"policyId"`
	PolicyName     string     `json:"policyName"`
	Letter         string     `json:"letter"`
	Hash           string     `json:"hash"`
	Size           int64      `json:"size"`
	StoredRefCount int64      `json:"storedRefCount"`
	RefCount       int64      `json:"refCount"`
	NodeRefs       int64      `json:"nodeRefs"`
	VersionRefs    int64      `json:"versionRefs"`
	OwnerCount     int64      `json:"ownerCount"`
	State          string     `json:"state"`
	GCAfter        *time.Time `json:"gcAfter,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

type BlobRefView struct {
	RefType   string    `json:"refType"` // node | version
	RefID     uint      `json:"refId"`
	OwnerID   uint      `json:"ownerId"`
	Owner     string    `json:"owner"`
	Path      string    `json:"path"`
	Version   int       `json:"version,omitempty"`
	Size      int64     `json:"size"`
	Trashed   bool      `json:"trashed"`
	Exists    bool      `json:"exists"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type BlobDetailView struct {
	BlobObjectView
	ActualRefCount   int64         `json:"actualRefCount"`
	RefCountMismatch bool          `json:"refCountMismatch"`
	PhysicalExists   bool          `json:"physicalExists"`
	PhysicalSize     int64         `json:"physicalSize"`
	SizeMismatch     bool          `json:"sizeMismatch"`
	Refs             []BlobRefView `json:"refs"`
}

type BlobVerifyIssue struct {
	PolicyID   uint   `json:"policyId"`
	PolicyName string `json:"policyName"`
	Type       string `json:"type"`
	Hash       string `json:"hash"`
	Size       int64  `json:"size,omitempty"`
	Detail     string `json:"detail"`
}

type BlobVerifyReport struct {
	Total     int               `json:"total"`
	ByType    map[string]int    `json:"byType"`
	Issues    []BlobVerifyIssue `json:"issues"`
	Truncated bool              `json:"truncated"`
	Policies  int               `json:"policies"`
	ScannedAt time.Time         `json:"scannedAt"`
}

type BlobGCResult struct {
	Mode       string `json:"mode"`
	PolicyID   uint   `json:"policyId,omitempty"`
	Policies   int    `json:"policies"`
	Objects    int    `json:"objects"`
	FreedBytes int64  `json:"freedBytes"`
}

func localPoliciesForBlobAdmin(policyID uint) ([]model.Policy, error) {
	var pols []model.Policy
	q := model.DB.Order("letter, id")
	if policyID > 0 {
		q = q.Where("id = ?", policyID)
	}
	if err := q.Find(&pols).Error; err != nil {
		return nil, err
	}
	if policyID > 0 {
		if len(pols) == 0 {
			return nil, gorm.ErrRecordNotFound
		}
		if pols[0].Type != "local" {
			return nil, errors.New("仅本地存储策略支持 Blob 对象管理")
		}
		return pols, nil
	}
	out := pols[:0]
	for _, p := range pols {
		if p.Type == "local" {
			out = append(out, p)
		}
	}
	return out, nil
}

// GetBlobOverview 汇总所有本地策略的对象数量、物理/逻辑占用与去重节省。
func GetBlobOverview() (*BlobOverview, error) {
	pols, err := localPoliciesForBlobAdmin(0)
	if err != nil {
		return nil, err
	}
	ov := &BlobOverview{LocalPolicies: make([]BlobPolicyStats, 0, len(pols)), ScannedAt: time.Now()}
	for i := range pols {
		p := &pols[i]
		ps := BlobPolicyStats{
			PolicyID: p.ID, Name: p.Name, Letter: p.Letter, RootPath: p.RootPath, QuotaBytes: p.QuotaBytes,
			PhysicalBytes: PhysicalUsageWithStaging(p),
		}
		var objs []model.BlobObject
		if err := model.DB.Where("policy_id = ?", p.ID).Find(&objs).Error; err != nil {
			return nil, err
		}
		type cntRow struct {
			Hash string
			Cnt  int64
		}
		var counts []cntRow
		if err := model.DB.Model(&model.BlobRef{}).Select("hash, COUNT(*) AS cnt").
			Where("policy_id = ?", p.ID).Group("hash").Scan(&counts).Error; err != nil {
			return nil, err
		}
		refMap := make(map[string]int64, len(counts))
		for _, c := range counts {
			refMap[c.Hash] = c.Cnt
		}
		var uniqueReferenced int64
		for _, obj := range objs {
			refs := refMap[obj.Hash]
			ps.ObjectCount++
			ps.ObjectBytes += obj.Size
			ps.RefCount += refs
			if refs > 0 {
				ps.ActiveCount++
				uniqueReferenced += obj.Size
				ps.LogicalRefBytes += obj.Size * refs
			} else {
				ps.ZeroRefCount++
				ps.ZeroRefBytes += obj.Size
				if obj.State == "gc_pending" {
					ps.PendingCount++
					ps.PendingBytes += obj.Size
				}
			}
		}
		if ps.LogicalRefBytes > uniqueReferenced {
			ps.DedupSavedBytes = ps.LogicalRefBytes - uniqueReferenced
		}
		if ps.PhysicalBytes > ps.ObjectBytes {
			ps.StagingBytes = ps.PhysicalBytes - ps.ObjectBytes
		}
		ov.ObjectCount += ps.ObjectCount
		ov.ObjectBytes += ps.ObjectBytes
		ov.PhysicalBytes += ps.PhysicalBytes
		ov.StagingBytes += ps.StagingBytes
		ov.ActiveCount += ps.ActiveCount
		ov.PendingCount += ps.PendingCount
		ov.PendingBytes += ps.PendingBytes
		ov.ZeroRefCount += ps.ZeroRefCount
		ov.ZeroRefBytes += ps.ZeroRefBytes
		ov.RefCount += ps.RefCount
		ov.LogicalRefBytes += ps.LogicalRefBytes
		ov.DedupSavedBytes += ps.DedupSavedBytes
		ov.LocalPolicies = append(ov.LocalPolicies, ps)
	}
	if ov.LogicalRefBytes > 0 {
		ov.DedupRate = float64(ov.DedupSavedBytes) * 100 / float64(ov.LogicalRefBytes)
	}
	return ov, nil
}

func blobRefsForHash(policyID uint, hash string) ([]model.BlobRef, error) {
	var refs []model.BlobRef
	if err := model.DB.Where("policy_id = ? AND hash = ?", policyID, hash).Order("ref_type, id").Find(&refs).Error; err != nil {
		return nil, err
	}
	return refs, nil
}

func summarizeBlobRefs(refs []model.BlobRef) (nodes, versions, owners int64) {
	ownerSet := make(map[uint]struct{})
	for _, r := range refs {
		if r.RefType == "node" {
			nodes++
		} else if r.RefType == "version" {
			versions++
		}
		ownerSet[r.OwnerID] = struct{}{}
	}
	return nodes, versions, int64(len(ownerSet))
}

// ListBlobObjects 分页查询本地策略 Blob 对象；state 过滤按实时引用数语义：
// active=有引用，gc_pending=状态待回收且零引用，zero_ref=零引用。
func ListBlobObjects(policyID uint, state, keyword string, page, size int) (int64, []BlobObjectView, error) {
	pols, err := localPoliciesForBlobAdmin(0)
	if err != nil {
		return 0, nil, err
	}
	names := make(map[uint]model.Policy, len(pols))
	ids := make([]uint, 0, len(pols))
	for _, p := range pols {
		names[p.ID] = p
		ids = append(ids, p.ID)
	}
	items := make([]BlobObjectView, 0)
	if len(ids) == 0 {
		return 0, items, nil
	}
	if policyID > 0 {
		if _, ok := names[policyID]; !ok {
			return 0, items, errors.New("仅本地存储策略支持 Blob 对象管理")
		}
		ids = []uint{policyID}
	}
	if page < 1 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 20
	}
	q := model.DB.Model(&model.BlobObject{}).Where("policy_id IN ?", ids)
	refExists := func() *gorm.DB {
		return model.DB.Model(&model.BlobRef{}).Select("1").
			Where("blob_refs.policy_id = blob_objects.policy_id AND blob_refs.hash = blob_objects.hash")
	}
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "active":
		q = q.Where("EXISTS (?)", refExists())
	case "gc_pending":
		q = q.Where("NOT EXISTS (?) AND state = ?", refExists(), "gc_pending")
	case "zero_ref":
		q = q.Where("NOT EXISTS (?)", refExists())
	}
	if kw := strings.ToLower(strings.TrimSpace(keyword)); kw != "" {
		q = q.Where("hash LIKE ?", "%"+kw+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return 0, nil, err
	}
	var rows []model.BlobObject
	if err := q.Order("updated_at DESC, policy_id, hash").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return 0, nil, err
	}
	for _, obj := range rows {
		refs, err := blobRefsForHash(obj.PolicyID, obj.Hash)
		if err != nil {
			return 0, nil, err
		}
		nodes, versions, owners := summarizeBlobRefs(refs)
		p := names[obj.PolicyID]
		items = append(items, BlobObjectView{
			PolicyID: obj.PolicyID, PolicyName: p.Name, Letter: p.Letter, Hash: obj.Hash,
			Size: obj.Size, StoredRefCount: obj.RefCount, RefCount: int64(len(refs)),
			NodeRefs: nodes, VersionRefs: versions, OwnerCount: owners,
			State: obj.State, GCAfter: obj.GCAfter, CreatedAt: obj.CreatedAt, UpdatedAt: obj.UpdatedAt,
		})
	}
	return total, items, nil
}

// GetBlobDetail 返回单个 Blob 的账本核对结果与逐条引用来源。
func GetBlobDetail(policyID uint, hash string) (*BlobDetailView, error) {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if !ValidateBlobHash(hash) {
		return nil, errors.New("非法内容哈希")
	}
	pols, err := localPoliciesForBlobAdmin(policyID)
	if err != nil {
		return nil, err
	}
	p := pols[0]
	var obj model.BlobObject
	if err := model.DB.Where("policy_id = ? AND hash = ?", policyID, hash).First(&obj).Error; err != nil {
		return nil, err
	}
	refs, err := blobRefsForHash(policyID, hash)
	if err != nil {
		return nil, err
	}
	nodes, versions, owners := summarizeBlobRefs(refs)
	detail := &BlobDetailView{
		BlobObjectView: BlobObjectView{
			PolicyID: obj.PolicyID, PolicyName: p.Name, Letter: p.Letter, Hash: obj.Hash,
			Size: obj.Size, StoredRefCount: obj.RefCount, RefCount: int64(len(refs)),
			NodeRefs: nodes, VersionRefs: versions, OwnerCount: owners,
			State: obj.State, GCAfter: obj.GCAfter, CreatedAt: obj.CreatedAt, UpdatedAt: obj.UpdatedAt,
		},
		ActualRefCount:   int64(len(refs)),
		RefCountMismatch: obj.RefCount != int64(len(refs)),
		Refs:             make([]BlobRefView, 0, len(refs)),
	}
	exists, actualSize, statErr := BlobPhysicalInfo(p.RootPath, hash)
	if statErr == nil {
		detail.PhysicalExists = exists
		detail.PhysicalSize = actualSize
		detail.SizeMismatch = exists && actualSize != obj.Size
	}
	userNames := map[uint]string{}
	loadOwner := func(id uint) string {
		if n, ok := userNames[id]; ok {
			return n
		}
		var u model.User
		n := ""
		if model.DB.Select("username").First(&u, id).Error == nil {
			n = u.Username
		}
		userNames[id] = n
		return n
	}
	for _, ref := range refs {
		rv := BlobRefView{RefType: ref.RefType, RefID: ref.RefID, OwnerID: ref.OwnerID, Owner: loadOwner(ref.OwnerID), CreatedAt: ref.CreatedAt}
		switch ref.RefType {
		case "node":
			var n model.FsNode
			if err := model.DB.Where("id = ? AND policy_id = ?", ref.RefID, policyID).First(&n).Error; err != nil {
				rv.Note = "节点记录已不存在（孤立引用）"
			} else {
				rv.Exists = true
				rv.Path = nodePath(model.DB, &n)
				rv.Size = n.Size
				rv.Trashed = n.TrashedAt != nil
			}
		case "version":
			var v model.FileVersion
			if err := model.DB.Where("id = ? AND policy_id = ?", ref.RefID, policyID).First(&v).Error; err != nil {
				rv.Note = "历史版本记录已不存在（孤立引用）"
			} else {
				rv.Exists = true
				rv.Path = v.Path
				rv.Version = v.Version
				rv.Size = v.Size
			}
		default:
			rv.Note = "未知引用类型"
		}
		detail.Refs = append(detail.Refs, rv)
	}
	return detail, nil
}

// VerifyLocalBlobs 只读一致性校验：账本引用计数、对象状态、物理文件缺失/大小、孤立引用与孤立物理文件。
func VerifyLocalBlobs(policyID uint) (*BlobVerifyReport, error) {
	pols, err := localPoliciesForBlobAdmin(policyID)
	if err != nil {
		return nil, err
	}
	const maxIssues = 300
	rep := &BlobVerifyReport{ByType: map[string]int{}, Issues: make([]BlobVerifyIssue, 0), Policies: len(pols), ScannedAt: time.Now()}
	add := func(p *model.Policy, typ, hash string, sz int64, detail string) {
		rep.Total++
		rep.ByType[typ]++
		if len(rep.Issues) >= maxIssues {
			rep.Truncated = true
			return
		}
		rep.Issues = append(rep.Issues, BlobVerifyIssue{PolicyID: p.ID, PolicyName: p.Name, Type: typ, Hash: hash, Size: sz, Detail: detail})
	}
	for i := range pols {
		p := &pols[i]
		var objs []model.BlobObject
		if err := model.DB.Where("policy_id = ?", p.ID).Find(&objs).Error; err != nil {
			return nil, err
		}
		objMap := make(map[string]model.BlobObject, len(objs))
		for _, o := range objs {
			objMap[o.Hash] = o
		}
		type cntRow struct {
			Hash string
			Cnt  int64
		}
		var counts []cntRow
		if err := model.DB.Model(&model.BlobRef{}).Select("hash, COUNT(*) AS cnt").
			Where("policy_id = ?", p.ID).Group("hash").Scan(&counts).Error; err != nil {
			return nil, err
		}
		refMap := make(map[string]int64, len(counts))
		for _, c := range counts {
			refMap[c.Hash] = c.Cnt
		}
		var refs []model.BlobRef
		if err := model.DB.Where("policy_id = ?", p.ID).Find(&refs).Error; err != nil {
			return nil, err
		}
		// 批量核对引用台账的目标是否存在（回收站中的节点仍算存在，其引用按设计保留）。
		nodeIDs := make([]uint, 0)
		versionIDs := make([]uint, 0)
		seenNode := map[uint]struct{}{}
		seenVersion := map[uint]struct{}{}
		for _, r := range refs {
			switch r.RefType {
			case "node":
				if _, ok := seenNode[r.RefID]; !ok {
					seenNode[r.RefID] = struct{}{}
					nodeIDs = append(nodeIDs, r.RefID)
				}
			case "version":
				if _, ok := seenVersion[r.RefID]; !ok {
					seenVersion[r.RefID] = struct{}{}
					versionIDs = append(versionIDs, r.RefID)
				}
			}
		}
		existingTargets := func(modelPtr interface{}, ids []uint) (map[uint]struct{}, error) {
			found := make(map[uint]struct{}, len(ids))
			const chunk = 500
			for start := 0; start < len(ids); start += chunk {
				end := start + chunk
				if end > len(ids) {
					end = len(ids)
				}
				var got []uint
				if err := model.DB.Model(modelPtr).Where("policy_id = ? AND id IN ?", p.ID, ids[start:end]).
					Pluck("id", &got).Error; err != nil {
					return nil, err
				}
				for _, id := range got {
					found[id] = struct{}{}
				}
			}
			return found, nil
		}
		existingNodes, err := existingTargets(&model.FsNode{}, nodeIDs)
		if err != nil {
			return nil, err
		}
		existingVersions, err := existingTargets(&model.FileVersion{}, versionIDs)
		if err != nil {
			return nil, err
		}
		for _, o := range objs {
			actual := refMap[o.Hash]
			if actual != o.RefCount {
				add(p, "ref_count_mismatch", o.Hash, o.Size, fmt.Sprintf("引用计数账本=%d，实际引用=%d", o.RefCount, actual))
			}
			if actual == 0 && o.State != "gc_pending" {
				add(p, "zero_ref_active", o.Hash, o.Size, "对象无引用但状态仍为 active（未进入待回收）")
			}
			if actual > 0 && o.State == "gc_pending" {
				add(p, "gc_pending_referenced", o.Hash, o.Size, fmt.Sprintf("对象仍有 %d 条引用但状态为 gc_pending", actual))
			}
			exists, actualSize, statErr := BlobPhysicalInfo(p.RootPath, o.Hash)
			if statErr != nil || !exists {
				add(p, "missing_physical_file", o.Hash, o.Size, "对象记录存在但物理文件缺失")
			} else if actualSize != o.Size {
				add(p, "physical_size_mismatch", o.Hash, o.Size, fmt.Sprintf("物理文件 %d 字节与记录 %d 字节不一致", actualSize, o.Size))
			}
		}
		for hash, cnt := range refMap {
			if _, ok := objMap[hash]; !ok {
				add(p, "missing_object_row", hash, 0, fmt.Sprintf("引用台账指向不存在的对象记录（%d 条引用）", cnt))
			}
		}
		for _, r := range refs {
			size := int64(0)
			if o, ok := objMap[r.Hash]; ok {
				size = o.Size
			}
			switch r.RefType {
			case "node":
				if _, ok := existingNodes[r.RefID]; !ok {
					add(p, "orphan_ref", r.Hash, size, fmt.Sprintf("节点引用指向不存在的文件节点（refId=%d）", r.RefID))
				}
			case "version":
				if _, ok := existingVersions[r.RefID]; !ok {
					add(p, "orphan_ref", r.Hash, size, fmt.Sprintf("版本引用指向不存在的历史版本（refId=%d）", r.RefID))
				}
			default:
				add(p, "orphan_ref", r.Hash, size, fmt.Sprintf("未知引用类型 %q（refId=%d）", r.RefType, r.RefID))
			}
		}
		// 扫描 objects/ 目录，发现没有任何对象记录的孤立物理文件（跳过 .tmp 暂存目录与非对象文件）。
		root := BlobStoreRoot(p.RootPath)
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == ".tmp" {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			name := d.Name()
			if !ValidateBlobHash(name) {
				return nil
			}
			rel, rerr := filepath.Rel(root, path)
			if rerr != nil || filepath.ToSlash(rel) != name[:2]+"/"+name {
				return nil
			}
			if _, ok := objMap[name]; !ok {
				sz := int64(0)
				if fi, ierr := d.Info(); ierr == nil {
					sz = fi.Size()
				}
				add(p, "orphan_physical_file", name, sz, fmt.Sprintf("磁盘存在未被对象表记录的孤立对象文件（%d 字节），可重新挂载/清理", sz))
			}
			return nil
		})
	}
	sort.SliceStable(rep.Issues, func(i, j int) bool {
		if rep.Issues[i].PolicyID != rep.Issues[j].PolicyID {
			return rep.Issues[i].PolicyID < rep.Issues[j].PolicyID
		}
		if rep.Issues[i].Type != rep.Issues[j].Type {
			return rep.Issues[i].Type < rep.Issues[j].Type
		}
		if rep.Issues[i].Hash != rep.Issues[j].Hash {
			return rep.Issues[i].Hash < rep.Issues[j].Hash
		}
		return rep.Issues[i].Detail < rep.Issues[j].Detail
	})
	return rep, nil
}

// RunBlobGC 执行管理员手动 GC。mode=due 仅清理已过宽限期的待回收对象；mode=zero 立即清理全部零引用对象。
func RunBlobGC(mode string, policyID uint) (*BlobGCResult, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "due" && mode != "zero" {
		return nil, errors.New("不支持的 GC 模式")
	}
	pols, err := localPoliciesForBlobAdmin(policyID)
	if err != nil {
		return nil, err
	}
	res := &BlobGCResult{Mode: mode, PolicyID: policyID, Policies: len(pols)}
	for i := range pols {
		p := &pols[i]
		if mode == "due" {
			n, freed := SweepPolicyBlobGC(p)
			res.Objects += n
			res.FreedBytes += freed
		} else {
			n, freed, err := SweepZeroRefBlobsNow(p)
			if err != nil {
				return res, err
			}
			res.Objects += n
			res.FreedBytes += freed
		}
	}
	return res, nil
}

// ValidateLocalBlobPolicy 校验策略存在且为本地类型，供管理端列表参数预校验。
func ValidateLocalBlobPolicy(policyID uint) (*model.Policy, error) {
	var p model.Policy
	if err := model.DB.First(&p, policyID).Error; err != nil {
		return nil, err
	}
	if p.Type != "local" {
		return nil, errors.New("仅本地存储策略支持 Blob 对象管理")
	}
	return &p, nil
}
