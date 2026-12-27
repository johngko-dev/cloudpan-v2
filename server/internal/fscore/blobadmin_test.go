package fscore

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"cloudpan/internal/model"
)

func TestBlobAdminOverviewListDetailAndVerify(t *testing.T) {
	e := newCommercialEnv(t)
	const shared = "commercial-shared-content-for-blob-admin-0123456789"
	const unique = "alice-only-content-for-blob-admin"
	if err := e.aDrv.CreateFile("/a.txt", strings.NewReader(shared)); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.CreateFile("/b.txt", strings.NewReader(shared)); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.CreateFile("/only.bin", strings.NewReader(unique)); err != nil {
		t.Fatal(err)
	}
	sharedHash := shaBytes([]byte(shared))
	uniqueHash := shaBytes([]byte(unique))
	sharedSize := int64(len(shared))
	uniqueSize := int64(len(unique))

	ov, err := GetBlobOverview()
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.LocalPolicies) != 1 {
		t.Fatalf("应只有 1 个本地策略，实际 %d", len(ov.LocalPolicies))
	}
	if ov.ObjectCount != 2 || ov.ObjectBytes != sharedSize+uniqueSize {
		t.Fatalf("对象统计异常: count=%d bytes=%d", ov.ObjectCount, ov.ObjectBytes)
	}
	if ov.RefCount != 3 || ov.ActiveCount != 2 || ov.ZeroRefCount != 0 || ov.PendingCount != 0 {
		t.Fatalf("引用/活跃统计异常: refs=%d active=%d zero=%d pending=%d", ov.RefCount, ov.ActiveCount, ov.ZeroRefCount, ov.PendingCount)
	}
	if ov.LogicalRefBytes != 2*sharedSize+uniqueSize || ov.DedupSavedBytes != sharedSize {
		t.Fatalf("逻辑/去重节省异常: logical=%d saved=%d", ov.LogicalRefBytes, ov.DedupSavedBytes)
	}
	if ov.PhysicalBytes != sharedSize+uniqueSize || ov.StagingBytes != 0 {
		t.Fatalf("物理/暂存统计异常: physical=%d staging=%d", ov.PhysicalBytes, ov.StagingBytes)
	}
	if ov.DedupRate <= 0 || ov.DedupRate >= 100 {
		t.Fatalf("去重率异常: %v", ov.DedupRate)
	}

	// 列表筛选
	total, items, err := ListBlobObjects(e.policy.ID, "active", "", 1, 20)
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("列表查询异常: total=%d len=%d err=%v", total, len(items), err)
	}
	_, items, err = ListBlobObjects(e.policy.ID, "", sharedHash[:12], 1, 20)
	if err != nil || len(items) != 1 || items[0].Hash != sharedHash || items[0].RefCount != 2 || items[0].OwnerCount != 2 {
		t.Fatalf("哈希筛选/引用聚合异常: %+v err=%v", items, err)
	}
	// 状态筛选应按 blob_refs 实时引用判断，不能受账本 ref_count 漂移误导。
	model.DB.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", e.policy.ID, sharedHash).Update("ref_count", 0)
	total, items, err = ListBlobObjects(e.policy.ID, "active", "", 1, 20)
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("实时 active 筛选异常: total=%d len=%d err=%v", total, len(items), err)
	}
	total, items, err = ListBlobObjects(e.policy.ID, "zero_ref", "", 1, 20)
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("实时 zero_ref 筛选异常: total=%d len=%d err=%v", total, len(items), err)
	}
	total, items, err = ListBlobObjects(e.policy.ID, "", "", 1, 20)
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("全量列表异常: total=%d len=%d err=%v", total, len(items), err)
	}

	model.DB.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", e.policy.ID, sharedHash).Update("ref_count", 2)

	// 引用来源追踪
	d, err := GetBlobDetail(e.policy.ID, sharedHash)
	if err != nil {
		t.Fatal(err)
	}
	if d.RefCountMismatch || !d.PhysicalExists || d.SizeMismatch || d.ActualRefCount != 2 {
		t.Fatalf("详情核对异常: %+v", d)
	}
	paths := map[string]string{}
	for _, r := range d.Refs {
		if r.RefType != "node" || !r.Exists || r.Trashed || r.Size != sharedSize {
			t.Fatalf("引用项异常: %+v", r)
		}
		paths[r.Owner] = r.Path
	}
	if paths["alice"] != "/a.txt" || paths["bob"] != "/b.txt" {
		t.Fatalf("引用来源路径异常: %+v", paths)
	}

	// 健康状态校验应为零问题
	rep, err := VerifyLocalBlobs(0)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 0 || len(rep.Issues) != 0 {
		t.Fatalf("健康存储不应报问题: %+v", rep)
	}

	// 注入异常：引用计数漂移、物理文件缺失、孤立物理文件、孤立引用
	model.DB.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", e.policy.ID, sharedHash).Update("ref_count", 99)
	if err := os.Remove(e.blobFile(uniqueHash)); err != nil {
		t.Fatal(err)
	}
	orphanHash := strings.Repeat("ab", 32)
	orphanDir := filepath.Join(BlobStoreRoot(e.policy.RootPath), orphanHash[:2])
	if err := os.MkdirAll(orphanDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanDir, orphanHash), []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}
	ghostHash := strings.Repeat("cd", 32)
	if err := model.DB.Create(&model.BlobRef{PolicyID: e.policy.ID, Hash: ghostHash, RefType: "node", RefID: 999999, OwnerID: e.alice.ID}).Error; err != nil {
		t.Fatal(err)
	}

	rep, err = VerifyLocalBlobs(0)
	if err != nil {
		t.Fatal(err)
	}
	wantTypes := []string{"ref_count_mismatch", "missing_physical_file", "orphan_physical_file", "missing_object_row", "orphan_ref"}
	for _, typ := range wantTypes {
		if rep.ByType[typ] == 0 {
			t.Fatalf("校验未发现 %s，实际报告: %+v", typ, rep.ByType)
		}
	}
	if rep.Total < 4 || rep.Policies != 1 {
		t.Fatalf("校验汇总异常: total=%d policies=%d", rep.Total, rep.Policies)
	}
	d, err = GetBlobDetail(e.policy.ID, sharedHash)
	if err != nil || !d.RefCountMismatch {
		t.Fatalf("详情应提示引用计数漂移: %+v err=%v", d, err)
	}
	d, err = GetBlobDetail(e.policy.ID, uniqueHash)
	if err != nil || d.PhysicalExists {
		t.Fatalf("详情应提示物理文件缺失: %+v err=%v", d, err)
	}
}

