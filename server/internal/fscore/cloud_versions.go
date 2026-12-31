package fscore

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"cloudpan/internal/model"
)

// ---- 云盘（百度网盘 / 阿里云盘）Office 在线编辑历史版本 ----
// 版本内容以云盘服务端复制方式存放在 <隔离根>/.cloudpan_versions/<用户ID>/<文件Key>/v<N>/<原文件名>，
// 服务器只保存 file_versions 元数据（RemotePath/FileKey），不保留任何版本副本缓存。

type cloudScopeAccessor interface {
	BaseDriver() Driver
	RealPath(string) (string, error)
}

// CloudAdminGuardDriver 管理员全盘云盘驱动保护层：拒绝通过文件接口直接访问 .cloudpan_versions 隐藏版本目录
// （列表已过滤，这里防止直接拼路径下载/写入/删除）。内部版本逻辑通过 BaseDriver() 取未包装底层驱动。
type CloudAdminGuardDriver struct {
	base Driver
}

// NewCloudAdminGuardDriver 包装管理员全盘云盘驱动，禁止通过文件路径直接访问隐藏版本目录。
func NewCloudAdminGuardDriver(base Driver) *CloudAdminGuardDriver {
	return &CloudAdminGuardDriver{base: base}
}

func (d *CloudAdminGuardDriver) guardPath(vp string) (string, error) {
	c, err := Clean(vp)
	if err != nil {
		return "", err
	}
	for _, seg := range strings.Split(c, "/") {
		if seg == CloudVersionDirName {
			return "", errors.New("禁止访问系统保留目录")
		}
	}
	return c, nil
}

