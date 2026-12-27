package handler

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

var cloudTrashFallbackSeq atomic.Uint64

type cloudTrashDriver interface {
	CloudTrashMove(src string) (string, error)
	CloudTrashRestore(trashPath, origDir, name string) (string, error)
	CloudTrashDelete(trashPath string) error
}

// cloudScopeRoot 推导云盘路径所属的用户隔离根目录（管理员全盘视图直接操作真实路径时使用）。
func cloudScopeRoot(p *model.Policy, src string) string {
	c, err := fscore.Clean(src)
	if err != nil || c == "/" || c == "." {
		return "/"
	}
	root := "/" + strings.Trim(fscore.IsolationRootOf(p), "/")
	prefix := root + "/"
	if strings.HasPrefix(c, prefix) {
		rest := strings.TrimPrefix(c, prefix)
		uidDir := strings.SplitN(rest, "/", 2)[0]
		if uidDir != "" && uidDir != fscore.CloudTrashDirName {
			return root + "/" + uidDir
		}
	}
	// 非隔离根内路径（历史遗留/管理员自建文件）：放在其父目录下的隐藏回收目录。
	return path.Dir(c)
}

// cloudTrashMove 把云盘文件移入应用级隐藏回收目录，返回后续恢复/清除所需的真实路径。
// 普通用户走 CloudUserScopeDriver 的回收方法（不允许直接访问隐藏目录）；
// 管理员全盘视图则把隐藏目录建在所属用户隔离目录内。
func cloudTrashMove(d fscore.Driver, p *model.Policy, src string) (string, error) {
	if ct, ok := d.(cloudTrashDriver); ok {
		return ct.CloudTrashMove(src)
	}
	c, err := fscore.Clean(src)
	if err != nil {
		return "", err
	}
	if c == "/" {
		return "", errors.New("不能删除根目录")
	}
	scopeRoot := cloudScopeRoot(p, c)
	trashDir := path.Join(scopeRoot, fscore.CloudTrashDirName)
	if st, serr := d.Stat(trashDir); serr != nil || st == nil || !st.IsDir {
		if merr := d.Mkdir(trashDir); merr != nil {
			if st2, serr2 := d.Stat(trashDir); serr2 != nil || st2 == nil || !st2.IsDir {
				return "", fmt.Errorf("创建云盘回收目录失败: %w", merr)
			}
		}
	}
	parent := path.Dir(c)
	origName := path.Base(c)
	token := fmt.Sprintf("%d_%d", time.Now().UnixNano(), cloudTrashFallbackSeq.Add(1))
	if err := d.Rename(c, token); err != nil {
		return "", err
	}
	renamed := path.Join(parent, token)
	if err := d.Move(renamed, trashDir); err != nil {
		_ = d.Rename(renamed, origName)
		return "", err
	}
	return path.Join(trashDir, token), nil
}

// cloudTrashRestore 把隐藏回收目录中的条目恢复到原父目录；父目录丢失回退根目录，重名自动加 (n)。
func cloudTrashRestore(d fscore.Driver, p *model.Policy, remotePath, origDir, name string) (string, error) {
	if ct, ok := d.(cloudTrashDriver); ok {
		return ct.CloudTrashRestore(remotePath, origDir, name)
	}
	remote, err := fscore.Clean(remotePath)
	if err != nil {
		return "", err
	}
	if st, serr := d.Stat(remote); serr != nil || st == nil {
		return "", errors.New("回收站文件不存在")
	}
	parent, perr := fscore.Clean(origDir)
	if perr != nil || parent == "" {
		parent = "/"
	}
	if st, serr := d.Stat(parent); serr != nil || st == nil || !st.IsDir {
		parent = "/"
	}
	if _, err := fscore.Join(parent, name); err != nil {
		name = "恢复文件"
	}
	targetName := name
	if _, serr := d.Stat(path.Join(parent, targetName)); serr == nil {
		base, ext := splitNameExt(name)
		for i := 1; i <= 9999; i++ {
			cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
			if _, e := d.Stat(path.Join(parent, cand)); e != nil {
				targetName = cand
				break
			}
		}
	}
	if err := d.Rename(remote, targetName); err != nil {
		return "", err
	}
	moved := path.Join(path.Dir(remote), targetName)
	if err := d.Move(moved, parent); err != nil {
		_ = d.Rename(moved, path.Base(remote))
		return "", err
	}
	return path.Join(parent, targetName), nil
}

// cloudTrashDelete 永久删除云盘隐藏回收目录中的条目（已不存在视为成功）。
func cloudTrashDelete(d fscore.Driver, remotePath string) error {
	if ct, ok := d.(cloudTrashDriver); ok {
		err := ct.CloudTrashDelete(remotePath)
		if err != nil {
			if _, serr := d.Stat(remotePath); serr != nil {
				return nil // 已经不存在
			}
		}
		return err
	}
	remote, err := fscore.Clean(remotePath)
	if err != nil {
		return err
	}
	if err := d.Delete(remote); err != nil {
		if _, serr := d.Stat(remote); serr != nil && errors.Is(serr, os.ErrNotExist) {
			return nil
		}
		// 部分云盘驱动对不存在对象返回非标准错误：删除前已确认不存在时由调用方兜底。
		if _, serr := d.Stat(remote); serr != nil {
			return nil
		}
		return err
	}
	return nil
}