func TestBlobAdminManualGC(t *testing.T) {
	e := newCommercialEnv(t)
	const shared = "commercial-shared-gc-content"
	const unique = "alice-unique-gc-content"
	if err := e.aDrv.CreateFile("/a.txt", strings.NewReader(shared)); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.CreateFile("/b.txt", strings.NewReader(shared)); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.CreateFile("/only.bin", strings.NewReader(unique)); err != nil {
		t.Fatal(err)
	}
	sharedHash := shaBytes([]byte(shared))
	uniqueHash := shaBytes([]byte(unique))

	if err := e.aDrv.Delete("/only.bin"); err != nil {
		t.Fatal(err)
	}
	// 刚删除的零引用对象处于 24h 宽限期：到期 GC 不删，立即清理才删。
	due, err := RunBlobGC("due", e.policy.ID)
	if err != nil || due.Objects != 0 {
		t.Fatalf("到期 GC 不应删除宽限期内对象: %+v err=%v", due, err)
	}
	res, err := RunBlobGC("zero", e.policy.ID)
	if err != nil || res.Objects != 1 || res.FreedBytes != int64(len(unique)) {
		t.Fatalf("零引用 GC 应删除 1 个独占对象: %+v err=%v", res, err)
	}
	if _, err := os.Stat(e.blobFile(uniqueHash)); !os.IsNotExist(err) {
		t.Fatalf("独占对象物理文件应已删除: %v", err)
	}
	var cnt int64
	model.DB.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", e.policy.ID, uniqueHash).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("独占对象记录应已删除")
	}
	// 共享对象仍被两个用户引用，必须保留。
	if _, err := os.Stat(e.blobFile(sharedHash)); err != nil {
		t.Fatalf("共享对象不应被删: %v", err)
	}
	if err := e.aDrv.Delete("/a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.Delete("/b.txt"); err != nil {
		t.Fatal(err)
	}
	res, err = RunBlobGC("zero", 0)
	if err != nil || res.Objects != 1 || res.FreedBytes != int64(len(shared)) || res.Policies != 1 {
		t.Fatalf("全部策略零引用 GC 应删除共享对象: %+v err=%v", res, err)
	}
	if _, err := os.Stat(e.blobFile(sharedHash)); !os.IsNotExist(err) {
		t.Fatalf("共享对象最后一个引用释放后应删除物理文件: %v", err)
	}
	if _, err := RunBlobGC("unknown", 0); err == nil {
		t.Fatal("非法 GC 模式应报错")
	}
	ov, err := GetBlobOverview()
	if err != nil {
		t.Fatal(err)
	}
	if ov.ObjectCount != 0 || ov.PhysicalBytes != 0 || ov.RefCount != 0 {
		t.Fatalf("GC 后统计应归零: %+v", ov)
	}
}

