package fscore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"cloudpan/internal/model"
)

// ---- 不可变 Blob 对象存储 ----
// 物理布局：<策略根>/objects/<sha256 前 2 位>/<sha256>
// 写入统一先落到 objects/.tmp 临时文件，边写边算 SHA-256；校验后原子 rename 为最终不可变对象。
// 任何业务写入都不会原地修改已发布对象（对象文件只读；替换内容永远产生新 hash）。

var metaPolicyLocks sync.Map // policyID -> *sync.Mutex

// PolicyLock 返回策略级元数据/Blob 变更互斥锁。
// 元数据文件树、引用计数、GC 和对象提交都在该锁保护下完成，保证并发下引用不漂移。
func PolicyLock(policyID uint) *sync.Mutex {
	v, _ := metaPolicyLocks.LoadOrStore(policyID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// BlobStoreRoot 返回本地策略的对象存储根。
func BlobStoreRoot(policyRoot string) string { return filepath.Join(policyRoot, "objects") }

// InitBlobStore 初始化对象存储目录并验证可写（策略创建/启动时调用）。
func InitBlobStore(policyRoot string) error {
	if strings.TrimSpace(policyRoot) == "" {
		return errors.New("存储根目录为空")
	}
	abs, err := filepath.Abs(policyRoot)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(BlobStoreRoot(abs), ".tmp"), 0o755); err != nil {
		return fmt.Errorf("对象存储目录不可用: %w", err)
	}
	probe := filepath.Join(BlobStoreRoot(abs), ".tmp", fmt.Sprintf(".probe-%d", time.Now().UnixNano()))
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("对象存储目录不可写: %w", err)
	}
	_ = os.Remove(probe)
	return nil
}

func blobPath(policyRoot, hash string) (string, error) {
	if len(hash) != 64 {
		return "", errors.New("非法内容哈希")
	}
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", errors.New("非法内容哈希")
		}
	}
	return filepath.Join(BlobStoreRoot(policyRoot), hash[:2], hash), nil
}

// OpenBlob 打开只读对象文件。
func OpenBlob(policyRoot, hash string) (*os.File, error) {
	p, err := blobPath(policyRoot, hash)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

// BlobExists 检查对象文件是否存在且大小一致。
func BlobExists(policyRoot, hash string, size int64) bool {
	exists, actual, err := BlobPhysicalInfo(policyRoot, hash)
	return err == nil && exists && (size < 0 || actual == size)
}

// BlobPhysicalInfo 返回对象文件的物理存在性与实际大小（只读检查，不校验内容哈希）。
func BlobPhysicalInfo(policyRoot, hash string) (exists bool, size int64, err error) {
	p, err := blobPath(policyRoot, hash)
	if err != nil {
		return false, 0, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return false, 0, nil
		}
		return false, 0, err
	}
	if !fi.Mode().IsRegular() {
		return false, 0, nil
	}
	return true, fi.Size(), nil
}

// ValidateBlobHash 校验内容哈希格式（64 位小写十六进制）。
func ValidateBlobHash(hash string) bool {
	_, err := blobPath("", hash)
	return err == nil
}

