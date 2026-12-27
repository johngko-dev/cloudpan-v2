// Package oplog 提供 CloudPan 统一操作记录写入（任务中心 / 设置操作记录 / 管理台审计共用）。
package oplog

import (
	"cloudpan/internal/model"
	"strings"
	"unicode/utf8"
)

// Clip 截断字符串到最多 n 个字符，避免超长路径/错误撑爆字段。
func Clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// Record 持久化一条操作记录；只补齐默认值与长度上限，不做脱敏之外的业务判断。
func Record(evt model.AuditLog) {
	if evt.Status == "" {
		evt.Status = "success"
	}
	if evt.Source == "" {
		evt.Source = "server"
	}
	if evt.Category == "" {
		evt.Category = CategoryOf(evt.Action)
	}
	if evt.Action == "" {
		evt.Action = "system.event"
	}
	evt.Action = Clip(evt.Action, 48)
	evt.Category = Clip(evt.Category, 24)
	evt.Username = Clip(evt.Username, 64)
	evt.Detail = Clip(evt.Detail, 900)
	evt.Error = Clip(evt.Error, 900)
	evt.Path = Clip(evt.Path, 900)
	evt.DestPath = Clip(evt.DestPath, 900)
	evt.PolicyName = Clip(evt.PolicyName, 120)
	evt.DestPolicyName = Clip(evt.DestPolicyName, 120)
	evt.Meta = Clip(evt.Meta, 4000)
	evt.IP = Clip(evt.IP, 64)
	_ = model.DB.Create(&evt).Error
}

// CategoryOf 根据动作码前缀推导分类。
func CategoryOf(action string) string {
	a := strings.ToLower(action)
	switch {
	case strings.HasPrefix(a, "file."), strings.HasPrefix(a, "upload"), strings.HasPrefix(a, "recycle."):
		return "file"
	case strings.HasPrefix(a, "app."), strings.HasPrefix(a, "plugin."), strings.HasPrefix(a, "terminal."):
		return "app"
	case strings.HasPrefix(a, "share."), strings.HasPrefix(a, "usershare."):
		return "share"
	case strings.HasPrefix(a, "auth."), strings.HasPrefix(a, "login"), strings.HasPrefix(a, "logout"), strings.HasPrefix(a, "password"):
		return "auth"
	case strings.HasPrefix(a, "settings."), strings.HasPrefix(a, "setting."), strings.HasPrefix(a, "user."), strings.HasPrefix(a, "me."):
		return "settings"
	case strings.HasPrefix(a, "admin."), strings.HasPrefix(a, "cloud."), strings.HasPrefix(a, "policy."), strings.HasPrefix(a, "group."), strings.HasPrefix(a, "update."):
		return "admin"
	default:
		return "system"
	}
}

// ActionLabel 动作码 → 中文可读标签。
func ActionLabel(action string) string {
	m := map[string]string{
		"file.open_dir": "打开文件夹", "file.open": "打开文件", "file.preview": "预览文件", "file.download": "下载文件",
		"file.copy": "复制", "file.move": "移动/剪切", "file.clipboard_copy": "复制", "file.clipboard_cut": "剪切",
		"file.delete": "删除", "file.rename": "重命名", "file.mkdir": "新建文件夹", "file.upload": "上传",
		"file.edit": "编辑保存", "file.archive": "压缩", "file.extract": "解压", "file.recycle_restore": "恢复回收站",
		"file.recycle_purge": "清空回收站", "file.purge": "清理重复文件", "file.version_restore": "恢复历史版本",
		"file.share": "分享", "file.star": "收藏", "file.tag": "设置标签", "file.pdf": "PDF 工具",
		"file.copy_job": "复制任务", "file.move_job": "剪切任务", "file.task_cancel": "取消任务",
		"app.open": "打开应用", "app.close": "关闭应用", "app.install": "安装应用", "app.toggle": "启停应用",
		"plugin.open": "插件打开文件", "plugin.save": "插件保存文件", "plugin.export": "插件导出文件",
		"share.create": "创建分享", "share.cancel": "取消分享", "share.save": "转存分享",
		"auth.login": "登录", "auth.logout": "退出登录", "auth.password": "修改密码",
		"settings.update": "修改设置", "settings.open": "打开设置", "user.update": "修改个人资料",
		"admin.settings": "修改站点设置", "admin.policy": "管理存储策略", "admin.user": "管理用户",
		"admin.group": "管理用户组", "admin.logs": "查看审计日志",
	}
	if v, ok := m[action]; ok {
		return v
	}
	return action
}

// FinishTask 更新异步任务对应的操作记录（按 task_id 定位同一条运行中记录）。
func FinishTask(taskID, status, errMsg string, durationMs int64) {
	if taskID == "" {
		return
	}
	updates := map[string]interface{}{
		"status": status, "error": Clip(errMsg, 900), "duration_ms": durationMs,
	}
	model.DB.Model(&model.AuditLog{}).Where("task_id = ?", taskID).Updates(updates)
}
