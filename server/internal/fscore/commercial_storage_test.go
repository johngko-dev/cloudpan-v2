package fscore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"cloudpan/internal/model"
)

type commercialEnv struct {
	policy *model.Policy
	alice  *model.User
	bob    *model.User
	aDrv   *MetaDriver
	bDrv   *MetaDriver
}

func newCommercialEnv(t *testing.T) *commercialEnv {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	var p model.Policy
	if err := model.DB.Where("letter = ?", "C").First(&p).Error; err != nil {
		t.Fatal(err)
	}
	alice := &model.User{Username: "alice", PasswordHash: "x", Role: "user", GroupID: 1}
	if err := model.DB.Create(alice).Error; err != nil {
		t.Fatal(err)
	}
	bob := &model.User{Username: "bob", PasswordHash: "x", Role: "user", GroupID: 1}
	if err := model.DB.Create(bob).Error; err != nil {
		t.Fatal(err)
	}
	aDrv := &MetaDriver{PolicyID: p.ID, Root: p.RootPath, OwnerID: alice.ID}
	bDrv := &MetaDriver{PolicyID: p.ID, Root: p.RootPath, OwnerID: bob.ID}
	return &commercialEnv{policy: &p, alice: alice, bob: bob, aDrv: aDrv, bDrv: bDrv}
}

func (e *commercialEnv) blobFile(hash string) string {
	return filepath.Join(BlobStoreRoot(e.policy.RootPath), hash[:2], hash)
}