func (d *CloudAdminGuardDriver) BaseDriver() Driver { return d.base }
func (d *CloudAdminGuardDriver) RealPath(vp string) (string, error) { return d.guardPath(vp) }
func (d *CloudAdminGuardDriver) List(dir string) ([]Entry, error) {
	c, err := d.guardPath(dir)
	if err != nil {
		return nil, err
	}
	items, err := d.base.List(c)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(items))
	for _, it := range items {
		if it.Name == CloudVersionDirName || it.Name == CloudTrashDirName {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}
func (d *CloudAdminGuardDriver) Stat(p string) (*Entry, error) {
	c, err := d.guardPath(p)
	if err != nil {
		return nil, err
	}
	return d.base.Stat(c)
}
func (d *CloudAdminGuardDriver) Mkdir(dir string) error {
	c, err := d.guardPath(dir)
	if err != nil {
		return err
	}
	return d.base.Mkdir(c)
}
func (d *CloudAdminGuardDriver) Rename(p, newName string) error {
	c, err := d.guardPath(p)
	if err != nil {
		return err
	}
	return d.base.Rename(c, newName)
}
func (d *CloudAdminGuardDriver) Move(src, dstDir string) error {
	cs, err := d.guardPath(src)
	if err != nil {
		return err
	}
	cd, err := d.guardPath(dstDir)
	if err != nil {
		return err
	}
	return d.base.Move(cs, cd)
}
func (d *CloudAdminGuardDriver) Copy(src, dstDir string) error {
	cs, err := d.guardPath(src)
	if err != nil {
		return err
	}
	cd, err := d.guardPath(dstDir)
	if err != nil {
		return err
	}
	return d.base.Copy(cs, cd)
}
func (d *CloudAdminGuardDriver) Delete(p string) error {
	c, err := d.guardPath(p)
	if err != nil {
		return err
	}
	return d.base.Delete(c)
}
func (d *CloudAdminGuardDriver) Open(p string) (ReadSeekCloser, error) {
	c, err := d.guardPath(p)
	if err != nil {
		return nil, err
	}
	return d.base.Open(c)
}
func (d *CloudAdminGuardDriver) CreateFile(p string, r io.Reader) error {
	c, err := d.guardPath(p)
	if err != nil {
		return err
	}
	return d.base.CreateFile(c, r)
}
func (d *CloudAdminGuardDriver) DirectURL(p string) (string, error) {
	c, err := d.guardPath(p)
	if err != nil {
		return "", err
	}
	return d.base.DirectURL(c)
}
func (d *CloudAdminGuardDriver) Quota() (int64, int64, error) { return d.base.Quota() }
func (d *CloudAdminGuardDriver) Capabilities() Cap            { return d.base.Capabilities() }

// CloudRawAndReal 返回未包装的底层云盘驱动与真实物理路径。
// 普通用户的 CloudUserScopeDriver 会还原为 ScopeDir + 虚拟路径；管理员/基础驱动直接返回规整路径。
func CloudRawAndReal(d Driver, vp string) (Driver, string, error) {
	c, err := Clean(vp)
	if err != nil {
		return nil, "", err
	}
	if sc, ok := d.(cloudScopeAccessor); ok {
		real, rerr := sc.RealPath(c)
		if rerr != nil {
			return nil, "", rerr
		}
		return sc.BaseDriver(), real, nil
	}
	return d, c, nil
}

// CloudVersionRootOf 返回云盘策略的隐藏版本根目录：<隔离根>/.cloudpan_versions。
func CloudVersionRootOf(p *model.Policy) string {
	return path.Join(IsolationRootOf(p), CloudVersionDirName)
}

// CloudVersionOwnerIDOfPath 从真实路径推导版本所属用户 ID：
// 路径位于 <隔离根>/<uid>_<name>/ 或 <隔离根>/u<uid>/ 下时取目录前缀中的 uid；否则使用 fallback（编辑者/操作者）。
func CloudVersionOwnerIDOfPath(p *model.Policy, realPath string, fallback uint) uint {
	root := IsolationRootOf(p)
	prefix := root + "/"
	if root == "/" {
		prefix = "/"
	}
	if strings.HasPrefix(realPath, prefix) {
		rest := strings.TrimPrefix(realPath, prefix)
		first := strings.SplitN(rest, "/", 2)[0]
		if first != "" && first != CloudVersionDirName && first != CloudTrashDirName {
			if i := strings.IndexByte(first, '_'); i > 0 {
				if id, err := strconv.ParseUint(first[:i], 10, 32); err == nil && id > 0 {
					return uint(id)
				}
			}
			if strings.HasPrefix(first, "u") && len(first) > 1 {
				if id, err := strconv.ParseUint(first[1:], 10, 32); err == nil && id > 0 {
					return uint(id)
				}
			}
		}
	}
	return fallback
}

// NewCloudVersionFileKey 生成云端版本组标识（短随机十六进制，重命名/移动不变）。
func NewCloudVersionFileKey() (string, error) {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// ListCloudVersions 查询某云盘文件的全部云端历史版本（按版本号倒序）。
func ListCloudVersions(policyID uint, realPath string) ([]model.FileVersion, error) {
	var vers []model.FileVersion
	err := model.DB.Where("policy_id = ? AND path = ? AND remote_path <> ''", policyID, realPath).
		Order("version DESC").Find(&vers).Error
	return vers, err
}

// LatestCloudVersion 返回某云盘文件的最新云端版本记录；没有时返回 gorm.ErrRecordNotFound。
func LatestCloudVersion(policyID uint, realPath string) (*model.FileVersion, error) {
	var v model.FileVersion
	err := model.DB.Where("policy_id = ? AND path = ? AND remote_path <> ''", policyID, realPath).
		Order("version DESC").First(&v).Error
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// CloudVersionsUnderPath 返回某云盘路径（单文件或目录前缀）下的云端版本记录。
func CloudVersionsUnderPath(policyID uint, realPath string, includeSubtree bool) ([]model.FileVersion, error) {
	var all []model.FileVersion
	if err := model.DB.Where("policy_id = ? AND remote_path <> ''", policyID).Find(&all).Error; err != nil {
		return nil, err
	}
	out := make([]model.FileVersion, 0)
	prefix := realPath + "/"
	for _, v := range all {
		if v.Path == realPath || (includeSubtree && strings.HasPrefix(v.Path, prefix)) {
			out = append(out, v)
		}
	}
	return out, nil
}

// CloudVersionsForPolicy 返回某策略的全部云端版本记录（供巡检/保留策略清理使用）。
func CloudVersionsForPolicy(policyID uint) ([]model.FileVersion, error) {
	var rows []model.FileVersion
	err := model.DB.Where("policy_id = ? AND remote_path <> ''", policyID).Order("user_id ASC, path ASC, version ASC").Find(&rows).Error
	return rows, err
}

// RenameCloudVersionPaths 在云盘文件/目录重命名或移动后同步版本的关联路径（精确或目录前缀），
// 使版本历史跟随文件；版本文件本体仍留在原 FileKey 目录。返回更新条数。
func RenameCloudVersionPaths(policyID uint, oldReal, newReal string) (int, error) {
	oldReal = path.Clean("/" + strings.TrimPrefix(oldReal, "/"))
	newReal = path.Clean("/" + strings.TrimPrefix(newReal, "/"))
	if oldReal == "/" || oldReal == newReal {
		return 0, nil
	}
	rows, err := CloudVersionsForPolicy(policyID)
	if err != nil {
		return 0, err
	}
	prefix := oldReal + "/"
	updated := 0
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		for _, r := range rows {
			var np string
			switch {
			case r.Path == oldReal:
				np = newReal
			case strings.HasPrefix(r.Path, prefix):
				np = newReal + "/" + strings.TrimPrefix(r.Path, prefix)
			default:
				continue
			}
			if err := tx.Model(&model.FileVersion{}).Where("id = ?", r.ID).Update("path", np).Error; err != nil {
				return err
			}
			updated++
		}
		return nil
	})
	return updated, err
}

// VersionKeepPolicyOf 暴露用户组版本保留策略（keep=-1 不限；days=0 永久）。
func VersionKeepPolicyOf(userID uint) (keep, days int) {
	return versionPolicyOf(userID)
}

// CloudVersionDirOfFile 由版本记录推导其所属 <root>/<owner>/<fileKey> 目录（用于清理空目录）。
func CloudVersionFileKeyDir(remotePath string) string {
	// remotePath = <root>/<owner>/<fileKey>/v<N>/<name>
	dir := path.Dir(remotePath) // v<N>
	if path.Base(dir) == "" || path.Base(dir) == "." {
		return ""
	}
	fk := path.Dir(dir)
	if fk == "/" || fk == "." {
		return ""
	}
	return fk
}

// CloudVersionPathFor 生成版本文件的存放路径：<root>/<owner>/<fileKey>/v<N>/<baseName>。
func CloudVersionPathFor(p *model.Policy, ownerID uint, fileKey string, version int, baseName string) string {
	versionDir := path.Join(CloudVersionRootOf(p), strconv.FormatUint(uint64(ownerID), 10), fileKey, fmt.Sprintf("v%d", version))
	return path.Join(versionDir, baseName)
}

// CloudVersionDirFor 生成某版本的独立存放目录。
func CloudVersionDirFor(p *model.Policy, ownerID uint, fileKey string, version int) string {
	return path.Join(CloudVersionRootOf(p), strconv.FormatUint(uint64(ownerID), 10), fileKey, fmt.Sprintf("v%d", version))
}