func TestVerifyDetectsOrphanRefs(t *testing.T) {
	e := newCommercialEnv(t)
	const content = "orphan-ref-detection-content"
	if err := e.aDrv.CreateFile("/orphan.txt", strings.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	rep, err := VerifyLocalBlobs(e.policy.ID)
	if err != nil || rep.Total != 0 {
		t.Fatalf("健康存储不应报孤立引用: %+v err=%v", rep, err)
	}
	var node model.FsNode
	if err := model.DB.Where("policy_id = ? AND owner_id = ? AND name = ?", e.policy.ID, e.alice.ID, "orphan.txt").First(&node).Error; err != nil {
		t.Fatal(err)
	}
	var nodeRef model.BlobRef
	if err := model.DB.Where("ref_type = ? AND ref_id = ?", "node", node.ID).First(&nodeRef).Error; err != nil {
		t.Fatal(err)
	}
	// 模拟元数据异常丢失：节点行被删但引用台账未清理。
	if err := model.DB.Delete(&model.FsNode{}, node.ID).Error; err != nil {
		t.Fatal(err)
	}
	const missingVersionID = uint(888888)
	const missingUnknownID = uint(888889)
	vref := model.BlobRef{PolicyID: e.policy.ID, Hash: nodeRef.Hash, RefType: "version", RefID: missingVersionID, OwnerID: e.alice.ID}
	if err := model.DB.Create(&vref).Error; err != nil {
		t.Fatal(err)
	}
	lref := model.BlobRef{PolicyID: e.policy.ID, Hash: nodeRef.Hash, RefType: "legacy", RefID: missingUnknownID, OwnerID: e.alice.ID}
	if err := model.DB.Create(&lref).Error; err != nil {
		t.Fatal(err)
	}

	rep, err = VerifyLocalBlobs(e.policy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ByType["orphan_ref"] != 3 {
		t.Fatalf("应收录 3 条孤立引用，实际 %+v", rep.ByType)
	}
	var details []string
	for _, is := range rep.Issues {
		if is.Type == "orphan_ref" {
			details = append(details, is.Detail)
		}
	}
	joined := strings.Join(details, " | ")
	for _, want := range []string{
		"节点引用指向不存在的文件节点",
		"版本引用指向不存在的历史版本",
		"未知引用类型",
		"refId=" + strconv.FormatUint(uint64(node.ID), 10),
		"refId=888888",
		"refId=888889",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("孤立引用说明缺少 %q: %s", want, joined)
		}
	}
	// 清掉孤立引用后，回收站中的节点仍应视为存在引用目标，不应误报孤立引用。
	if err := model.DB.Delete(&model.BlobRef{}, []uint{nodeRef.ID, vref.ID, lref.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.CreateFile("/trash.txt", strings.NewReader("trashed-node-keeps-ref")); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.Delete("/trash.txt"); err != nil {
		t.Fatal(err)
	}
	rep, err = VerifyLocalBlobs(e.policy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ByType["orphan_ref"] != 0 {
		t.Fatalf("回收站节点引用不应误报孤立引用: %+v", rep.ByType)
	}
}