func (e *commercialEnv) objectFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	root := filepath.Join(BlobStoreRoot(e.policy.RootPath))
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() && filepath.Base(filepath.Dir(p)) != ".tmp" {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func (e *commercialEnv) read(t *testing.T, drv Driver, vp string) string {
	t.Helper()
	f, err := drv.Open(vp)
	if err != nil {
		t.Fatalf("open %s: %v", vp, err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("read %s: %v", vp, err)
	}
	return string(b)
}

func shaBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// 多用户上传相同内容：元数据各自独立、物理对象只有一份；逻辑配额分别计费；秒传归属按用户隔离。
func TestCommercialSharedBlobAcrossUsersLogicalQuota(t *testing.T) {
	e := newCommercialEnv(t)
	const content = "same-commercial-file-content-0123456789"
	const size = int64(len(content))
	if err := e.aDrv.CreateFile("/a.txt", bytes.NewBufferString(content)); err != nil {
		t.Fatal(err)
	}
	hash := shaBytes([]byte(content))
	if _, err := e.aDrv.NodeAt("/a.txt"); err != nil {
		t.Fatal(err)
	}
	if LocalHashOwned(e.policy, e.alice.ID, hash, size) != true {
		t.Fatal("Alice 上传后应拥有该 hash 的秒传资格")
	}
	if LocalHashOwned(e.policy, e.bob.ID, hash, size) != true {
		t.Fatal("同策略本地 Blob 池应按内容 SHA-256 允许 Bob 秒传")
	}
	if err := e.bDrv.CreateFile("/b.txt", bytes.NewBufferString(content)); err != nil {
		t.Fatal(err)
	}
	if LocalHashOwned(e.policy, e.bob.ID, hash, size) != true {
		t.Fatal("Bob 实际上传后应拥有自己的秒传资格")
	}
	objs := e.objectFiles(t)
	if len(objs) != 1 {
		t.Fatalf("相同内容全站应只有 1 个物理对象，实际 %d: %v", len(objs), objs)
	}
	if v, err := os.ReadFile(e.blobFile(hash)); err != nil || string(v) != content {
		t.Fatalf("物理对象内容异常: %v %q", err, v)
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.alice.ID); got != size {
		t.Fatalf("Alice 逻辑配额应为 %d，实际 %d", size, got)
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.bob.ID); got != size {
		t.Fatalf("Bob 逻辑配额应为 %d，实际 %d", size, got)
	}
	if used, total, err := e.aDrv.Quota(); err != nil || used != size || total <= 0 {
		t.Fatalf("Alice Quota 结果异常: used=%d total=%d err=%v", used, total, err)
	}
	if used, total, err := e.bDrv.Quota(); err != nil || used != size || total <= 0 {
		t.Fatalf("Bob Quota 结果异常: used=%d total=%d err=%v", used, total, err)
	}
	if err := ReconcileLocalPoliciesAndUsers(); err != nil {
		t.Fatal(err)
	}
	totalLogical, physical, _, err := ReconcileLocalPolicyUsage(e.policy)
	if err != nil {
		t.Fatal(err)
	}
	if totalLogical != 2*size || physical != size {
		t.Fatalf("策略统计应为逻辑 %d / 物理 %d，实际 %d / %d", 2*size, size, totalLogical, physical)
	}
	if got := e.read(t, e.aDrv, "/a.txt"); got != content {
		t.Fatalf("Alice 读取内容被影响: %q", got)
	}
	if got := e.read(t, e.bDrv, "/b.txt"); got != content {
		t.Fatalf("Bob 读取内容异常: %q", got)
	}
}

// Bob 覆盖自己的同名文件不得影响 Alice；版本恢复零拷贝且保持共享引用。
func TestCommercialOverwriteAndVersionRestoreIsolation(t *testing.T) {
	e := newCommercialEnv(t)
	const v1 = "version-one-shared"
	const v2 = "version-two-bob-only"
	if err := e.aDrv.CreateFile("/a.txt", bytes.NewBufferString(v1)); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.CreateFile("/b.txt", bytes.NewBufferString(v1)); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.CreateFile("/b.txt", bytes.NewBufferString(v2)); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, e.aDrv, "/a.txt"); got != v1 {
		t.Fatalf("Bob 覆盖后 Alice 内容不应变化，实际 %q", got)
	}
	if got := e.read(t, e.bDrv, "/b.txt"); got != v2 {
		t.Fatalf("Bob 当前内容应为 v2，实际 %q", got)
	}
	if len(e.objectFiles(t)) != 2 {
		t.Fatalf("应保留旧共享对象与 Bob 新对象共 2 份，实际 %d", len(e.objectFiles(t)))
	}
	bn, err := e.bDrv.NodeAt("/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	var vers []model.FileVersion
	if err := model.DB.Where("node_id = ?", bn.ID).Order("id ASC").Find(&vers).Error; err != nil || len(vers) != 1 {
		t.Fatalf("应生成 1 条文件历史版本，实际 %d err=%v", len(vers), err)
	}
	if err := e.bDrv.RestoreVersionAt("/b.txt", vers[0].BlobHash, vers[0].Size, e.bob.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, e.bDrv, "/b.txt"); got != v1 {
		t.Fatalf("恢复版本后 Bob 内容应为 v1，实际 %q", got)
	}
	if len(e.objectFiles(t)) != 2 {
		t.Fatalf("版本恢复应为零拷贝，不应产生新物理对象，实际 %d", len(e.objectFiles(t)))
	}
	if err := ReconcileLocalPoliciesAndUsers(); err != nil {
		t.Fatal(err)
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.bob.ID); got != int64(len(v1)) {
		t.Fatalf("Bob 恢复版本后逻辑占用应为 v1 大小 %d，实际 %d", len(v1), got)
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.alice.ID); got != int64(len(v1)) {
		t.Fatalf("Alice 逻辑占用不应受 Bob 操作影响，实际 %d", got)
	}
}

// 删除/清空/GC 引用生命周期：还有任何用户引用时物理对象绝不删除；零引用进入待 GC，到期才清物理。
func TestCommercialDeleteRecycleGCReferenceLifecycle(t *testing.T) {
	e := newCommercialEnv(t)
	shared := "shared-content-for-delete-lifecycle"
	unique := "unique-bob-content-for-gc"
	if err := e.aDrv.CreateFile("/shared-a.txt", bytes.NewBufferString(shared)); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.CreateFile("/shared-b.txt", bytes.NewBufferString(shared)); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.CreateFile("/docs/unique.txt", bytes.NewBufferString(unique)); err != nil {
		t.Fatal(err)
	}
	sharedHash, uniqueHash := shaBytes([]byte(shared)), shaBytes([]byte(unique))
	// 回收站软删除并恢复：内容与配额保持
	item, err := e.bDrv.TrashEntry("/docs/unique.txt", e.bob.ID)
	if err != nil || item == nil {
		t.Fatalf("移入回收站失败: %v", err)
	}
	if _, err := e.bDrv.Stat("/docs/unique.txt"); err == nil {
		t.Fatal("进入回收站后原路径不应仍可见")
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.bob.ID); got != int64(len(shared)+len(unique)) {
		t.Fatalf("回收站文件应继续计入逻辑配额，实际 %d", got)
	}
	if err := RestoreRecycleItem(item); err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	if got := e.read(t, e.bDrv, "/docs/unique.txt"); got != unique {
		t.Fatalf("恢复内容异常: %q", got)
	}
	// 再次移入回收站并永久清除 → 零引用 → 待 GC（物理暂存）
	item, err = e.bDrv.TrashEntry("/docs/unique.txt", e.bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := PurgeRecycleItem(item); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.blobFile(uniqueHash)); err != nil {
		t.Fatalf("零引用对象应暂存等待 GC 到期，不应在删除事务内立即物理删除: %v", err)
	}
	var bo model.BlobObject
	if err := model.DB.Where("policy_id = ? AND hash = ?", e.policy.ID, uniqueHash).First(&bo).Error; err != nil || bo.State != "gc_pending" {
		t.Fatalf("对象应为 gc_pending，实际 state=%q err=%v", bo.State, err)
	}
	if err := ReconcileLocalPoliciesAndUsers(); err != nil {
		t.Fatal(err)
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.bob.ID); got != int64(len(shared)) {
		t.Fatalf("永久删除后 Bob 逻辑配额应只余共享文件大小 %d，实际 %d", len(shared), got)
	}
	// 共享内容 Bob 删除后 Alice 仍引用：绝不 gc_pending / 不删物理文件
	sharedBob, err := e.bDrv.TrashEntry("/shared-b.txt", e.bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := PurgeRecycleItem(sharedBob); err != nil {
		t.Fatal(err)
	}
	var boShared model.BlobObject
	if err := model.DB.Where("policy_id = ? AND hash = ?", e.policy.ID, sharedHash).First(&boShared).Error; err != nil || boShared.State != "active" {
		t.Fatalf("仍有 Alice 引用时共享对象必须保持 active，实际 state=%q err=%v", boShared.State, err)
	}
	if err := VerifyBlob(e.policy.RootPath, sharedHash, int64(len(shared))); err != nil {
		t.Fatalf("共享物理对象被误删/损坏: %v", err)
	}
	if got := e.read(t, e.aDrv, "/shared-a.txt"); got != shared {
		t.Fatalf("Alice 共享文件读取异常: %q", got)
	}
	// 强制 GC 到期并清扫：仅 unique 零引用对象被清，共享对象保留
	if err := model.DB.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", e.policy.ID, uniqueHash).
		Update("gc_after", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	removed, freed := SweepPolicyBlobGC(e.policy)
	if removed != 1 || freed != int64(len(unique)) {
		t.Fatalf("GC 应清理 1 个 unique 对象释放 %d 字节，实际 removed=%d freed=%d", len(unique), removed, freed)
	}
	if _, err := os.Stat(e.blobFile(uniqueHash)); !os.IsNotExist(err) {
		t.Fatalf("GC 后 unique 物理对象应删除: %v", err)
	}
	if err := VerifyBlob(e.policy.RootPath, sharedHash, int64(len(shared))); err != nil {
		t.Fatalf("GC 不应删除仍被 Alice 引用的对象: %v", err)
	}
	if len(e.objectFiles(t)) != 1 {
		t.Fatalf("GC 后应只剩共享对象 1 个，实际 %d", len(e.objectFiles(t)))
	}
}

// 删除用户必须同步释放其独占的物理对象（不等 24 小时 GC），同时保留其他用户引用的共享对象。
func TestCommercialPurgeUserReleasesExclusiveAndKeepsSharedImmediately(t *testing.T) {
	e := newCommercialEnv(t)
	shared := "purge-user-shared-content"
	unique := "purge-user-bob-only-content"
	if err := e.aDrv.CreateFile("/a.txt", bytes.NewBufferString(shared)); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.CreateFile("/b.txt", bytes.NewBufferString(shared)); err != nil {
		t.Fatal(err)
	}
	if err := e.bDrv.CreateFile("/only.txt", bytes.NewBufferString(unique)); err != nil {
		t.Fatal(err)
	}
	sharedHash, uniqueHash := shaBytes([]byte(shared)), shaBytes([]byte(unique))
	if _, err := os.Stat(e.blobFile(uniqueHash)); err != nil {
		t.Fatalf("前置：Bob 独占对象应存在: %v", err)
	}
	if err := PurgeUserLocalData(e.policy.ID, e.bob.ID); err != nil {
		t.Fatalf("清理 Bob 本地数据失败: %v", err)
	}
	if _, err := os.Stat(e.blobFile(uniqueHash)); !os.IsNotExist(err) {
		t.Fatalf("删除用户后独占对象应立即从磁盘删除，实际 err=%v", err)
	}
	var bo model.BlobObject
	if err := model.DB.Where("policy_id = ? AND hash = ?", e.policy.ID, uniqueHash).First(&bo).Error; err == nil {
		t.Fatal("删除用户后独占对象记录应删除")
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.bob.ID); got != 0 {
		t.Fatalf("删除用户后逻辑占用应为 0，实际 %d", got)
	}
	if err := VerifyBlob(e.policy.RootPath, sharedHash, int64(len(shared))); err != nil {
		t.Fatalf("Alice 仍在引用的共享对象不应被删除: %v", err)
	}
	if got := e.read(t, e.aDrv, "/a.txt"); got != shared {
		t.Fatalf("Alice 共享文件读取异常: %q", got)
	}
	if err := PurgeUserLocalData(e.policy.ID, e.alice.ID); err != nil {
		t.Fatalf("清理 Alice 本地数据失败: %v", err)
	}
	if _, err := os.Stat(e.blobFile(sharedHash)); !os.IsNotExist(err) {
		t.Fatalf("最后一个引用删除后共享对象应立即释放，实际 err=%v", err)
	}
	if len(e.objectFiles(t)) != 0 {
		t.Fatalf("全部用户删除后应无物理对象残留，实际 %d", len(e.objectFiles(t)))
	}
}

// 本地复制/移动为元数据操作：复制共享对象不新增物理数据，逻辑配额按用户文件数增加。
func TestCommercialCopyMoveReferencesAndQuota(t *testing.T) {
	e := newCommercialEnv(t)
	const content = "copy-move-shared-content"
	const size = int64(len(content))
	if err := e.aDrv.CreateFile("/orig.txt", bytes.NewBufferString(content)); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.Mkdir("/dest"); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.Copy("/orig.txt", "/dest"); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, e.aDrv, "/dest/orig.txt"); got != content {
		t.Fatalf("复制后内容异常: %q", got)
	}
	if len(e.objectFiles(t)) != 1 {
		t.Fatalf("复制应只增加元数据引用，物理对象仍为 1，实际 %d", len(e.objectFiles(t)))
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.alice.ID); got != 2*size {
		t.Fatalf("复制后 Alice 逻辑占用应为 %d，实际 %d", 2*size, got)
	}
	// 目标已有同名文件：MoveOverwrite 零拷贝替换，且不影响源引用统计
	if err := e.aDrv.CreateFile("/dest/moved.txt", bytes.NewBufferString("old-target")); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.CreateFile("/moved.txt", bytes.NewBufferString(content)); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.MoveOverwrite("/moved.txt", "/dest", e.alice.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, e.aDrv, "/dest/moved.txt"); got != content {
		t.Fatalf("覆盖移动后内容应为源内容，实际 %q", got)
	}
	if _, err := e.aDrv.Stat("/moved.txt"); err == nil {
		t.Fatal("移动后源路径不应存在")
	}
	// 逻辑配额 = 全部活动+回收站节点逻辑大小之和（不按去重物理大小）
	var expected int64
	model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND owner_id = ?", e.policy.ID, e.alice.ID).
		Select("COALESCE(SUM(size),0)").Scan(&expected)
	if got := OwnerLogicalUsage(e.policy.ID, e.alice.ID); got != expected || expected < 3*size {
		t.Fatalf("移动后逻辑用量不一致: got=%d expected=%d", got, expected)
	}
	// 确保移动后的内容物理对象仍只有一份 content
	var refs int64
	hash := shaBytes([]byte(content))
	if err := model.DB.Model(&model.BlobRef{}).Where("policy_id = ? AND hash = ?", e.policy.ID, hash).Count(&refs).Error; err != nil {
		t.Fatal(err)
	}
	if refs < 3 {
		t.Fatalf("content 应有至少 3 个逻辑节点引用，实际 %d", refs)
	}
	if err := VerifyBlob(e.policy.RootPath, hash, size); err != nil {
		t.Fatal(err)
	}
}

// PutBlob 并发上传同一内容：所有调用成功、相同 hash、全站只落一份物理对象。
func TestCommercialConcurrentPutBlobSinglePhysicalObject(t *testing.T) {
	root := t.TempDir()
	if err := InitBlobStore(root); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("concurrent-blob-same-content-"), 1024) // ~32KB
	want := shaBytes(payload)
	const workers = 24
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	hashCh := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, n, err := PutBlob(root, bytes.NewReader(payload))
			if err != nil {
				errCh <- err
				return
			}
			if h != want || n != int64(len(payload)) {
				errCh <- fmt.Errorf("hash/size mismatch: %s/%d", h, n)
				return
			}
			hashCh <- h
		}()
	}
	wg.Wait()
	close(errCh)
	close(hashCh)
	for err := range errCh {
		t.Fatal(err)
	}
	count := 0
	_ = filepath.Walk(BlobStoreRoot(root), func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() && filepath.Base(filepath.Dir(p)) != ".tmp" {
			count++
		}
		return nil
	})
	if count != 1 {
		t.Fatalf("并发写同一内容应只保留 1 个物理对象，实际 %d", count)
	}
	if err := VerifyBlob(root, want, int64(len(payload))); err != nil {
		t.Fatalf("并发后对象内容校验失败: %v", err)
	}
}

