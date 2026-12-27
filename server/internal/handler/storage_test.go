package handler

import (
	"testing"
	"time"

	"cloudpan/internal/model"
)

// 新内核下同内容节点共享同一个不可变 Blob：重复文件分组必须基于元数据节点统计，
// 并明确标记 HardLinked=true（只占一份物理空间），只返回当前用户的虚拟路径。
func TestLocalDuplicateGroupsUsesMetadataNodes(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	var u model.User
	model.DB.Where("username = ?", "admin").First(&u)
	var p model.Policy
	if err := model.DB.Where("letter = ?", "C").First(&p).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	dir := model.FsNode{PolicyID: p.ID, OwnerID: u.ID, ParentID: 0, Name: "docs", IsDir: true, ModTime: now}
	model.DB.Create(&dir)
	hash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	nodes := []model.FsNode{
		{PolicyID: p.ID, OwnerID: u.ID, ParentID: 0, Name: "a.txt", Size: 5, BlobHash: hash, ModTime: now},
		{PolicyID: p.ID, OwnerID: u.ID, ParentID: dir.ID, Name: "b.txt", Size: 5, BlobHash: hash, ModTime: now},
		{PolicyID: p.ID, OwnerID: u.ID, ParentID: 0, Name: "unique.txt", Size: 7, BlobHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ModTime: now},
	}
	for i := range nodes {
		if err := model.DB.Create(&nodes[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	groups := localDuplicateGroups(&p, &u)
	if len(groups) != 1 {
		t.Fatalf("want 1 duplicate group, got %d: %+v", len(groups), groups)
	}
	g := groups[0]
	if !g.HardLinked || g.Size != 5 || g.Count != 2 {
		t.Fatalf("unexpected group: %+v", g)
	}
	if len(g.Paths) != 2 || g.Paths[0] != "/a.txt" || g.Paths[1] != "/docs/b.txt" {
		t.Fatalf("unexpected duplicate paths: %+v", g.Paths)
	}
}
