package updater

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cloudpan/internal/model"
)

func UpdateDir(dataDir string) string   { return filepath.Join(dataDir, "update") }
func StatePath(dataDir string) string   { return filepath.Join(UpdateDir(dataDir), "state.json") }
func JobPath(dataDir, id string) string { return filepath.Join(UpdateDir(dataDir), "job-"+id+".json") }
func LockPath(dataDir string) string    { return filepath.Join(UpdateDir(dataDir), "update.lock") }

// LoadState 读取持久化状态；不存在时返回 idle。
func LoadState(dataDir string) State {
	st := State{Status: StatusIdle}
	b, err := os.ReadFile(StatePath(dataDir))
	if err != nil {
		return st
	}
	if json.Unmarshal(b, &st) != nil || st.Status == "" {
		return State{Status: StatusIdle}
	}
	return st
}

// SaveState 原子写入状态文件。
func SaveState(dataDir string, st *State) error {
	dir := UpdateDir(dataDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	st.UpdatedAt = nowUnix()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	path := StatePath(dataDir)
	tmp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}

// Busy 判断是否有正在进行的更新（带心跳超时保护，防止 runner 异常退出后永久锁死）。
func Busy(dataDir string) (bool, State) {
	st := LoadState(dataDir)
	if !IsActiveStatus(st.Status) {
		return false, st
	}
	// 心跳超过 120 秒未更新视为 runner 已异常退出
	if st.UpdatedAt > 0 && time.Now().Unix()-st.UpdatedAt > 120 {
		return false, st
	}
	return true, st
}

// AcquireLock 创建更新互斥锁；存在且新鲜时拒绝。
func AcquireLock(dataDir, id string) error {
	dir := UpdateDir(dataDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := LockPath(dataDir)
	content := fmt.Sprintf("%s\n%d\n", id, time.Now().Unix())
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			// 锁存在：若已有活动且心跳新鲜，则拒绝；否则清理过期锁后重试一次
			if busy, _ := Busy(dataDir); busy {
				return errors.New("已有更新任务正在进行")
			}
			_ = os.Remove(path)
			f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		}
		if err != nil {
			return err
		}
	}
	_, werr := f.WriteString(content)
	_ = f.Close()
	return werr
}

// ReleaseLock 释放更新锁（仅当锁内 id 匹配时，避免误删后来任务）。
func ReleaseLock(dataDir, id string) {
	path := LockPath(dataDir)
	b, err := os.ReadFile(path)
	if err == nil && id != "" && strings.TrimSpace(strings.Split(string(b), "\n")[0]) != id {
		return
	}
	_ = os.Remove(path)
}

// ReleaseLockIfIdle 开始新任务前清理异常退出遗留的锁；若确实有活动任务则返回错误。
func ReleaseLockIfIdle(dataDir string) error {
	if busy, _ := Busy(dataDir); busy {
		return errors.New("已有更新任务正在进行")
	}
	_ = os.Remove(LockPath(dataDir))
	return nil
}

// StateFromJob 构造初始状态
func StateFromJob(job *Job) State {
	return State{
		ID: job.ID, From: job.From, Target: job.Tag, Version: job.Version, Mode: job.Mode,
		Status: StatusDownloading, Msg: "准备下载 " + job.Tag, StartedAt: nowUnix(), UpdatedAt: nowUnix(), LogID: job.LogID,
	}
}

// SyncLogFromState 把持久化状态同步到 UpdateLog 表（服务重启后也能补记终态）。
func SyncLogFromState(dataDir string) {
	st := LoadState(dataDir)
	if st.LogID == 0 || model.DB == nil {
		return
	}
	var status string
	switch st.Status {
	case StatusSuccess:
		status = "success"
	case StatusRolledBack:
		status = "rolled_back"
	case StatusFailed:
		status = "failed"
	default:
		return
	}
	updates := map[string]any{"status": status, "error": truncateStr(st.Error, 500)}
	if st.Received > 0 {
		updates["bytes"] = st.Received
	}
	if st.Mode != "" {
		updates["mode"] = st.Mode
	}
	model.DB.Model(&model.UpdateLog{}).Where("id = ?", st.LogID).Updates(updates)
}

// RecoverStaleState 管理端查询时调用：把明显失联的活动状态标记为失败并释放锁。
func RecoverStaleState(dataDir string) State {
	st := LoadState(dataDir)
	if !IsActiveStatus(st.Status) || st.UpdatedAt == 0 || time.Now().Unix()-st.UpdatedAt <= 120 {
		return st
	}
	st.Status = StatusFailed
	st.Error = "更新进程意外退出或心跳超时，请查看日志后重试"
	st.Msg = st.Error
	st.FinishedAt = nowUnix()
	_ = SaveState(dataDir, &st)
	ReleaseLock(dataDir, st.ID)
	SyncLogFromState(dataDir)
	return st
}

func truncateStr(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