// 同 hash 已存在但大小异常：CommitBlobFile 必须拒绝且不得覆盖可疑对象。
func TestCommercialCommitBlobFileRefusesSizeMismatchWithoutOverwrite(t *testing.T) {
	root := t.TempDir()
	if err := InitBlobStore(root); err != nil {
		t.Fatal(err)
	}
	good := []byte("good-content")
	gh := shaBytes(good)
	if h, n, err := PutBlob(root, bytes.NewReader(good)); err != nil || h != gh || n != int64(len(good)) {
		t.Fatalf("prepare blob: %s %d %v", h, n, err)
	}
	tmp, err := os.CreateTemp(filepath.Join(BlobStoreRoot(root), ".tmp"), "bad-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmp.Write([]byte("different-larger-payload")); err != nil {
		t.Fatal(err)
	}
	_ = tmp.Close()
	if err := CommitBlobFile(root, tmp.Name(), gh, int64(len("different-larger-payload"))); err == nil {
		t.Fatal("已存在对象大小与提交声明不一致时应拒绝提交")
	}
	if err := VerifyBlob(root, gh, int64(len(good))); err != nil {
		t.Fatalf("可疑提交不得覆盖已有共享对象: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(BlobStoreRoot(root), gh[:2], gh)); string(got) != string(good) {
		t.Fatalf("已有对象内容被覆盖: %q", got)
	}
}

// 旧 POSIX 目录导入：保持目录树/用户名映射；重复内容去重；统计与源一致；抽样校验通过。
func TestLegacyImportDeduplicatesAndVerifies(t *testing.T) {
	e := newCommercialEnv(t)
	src := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const dup = "legacy-same-content-across-users"
	mustWrite("alice/docs/a.txt", dup)
	mustWrite("alice/empty.tar", "")
	mustWrite("bob/b.txt", dup)
	mustWrite("bob/sub/deep.txt", "bob-deep-content")
	mustWrite("unknown/x.txt", "must-skip")
	mustWrite("alice/.versions/v1.bin", "skip-version")
	rep, err := ImportLegacyLocal(e.policy, src, false, nil)
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if rep.Files != 4 || rep.ImportedFiles != 4 || rep.VerifiedFiles != 4 || rep.VerifiedSamples < 2 {
		t.Fatalf("导入统计异常: %+v", rep)
	}
	if rep.ImportedObjects != 3 {
		t.Fatalf("两用户相同内容应去重为 3 个物理对象，实际 %d", rep.ImportedObjects)
	}
	if len(e.objectFiles(t)) != 3 {
		t.Fatalf("磁盘对象数应为 3，实际 %d", len(e.objectFiles(t)))
	}
	if got := e.read(t, e.aDrv, "/docs/a.txt"); got != dup {
		t.Fatalf("alice 导入内容异常: %q", got)
	}
	if got := e.read(t, e.bDrv, "/b.txt"); got != dup {
		t.Fatalf("bob 导入内容异常: %q", got)
	}
	if got := e.read(t, e.bDrv, "/sub/deep.txt"); got != "bob-deep-content" {
		t.Fatalf("bob 深层文件异常: %q", got)
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.alice.ID); got != int64(len(dup)) {
		t.Fatalf("alice 逻辑用量异常: %d", got)
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.bob.ID); got != int64(len(dup)+len("bob-deep-content")) {
		t.Fatalf("bob 逻辑用量异常: %d", got)
	}
	if _, err := os.Stat(filepath.Join(src, "alice/docs/a.txt")); err != nil {
		t.Fatalf("导入器不应修改或移动源目录: %v", err)
	}
	// 重复导入必须被拒绝，避免元数据混合
	if _, err := ImportLegacyLocal(e.policy, src, false, nil); err == nil {
		t.Fatal("已有元数据时重复导入应被拒绝")
	}
	// dry-run 不写入元数据
	var before int64
	model.DB.Model(&model.FsNode{}).Where("policy_id = ?", e.policy.ID).Count(&before)
	if _, err := ImportLegacyLocal(e.policy, src, true, nil); err != nil {
		t.Fatalf("dry-run 失败: %v", err)
	}
	var after int64
	model.DB.Model(&model.FsNode{}).Where("policy_id = ?", e.policy.ID).Count(&after)
	if after != before {
		t.Fatalf("dry-run 不应写入元数据: %d -> %d", before, after)
	}
}

// 跨用户秒传判定 + InstantPut：Bob 不传任何字节即可在自己的命名空间建立同内容节点，
// 物理对象仍只有一份，双方逻辑配额分别计费。
func TestCommercialCrossUserInstantInitAndPut(t *testing.T) {
	e := newCommercialEnv(t)
	const content = "cross-user-instant-upload-content"
	const size = int64(len(content))
	// 先由 Alice 真实上传建立 Blob
	if err := e.aDrv.CreateFile("/alice.txt", bytes.NewBufferString(content)); err != nil {
		t.Fatal(err)
	}
	realHash := shaBytes([]byte(content))
	svc := &Service{TmpDir: filepath.Join(t.TempDir(), "tmp")}
	sess, _, instant, err := svc.InitUpload(e.bob.ID, 0, e.policy.ID, "/", "bob.txt", size, 8<<20, realHash)
	if err != nil || sess != nil || !instant {
		t.Fatalf("Bob 对同内容 InitUpload 应直接秒传: sess=%v instant=%v err=%v", sess, instant, err)
	}
	if err := e.bDrv.InstantPut("/bob.txt", realHash, size, e.bob.ID); err != nil {
		t.Fatalf("Bob InstantPut 失败: %v", err)
	}
	if got := e.read(t, e.bDrv, "/bob.txt"); got != content {
		t.Fatalf("Bob 秒传文件内容异常: %q", got)
	}
	if len(e.objectFiles(t)) != 1 {
		t.Fatalf("同内容应只有 1 个物理对象，实际 %d", len(e.objectFiles(t)))
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.bob.ID); got != size {
		t.Fatalf("Bob 逻辑配额应为 %d，实际 %d", size, got)
	}
	if got := OwnerLogicalUsage(e.policy.ID, e.alice.ID); got != size {
		t.Fatalf("Alice 逻辑配额应为 %d，实际 %d", size, got)
	}
}