// PutBlob 从流写入不可变对象。返回内容 SHA-256 与实际大小；相同内容已存在时直接复用。
func PutBlob(policyRoot string, r io.Reader) (string, int64, error) {
	root := BlobStoreRoot(policyRoot)
	tmpDir := filepath.Join(root, ".tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return "", 0, err
	}
	f, err := os.CreateTemp(tmpDir, "put-*")
	if err != nil {
		return "", 0, err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	if err != nil {
		_ = f.Close()
		return "", 0, err
	}
	if err := f.Close(); err != nil {
		return "", 0, err
	}
	hash := hex.EncodeToString(h.Sum(nil))
	if err := CommitBlobFile(policyRoot, tmp, hash, n); err != nil {
		return "", 0, err
	}
	cleanup = false
	return hash, n, nil
}

// CommitBlobFile 提交已写好的临时文件为不可变对象；hash/size 由调用方校验/计算。
// 同 hash 对象已存在时校验大小一致后丢弃临时文件，实现全站去重。
func CommitBlobFile(policyRoot, tmpPath, hash string, size int64) error {
	dst, err := blobPath(policyRoot, hash)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if fi, err := os.Stat(dst); err == nil && fi.Mode().IsRegular() {
		if fi.Size() != size {
			// 内容寻址对象已存在但大小不一致：绝不覆盖可疑对象，避免破坏其他用户的共享内容。
			return errors.New("对象已存在但大小不一致，请先校验/修复对象存储")
		}
		_ = os.Remove(tmpPath)
		return nil
	}
	// 同对象并发写入时 rename 原子覆盖等价内容安全；先 Chmod 只读，避免被误写
	_ = os.Chmod(tmpPath, 0o444)
	if err := os.Rename(tmpPath, dst); err != nil {
		// 跨文件系统兜底：复制到目标临时文件再 rename
		in, oerr := os.Open(tmpPath)
		if oerr != nil {
			return err
		}
		defer in.Close()
		dstTmp := dst + fmt.Sprintf(".incoming-%d", time.Now().UnixNano())
		out, cerr := os.Create(dstTmp)
		if cerr != nil {
			return cerr
		}
		_, cperr := io.Copy(out, in)
		clerr := out.Close()
		_ = os.Remove(tmpPath)
		if cperr != nil || clerr != nil {
			_ = os.Remove(dstTmp)
			if cperr != nil {
				return cperr
			}
			return clerr
		}
		_ = os.Chmod(dstTmp, 0o444)
		if rerr := os.Rename(dstTmp, dst); rerr != nil {
			_ = os.Remove(dstTmp)
			return rerr
		}
	}
	return nil
}

// VerifyBlob 重新流式计算对象 SHA-256，供导入器和 GC 前校验。
func VerifyBlob(policyRoot, hash string, size int64) error {
	f, err := OpenBlob(policyRoot, hash)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != hash {
		return errors.New("对象内容校验失败")
	}
	return nil
}

// DeleteBlobPhysical 删除对象文件（仅由 GC 在确认无引用后调用）。
func DeleteBlobPhysical(policyRoot, hash string) error {
	p, err := blobPath(policyRoot, hash)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(filepath.Dir(p)) // 仅当空目录时成功
	return nil
}

func blobGCGrace() time.Duration {
	h := 24
	if s := strings.TrimSpace(os.Getenv("CP_BLOB_GC_HOURS")); s != "" {
		if v, err := strconv.Atoi(s); err == nil && v >= 0 {
			h = v
		}
	}
	return time.Duration(h) * time.Hour
}

// BlobRefSetTx 在事务中把某个引用（node/version）指向指定 hash，并同步引用计数。
// 旧引用与目标 hash 相同时直接返回；不同则替换并减少旧 hash 的计数。
func BlobRefSetTx(tx *gorm.DB, policyID uint, ownerID uint, refType string, refID uint, hash string, size int64) error {
	if hash == "" || size < 0 {
		return errors.New("内容引用参数非法")
	}
	var old model.BlobRef
	hasOld := tx.Where("ref_type = ? AND ref_id = ?", refType, refID).First(&old).Error == nil
	if hasOld && old.Hash == hash && old.PolicyID == policyID {
		return nil
	}
	if hasOld {
		if err := tx.Delete(&old).Error; err != nil {
			return err
		}
		if err := syncBlobRefCountTx(tx, old.PolicyID, old.Hash); err != nil {
			return err
		}
	}
	var obj model.BlobObject
	err := tx.Where("policy_id = ? AND hash = ?", policyID, hash).First(&obj).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		obj = model.BlobObject{PolicyID: policyID, Hash: hash, Size: size, State: "active"}
		if err := tx.Create(&obj).Error; err != nil {
			// 并发下可能已被另一事务创建
			if tx.Where("policy_id = ? AND hash = ?", policyID, hash).First(&obj).Error != nil {
				return err
			}
		}
	} else {
		upd := map[string]interface{}{"state": "active", "gc_after": nil, "ref_count": gorm.Expr("ref_count")}
		if obj.Size != size {
			upd["size"] = size
		}
		if err := tx.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", policyID, hash).Updates(upd).Error; err != nil {
			return err
		}
	}
	ref := model.BlobRef{PolicyID: policyID, Hash: hash, RefType: refType, RefID: refID, OwnerID: ownerID}
	if err := tx.Create(&ref).Error; err != nil {
		return err
	}
	return syncBlobRefCountTx(tx, policyID, hash)
}

// BlobRefRemoveTx 在事务中删除引用并更新计数（0 引用进入 gc_pending 延迟回收）。
func BlobRefRemoveTx(tx *gorm.DB, refType string, refID uint) error {
	var ref model.BlobRef
	if err := tx.Where("ref_type = ? AND ref_id = ?", refType, refID).First(&ref).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if err := tx.Delete(&ref).Error; err != nil {
		return err
	}
	return syncBlobRefCountTx(tx, ref.PolicyID, ref.Hash)
}

// BlobRefRemoveHashTx 删除某策略某对象的所有引用（对象即将被该策略整体弃用时使用）。
func BlobRefRemoveHashTx(tx *gorm.DB, policyID uint, hash string) error {
	if err := tx.Where("policy_id = ? AND hash = ?", policyID, hash).Delete(&model.BlobRef{}).Error; err != nil {
		return err
	}
	return syncBlobRefCountTx(tx, policyID, hash)
}

func syncBlobRefCountTx(tx *gorm.DB, policyID uint, hash string) error {
	var n int64
	if err := tx.Model(&model.BlobRef{}).Where("policy_id = ? AND hash = ?", policyID, hash).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return tx.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", policyID, hash).
			Updates(map[string]interface{}{"ref_count": n, "state": "active", "gc_after": nil}).Error
	}
	after := time.Now().Add(blobGCGrace())
	return tx.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", policyID, hash).
		Updates(map[string]interface{}{"ref_count": 0, "state": "gc_pending", "gc_after": after}).Error
}

