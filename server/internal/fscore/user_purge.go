package fscore

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"cloudpan/internal/model"
)

// UserPurgeResult 记录删除用户时已清理的物理位置，供审计日志与测试核对。
type UserPurgeResult struct {
	LocalDirs  []string
	CloudDirs  []string
	PolicyIDs  []uint
	HadFailure bool
}

// validLocalUserDir 校验本地盘用户隔离目录名：只能是策略根下的一级目录名，杜绝路径穿越或空目录名。
func validLocalUserDir(dir string) bool {
	if dir == "" || dir == "." || dir == ".." {
		return false
	}
	if strings.ContainsAny(dir, "/\\\x00") {
		return false
	}
	return true
}

// PurgeUserFiles 在删除用户账号前清理其名下的全部存储文件：
//   - 本地/内置策略：删除策略根下该用户的隔离目录（包含该用户全部文件、版本历史、秒传台账）；
//   - 云盘策略（百度网盘/阿里云盘/123云盘等）：只删除该用户自己的个人隔离目录
//     <isolationRoot>/<uid>_<username>，绝不触碰管理员或其他用户的云盘文件；
//   - 管理员账号不允许通过本方法清理（避免误删管理员本人目录/全盘数据）。
//
// 全部清理成功后调用方才能删除 users 表记录；任一策略清理失败会返回错误，账号保留便于重试。
func (s *Service) PurgeUserFiles(u *model.User) (*UserPurgeResult, error) {
	if u == nil || u.ID == 0 {
		return nil, errors.New("用户不存在")
	}
	if u.Role == "admin" {
		return nil, errors.New("不能删除管理员账号")
	}
	res := &UserPurgeResult{}
	var policies []model.Policy
	if err := model.DB.Order("id").Find(&policies).Error; err != nil {
		return res, fmt.Errorf("读取存储策略失败: %w", err)
	}
	userDir := UserDirOf(u)
	for i := range policies {
		p := &policies[i]
		switch p.Type {
		case "local":
			// 元数据 + Blob 内核：删除该用户全部节点/版本/回收站记录与 Blob 引用；
			// 物理对象若仍被其他用户/版本引用则保留，最后一个引用消失后由延迟 GC 释放。
			if err := PurgeUserLocalData(p.ID, u.ID); err != nil {
				res.HadFailure = true
				return res, fmt.Errorf("清理本地策略「%s」用户数据失败: %w", p.Name, err)
			}
			res.LocalDirs = append(res.LocalDirs, fmt.Sprintf("%s:user-%d", p.Name, u.ID))
			res.PolicyIDs = append(res.PolicyIDs, p.ID)
		case "builtin":
			root := strings.TrimSpace(p.RootPath)
			if root == "" {
				continue
			}
			if !validLocalUserDir(userDir) {
				res.HadFailure = true
				return res, fmt.Errorf("策略「%s」的用户目录名非法，拒绝清理: %q", p.Name, userDir)
			}
			rootAbs, err := filepath.Abs(root)
			if err != nil {
				res.HadFailure = true
				return res, fmt.Errorf("本地策略「%s」路径异常: %w", p.Name, err)
			}
			if st, serr := os.Stat(rootAbs); serr != nil {
				if os.IsNotExist(serr) {
					continue
				}
				res.HadFailure = true
				return res, fmt.Errorf("检查本地策略「%s」失败: %w", p.Name, serr)
			} else if !st.IsDir() {
				continue
			}
			target := filepath.Join(rootAbs, userDir)
			rel, rerr := filepath.Rel(rootAbs, target)
			if rerr != nil || rel == "." || rel == ".." || strings.ContainsRune(rel, filepath.Separator) {
				res.HadFailure = true
				return res, fmt.Errorf("策略「%s」的用户目录越界，拒绝清理: %s", p.Name, target)
			}
			base, err := NewLocal(rootAbs)
			if err != nil {
				res.HadFailure = true
				return res, fmt.Errorf("初始化本地策略「%s」失败: %w", p.Name, err)
			}
			if err := base.Delete("/" + userDir); err != nil {
				res.HadFailure = true
				return res, fmt.Errorf("清理本地策略「%s」用户目录失败: %w", p.Name, err)
			}
			if _, serr := os.Stat(target); serr == nil {
				res.HadFailure = true
				return res, fmt.Errorf("本地策略「%s」用户目录删除后仍存在: %s", p.Name, target)
			} else if !os.IsNotExist(serr) {
				res.HadFailure = true
				return res, fmt.Errorf("核验本地策略「%s」清理结果失败: %w", p.Name, serr)
			}
			res.LocalDirs = append(res.LocalDirs, target)
			res.PolicyIDs = append(res.PolicyIDs, p.ID)
		default:
			f, err := factoryOf(p.Type)
			if err != nil {
				res.HadFailure = true
				return res, fmt.Errorf("不支持的存储类型「%s」(%s)，无法清理用户文件: %w", p.Name, p.Type, err)
			}
			base, err := f(p, nil) // 管理视角基础驱动，绕过普通用户个人沙箱，直接操作真实隔离目录
			if err != nil {
				res.HadFailure = true
				return res, fmt.Errorf("连接云盘策略「%s」失败: %w", p.Name, err)
			}
			root := IsolationRootOf(p)
			dirName := CloudUserDirName(u)
			scope := path.Join(root, dirName)
			// 隔离根不存在 = 该用户在该云盘没有个人目录，无需清理
			if _, serr := base.Stat(root); serr != nil {
				if errors.Is(serr, os.ErrNotExist) {
					continue
				}
				res.HadFailure = true
				return res, fmt.Errorf("检查云盘策略「%s」隔离根失败: %w", p.Name, serr)
			}
			items, lerr := base.List(root)
			if lerr != nil {
				res.HadFailure = true
				return res, fmt.Errorf("读取云盘策略「%s」隔离根失败: %w", p.Name, lerr)
			}
			found := false
			for _, it := range items {
				if it.Name == dirName && it.IsDir {
					found = true
					break
				}
			}
			if !found {
				continue
			}
			if derr := base.Delete(scope); derr != nil {
				res.HadFailure = true
				return res, fmt.Errorf("清理云盘策略「%s」个人目录 %s 失败: %w", p.Name, scope, derr)
			}
			// 删除后再列一次隔离根核验，避免远端静默失败导致账号删了文件还在
			items, lerr = base.List(root)
			if lerr != nil {
				res.HadFailure = true
				return res, fmt.Errorf("核验云盘策略「%s」清理结果失败: %w", p.Name, lerr)
			}
			for _, it := range items {
				if it.Name == dirName {
					res.HadFailure = true
					return res, fmt.Errorf("云盘策略「%s」个人目录删除后仍存在: %s", p.Name, scope)
				}
			}
			res.CloudDirs = append(res.CloudDirs, p.Name+":"+scope)
			res.PolicyIDs = append(res.PolicyIDs, p.ID)
		}
	}
	return res, nil
}