// MarkOrphanBlob 在元数据事务失败时登记零引用对象，交由延迟 GC 清理。
// 不直接删除物理文件：同 hash 可能刚被其他并发请求写入并准备提交，直接删会造成竞态破坏。
func MarkOrphanBlob(policyID uint, hash string, size int64) {
	if hash == "" || size < 0 {
		return
	}
	var n int64
	if model.DB.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", policyID, hash).Count(&n).Error != nil || n > 0 {
		return
	}
	after := time.Now().Add(blobGCGrace())
	_ = model.DB.Create(&model.BlobObject{PolicyID: policyID, Hash: hash, Size: size,
		RefCount: 0, State: "gc_pending", GCAfter: &after}).Error
}

// SweepPolicyBlobGC 清理某本地策略下已过宽限期的零引用对象；返回删除的对象数与释放字节数。
func SweepPolicyBlobGC(policy *model.Policy) (count int, freed int64) {
	if policy == nil || policy.Type != "local" || policy.RootPath == "" {
		return
	}
	lock := PolicyLock(policy.ID)
	lock.Lock()
	defer lock.Unlock()
	now := time.Now()
	var objs []model.BlobObject
	model.DB.Where("policy_id = ? AND state = ? AND gc_after IS NOT NULL AND gc_after <= ?", policy.ID, "gc_pending", now).Find(&objs)
	for _, obj := range objs {
		var refs int64
		model.DB.Model(&model.BlobRef{}).Where("policy_id = ? AND hash = ?", policy.ID, obj.Hash).Count(&refs)
		if refs > 0 {
			model.DB.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", policy.ID, obj.Hash).
				Updates(map[string]interface{}{"ref_count": refs, "state": "active", "gc_after": nil})
			continue
		}
		if err := DeleteBlobPhysical(policy.RootPath, obj.Hash); err != nil {
			continue
		}
		model.DB.Where("policy_id = ? AND hash = ?", policy.ID, obj.Hash).Delete(&model.BlobObject{})
		count++
		freed += obj.Size
	}
	// 清理过期临时文件
	tmpDir := filepath.Join(BlobStoreRoot(policy.RootPath), ".tmp")
	if entries, err := os.ReadDir(tmpDir); err == nil {
		for _, e := range entries {
			if info, ierr := e.Info(); ierr == nil && now.Sub(info.ModTime()) > 24*time.Hour {
				_ = os.Remove(filepath.Join(tmpDir, e.Name()))
			}
		}
	}
	return
}

// sweepZeroRefBlobsLocked 立即回收策略内已无任何引用的 Blob，调用方必须已持有 PolicyLock。
// 返回删除的对象数与释放的逻辑字节数。仍被其他用户/版本引用的共享对象会被保留。
func sweepZeroRefBlobsLocked(policy *model.Policy) (count int, freed int64, err error) {
	if policy == nil || policy.Type != "local" || policy.RootPath == "" {
		return 0, 0, nil
	}
	var objs []model.BlobObject
	if err := model.DB.Where("policy_id = ? AND ref_count = ?", policy.ID, 0).Find(&objs).Error; err != nil {
		return 0, 0, err
	}
	for _, obj := range objs {
		var refs int64
		if err := model.DB.Model(&model.BlobRef{}).Where("policy_id = ? AND hash = ?", policy.ID, obj.Hash).Count(&refs).Error; err != nil {
			return count, freed, err
		}
		if refs > 0 {
			_ = model.DB.Model(&model.BlobObject{}).Where("policy_id = ? AND hash = ?", policy.ID, obj.Hash).
				Updates(map[string]interface{}{"ref_count": refs, "state": "active", "gc_after": nil}).Error
			continue
		}
		if err := DeleteBlobPhysical(policy.RootPath, obj.Hash); err != nil {
			return count, freed, err
		}
		if err := model.DB.Where("policy_id = ? AND hash = ?", policy.ID, obj.Hash).Delete(&model.BlobObject{}).Error; err != nil {
			return count, freed, err
		}
		count++
		freed += obj.Size
	}
	return count, freed, nil
}

// SweepZeroRefBlobsNow 由管理员手动触发：在策略锁内立即删除所有零引用对象（含宽限期内对象）。
// 与定时 GC 不同，它不等待 gc_after；有引用的共享对象不会被删除。
func SweepZeroRefBlobsNow(policy *model.Policy) (int, int64, error) {
	if policy == nil || policy.Type != "local" || policy.RootPath == "" {
		return 0, 0, nil
	}
	lock := PolicyLock(policy.ID)
	lock.Lock()
	defer lock.Unlock()
	return sweepZeroRefBlobsLocked(policy)
}
