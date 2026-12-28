package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type runner struct {
	job     *Job
	mu      sync.Mutex
	st      State
	logFile *os.File
}

func (r *runner) logf(format string, args ...any) {
	line := time.Now().Format("2006-01-02 15:04:05") + " " + fmt.Sprintf(format, args...) + "\n"
	if r.logFile != nil {
		_, _ = r.logFile.WriteString(line)
	}
	fmt.Fprint(os.Stderr, line)
}

func (r *runner) update(fn func(*State)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if fn != nil {
		fn(&r.st)
	}
	if !IsActiveStatus(r.st.Status) && r.st.FinishedAt == 0 {
		return
	}
	r.st.UpdatedAt = nowUnix()
	_ = SaveState(r.job.DataDir, &r.st)
}

func (r *runner) snapshot() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

// RunJob 是独立更新进程入口（cloudpan update-run <job.json>）：返回进程退出码。
func RunJob(jobPath string) int {
	raw, err := os.ReadFile(jobPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[update] 读取任务失败: %v\n", err)
		return 1
	}
	var job Job
	if err := json.Unmarshal(raw, &job); err != nil {
		fmt.Fprintf(os.Stderr, "[update] 解析任务失败: %v\n", err)
		return 1
	}
	if job.Root != "" {
		LoadEnvLocal(job.Root)
	}
	if OfficialEdition() {
		fmt.Fprintln(os.Stderr, "[update] 官方母程序（CP_EDITION=official）不提供系统更新，拒绝执行更新任务")
		return 1
	}
	updDir := job.UpdateDir
	if updDir == "" {
		updDir = UpdateDir(job.DataDir)
		job.UpdateDir = updDir
	}
	_ = os.MkdirAll(filepath.Join(updDir, "logs"), 0o755)
	if job.LogPath == "" {
		job.LogPath = filepath.Join(updDir, "logs", "update-"+job.ID+".log")
	}
	lf, _ := os.OpenFile(job.LogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	r := &runner{job: &job, st: StateFromJob(&job), logFile: lf}
	if lf != nil {
		defer lf.Close()
	}
	defer ReleaseLock(job.DataDir, job.ID)
	r.logf("更新任务 %s 启动：%s → %s（模式：%s）", job.ID, job.From, job.Tag, job.Mode)
	_ = SaveState(job.DataDir, &r.st)

	// 心跳：长时间构建/下载/健康检查期间保持状态新鲜，避免被误判为失联
	stopHB := make(chan struct{})
	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go func() {
		defer hbWG.Done()
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stopHB:
				return
			case <-t.C:
				r.mu.Lock()
				if IsActiveStatus(r.st.Status) {
					r.st.UpdatedAt = nowUnix()
					_ = SaveState(job.DataDir, &r.st)
				}
				r.mu.Unlock()
			}
		}
	}()
	stopHeartbeat := func() {
		select {
		case <-stopHB:
		default:
			close(stopHB)
		}
		hbWG.Wait()
	}
	defer stopHeartbeat()

	finishFail := func(stage string, err error) int {
		msg := stage + "失败：" + err.Error()
		r.logf("%s", msg)
		r.mu.Lock()
		r.st.Status = StatusFailed
		r.st.Error = truncateStr(msg, 500)
		r.st.Msg = msg
		r.st.FinishedAt = nowUnix()
		_ = SaveState(job.DataDir, &r.st)
		r.mu.Unlock()
		SyncLogFromState(job.DataDir)
		return 1
	}

	// 1) 下载资产 + SHA256SUMS
	assetPath := filepath.Join(updDir, "download-"+safeName(job.AssetName))
	_ = os.Remove(assetPath)
	r.update(func(s *State) {
		s.Status = StatusDownloading
		s.Progress = 0
		s.Msg = "正在下载 " + job.AssetName
	})
	dlCtx, dlCancel := context.WithTimeout(context.Background(), 30*time.Minute)
	err = downloadFile(dlCtx, job.AssetURL, assetPath, func(got, total, speed int64) {
		r.update(func(s *State) {
			s.Status = StatusDownloading
			s.Received = got
			s.Total = total
			s.Speed = speed
			s.Msg = fmt.Sprintf("正在下载 %s（%s / %s）", job.AssetName, humanBytes(got), humanBytes(total))
			if total > 0 {
				s.Progress = float64(got) / float64(total) * 55
				if s.Progress > 55 {
					s.Progress = 55
				}
			}
		})
	})
	dlCancel()
	if err != nil {
		return finishFail("下载", err)
	}

	sumsPath := filepath.Join(updDir, "SHA256SUMS.download")
	_ = os.Remove(sumsPath)
	sumCtx, sumCancel := context.WithTimeout(context.Background(), 2*time.Minute)
	err = downloadSums(sumCtx, job.SumsURL, sumsPath)
	sumCancel()
	if err != nil {
		return finishFail("下载校验清单", err)
	}
	expected, err := checksumFromSums(sumsPath, job.AssetName)
	if err != nil {
		return finishFail("校验", err)
	}
	actual, err := sha256File(assetPath)
	if err != nil {
		return finishFail("校验", err)
	}
	if !strings.EqualFold(expected, actual) {
		_ = os.Remove(assetPath)
		return finishFail("校验", fmt.Errorf("SHA256 不匹配（期望 %s，实际 %s），下载包可能损坏或被篡改", expected, actual))
	}
	r.logf("SHA256 校验通过：%s", job.AssetName)
	var assetSize int64
	if fi, e := os.Stat(assetPath); e == nil {
		assetSize = fi.Size()
	}
	r.update(func(s *State) {
		s.Status = StatusDownloading
		s.Progress = 60
		s.Received = assetSize
		s.Total = assetSize
		s.Msg = "下载完成，SHA256 校验通过"
	})

	// 2) 解包到独立暂存目录
	stageDir := filepath.Join(updDir, "stage-"+job.ID)
	_ = os.RemoveAll(stageDir)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return finishFail("解包", err)
	}
	lower := strings.ToLower(job.AssetName)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		err = extractTarGz(assetPath, stageDir)
	case strings.HasSuffix(lower, ".zip"):
		err = extractZip(assetPath, stageDir)
	default:
		err = fmt.Errorf("不支持的发布包格式: %s", job.AssetName)
	}
	if err != nil {
		return finishFail("解包", err)
	}

	srcRoot := stageDir
	if job.Mode == ModeSource {
		srcRoot, err = locateSourceRoot(stageDir)
		if err != nil {
			return finishFail("解包", err)
		}
		// 3) 源码版：先在新源码上完成构建（服务仍在线），构建失败不动现网
		r.update(func(s *State) {
			s.Status = StatusBuilding
			s.Progress = 65
			s.Msg = "正在构建源码版（前端 + 后端），先构建后切换，不影响当前服务"
		})
		r.logf("开始构建源码版，暂存目录：%s", srcRoot)
		buildCtx, buildCancel := context.WithTimeout(context.Background(), 20*time.Minute)
		err = runSourceBuild(buildCtx, &job, srcRoot, r.logFile)
		buildCancel()
		if err != nil {
			return finishFail("源码构建", err)
		}
		relBin, relErr := filepath.Rel(job.Root, job.BinaryPath)
		if relErr != nil || strings.HasPrefix(relBin, "..") {
			return finishFail("源码构建", fmt.Errorf("无法确认新构建二进制路径: %s", job.BinaryPath))
		}
		built := filepath.Join(srcRoot, relBin)
		if fi, e := os.Stat(built); e != nil || fi.Size() == 0 {
			return finishFail("源码构建", fmt.Errorf("构建完成但未找到可执行文件 %s", relBin))
		}
		r.logf("源码构建完成：%s", relBin)
	} else {
		binName := filepath.Base(job.BinaryPath)
		if _, e := os.Stat(filepath.Join(stageDir, binName)); e != nil {
			return finishFail("解包", fmt.Errorf("发布包内缺少 %s", binName))
		}
	}

	// 4) 停服务 → 备份 → 替换/同步 → 启动 → 健康检查
	r.update(func(s *State) {
		s.Status = StatusApplying
		s.Progress = 80
		s.Msg = "正在停止服务并应用新版本"
	})
	backupDir := filepath.Join(updDir, "backups", job.ID)
	if err := backupOld(&job, backupDir); err != nil {
		return finishFail("备份旧版本", err)
	}
	ctlCtx, ctlCancel := context.WithTimeout(context.Background(), 90*time.Second)
	if err := runCtl(ctlCtx, &job, r.logFile, "stop"); err != nil {
		ctlCancel()
		return finishFail("停止服务", err)
	}
	ctlCancel()
	time.Sleep(800 * time.Millisecond)

	if err := applyStaged(&job, stageDir, srcRoot); err != nil {
		r.logf("应用新版本失败：%v，尝试恢复旧版本", err)
		rollback(r, &job, backupDir)
		return finishFail("应用新版本", err)
	}
	if err := updateMetaVersion(job.Root, job.Tag); err != nil {
		r.logf("写入安装版本标记失败：%v，尝试恢复旧版本", err)
		rollback(r, &job, backupDir)
		return finishFail("写入安装版本", err)
	}

	r.update(func(s *State) {
		s.Status = StatusHealthcheck
		s.Progress = 88
		s.Msg = "正在启动新版本并检查健康状态"
	})
	startCtx, startCancel := context.WithTimeout(context.Background(), 90*time.Second)
	if err := runCtl(startCtx, &job, r.logFile, "start"); err != nil {
		startCancel()
		r.logf("启动新版本失败：%v，尝试回滚", err)
		rollback(r, &job, backupDir)
		return finishFail("启动新版本", err)
	}
	startCancel()

	if !waitHealth(job.Port, job.Version, 90*time.Second, func(i int) {
		r.update(func(s *State) {
			s.Status = StatusHealthcheck
			s.Progress = 90
			s.Msg = fmt.Sprintf("等待新版本健康检查通过（%ds）", i)
		})
	}) {
		r.logf("新版本健康检查超时或版本不匹配，开始自动回滚")
		rollback(r, &job, backupDir)
		r.mu.Lock()
		r.st.Status = StatusRolledBack
		r.st.Error = "新版本启动后健康检查失败，已自动回滚到 " + job.From
		r.st.Msg = r.st.Error
		r.st.FinishedAt = nowUnix()
		_ = SaveState(job.DataDir, &r.st)
		r.mu.Unlock()
		SyncLogFromState(job.DataDir)
		return 1
	}

	r.update(func(s *State) {
		s.Status = StatusSuccess
		s.Progress = 100
		s.Speed = 0
		s.Msg = "已成功升级到 " + job.Tag
		s.FinishedAt = nowUnix()
	})
	r.logf("更新成功：%s → %s", job.From, job.Tag)
	SyncLogFromState(job.DataDir)
	_ = os.RemoveAll(stageDir)
	_ = os.Remove(assetPath)
	return 0
}

func rollback(r *runner, job *Job, backupDir string) {
	r.update(func(s *State) {
		s.Status = StatusApplying
		s.Msg = "新版本异常，正在回滚到 " + job.From
	})
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	_ = runCtl(ctx, job, r.logFile, "stop")
	cancel()
	if err := restoreBackup(job, backupDir); err != nil {
		r.logf("恢复旧版本文件失败：%v", err)
	} else {
		r.logf("已恢复旧版本文件，正在启动旧版本")
	}
	time.Sleep(800 * time.Millisecond)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 90*time.Second)
	if err := runCtl(ctx2, job, r.logFile, "start"); err != nil {
		r.logf("启动旧版本失败：%v", err)
	}
	cancel2()
	if waitHealth(job.Port, job.From, 45*time.Second, nil) {
		r.logf("旧版本已恢复运行")
	} else {
		r.logf("警告：旧版本恢复后健康检查仍未通过，请查看服务日志")
	}
}

func safeName(s string) string {
	s = filepath.Base(strings.TrimSpace(s))
	if s == "" || s == "." || s == string(filepath.Separator) {
		return "cloudpan-update"
	}
	return s
}

func humanBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func downloadSums(ctx context.Context, url, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "cloudpan-updater")
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return fmt.Errorf("下载 SHA256SUMS 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("下载 SHA256SUMS 返回 HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(f, io.LimitReader(resp.Body, 1<<20))
	_ = f.Close()
	return cerr
}

func downloadFile(ctx context.Context, url, dst string, onProgress func(got, total, speed int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "cloudpan-updater")
	resp, err := (&http.Client{Timeout: 0}).Do(req)
	if err != nil {
		return fmt.Errorf("无法连接下载地址: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("下载返回 HTTP %d（请检查网络或下载代理前缀）", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	started := time.Now()
	lastTick := started
	lastGot := int64(0)
	var got int64
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return werr
			}
			got += int64(n)
		}
		now := time.Now()
		if onProgress != nil && now.Sub(lastTick) >= 300*time.Millisecond {
			speed := int64(0)
			if dt := now.Sub(lastTick).Seconds(); dt > 0 {
				speed = int64(float64(got-lastGot) / dt)
			}
			lastTick, lastGot = now, got
			onProgress(got, total, speed)
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			_ = f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(got, total, 0)
	}
	if got == 0 {
		return fmt.Errorf("下载内容为空")
	}
	return nil
}

func checksumFromSums(path, asset string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == asset {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS 中没有 %s 的校验值", asset)
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func cleanArchivePath(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimPrefix(name, "./")
	if name == "" || name == "." {
		return "", nil
	}
	if strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
		return "", fmt.Errorf("压缩包包含绝对路径: %s", name)
	}
	clean := filepath.ToSlash(filepath.Clean(name))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("压缩包包含越界路径: %s", name)
	}
	return clean, nil
}

func extractTarGz(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("不是有效的 tar.gz: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		rel, err := cleanArchivePath(hdr.Name)
		if err != nil {
			return err
		}
		if rel == "" {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			_ = out.Close()
		case tar.TypeSymlink, tar.TypeLink:
			// 发布包不需要链接；忽略链接避免越界/提权风险
			continue
		}
	}
	return nil
}

func extractZip(src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return fmt.Errorf("不是有效的 zip: %w", err)
	}
	defer r.Close()
	for _, zf := range r.File {
		rel, err := cleanArchivePath(zf.Name)
		if err != nil {
			return err
		}
		if rel == "" {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		mode := zf.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, cerr := io.Copy(out, rc)
		_ = rc.Close()
		_ = out.Close()
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

func locateSourceRoot(stage string) (string, error) {
	if fileExists(filepath.Join(stage, "build.sh")) || fileExists(filepath.Join(stage, "build.ps1")) {
		return stage, nil
	}
	entries, err := os.ReadDir(stage)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			sub := filepath.Join(stage, e.Name())
			if fileExists(filepath.Join(sub, "build.sh")) || fileExists(filepath.Join(sub, "build.ps1")) {
				return sub, nil
			}
		}
	}
	return "", fmt.Errorf("源码包内未找到 build.sh / build.ps1（源码发布包不完整）")
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func runSourceBuild(ctx context.Context, job *Job, srcRoot string, logFile *os.File) error {
	var cmd *exec.Cmd
	env := os.Environ()
	if isWindows() {
		script := filepath.Join(srcRoot, "build.ps1")
		if !fileExists(script) {
			return fmt.Errorf("源码包缺少 build.ps1")
		}
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script)
		env = append(env, "CP_VERSION="+job.Version)
	} else {
		script := filepath.Join(srcRoot, "build.sh")
		if !fileExists(script) {
			return fmt.Errorf("源码包缺少 build.sh")
		}
		cmd = exec.CommandContext(ctx, "bash", script)
		env = append(env, "CP_VERSION="+job.Version)
	}
	cmd.Dir = srcRoot
	cmd.Env = env
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("构建超时（20 分钟）")
		}
		return fmt.Errorf("构建命令失败: %v（详见 %s）", err, job.LogPath)
	}
	return nil
}

func runCtl(ctx context.Context, job *Job, logFile *os.File, args ...string) error {
	var cmd *exec.Cmd
	if isWindows() {
		ctl := job.CtlPath
		if ctl == "" {
			ctl = filepath.Join(job.Root, "cloudpanctl.ps1")
		}
		cmdArgs := append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ctl}, args...)
		cmd = exec.CommandContext(ctx, "powershell.exe", cmdArgs...)
	} else {
		ctl := job.CtlPath
		if ctl == "" {
			ctl = filepath.Join(job.Root, "cloudpanctl")
		}
		cmd = exec.CommandContext(ctx, "bash", append([]string{ctl}, args...)...)
	}
	cmd.Dir = job.Root
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("cloudpanctl %s 失败: %v", strings.Join(args, " "), err)
	}
	return nil
}

func waitHealth(port, expected string, timeout time.Duration, onTick func(int)) bool {
	deadline := time.Now().Add(timeout)
	sec := 0
	mismatch := 0
	for time.Now().Before(deadline) {
		sec++
		ok, got := healthProbe(port)
		if ok {
			exp := stripV(strings.TrimSpace(expected))
			if exp == "" || exp == "dev" || stripV(got) == exp {
				return true
			}
			// 服务已启动且能响应，但版本号连续不符：多为替换未生效/旧进程未退出，快速判失败以便回滚
			mismatch++
			if mismatch >= 3 {
				return false
			}
		} else {
			mismatch = 0
		}
		if onTick != nil {
			onTick(sec)
		}
		time.Sleep(time.Second)
	}
	ok, got := healthProbe(port)
	if !ok {
		return false
	}
	exp := stripV(strings.TrimSpace(expected))
	return exp == "" || exp == "dev" || stripV(got) == exp
}

func healthProbe(port string) (bool, string) {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%s/api/site/public", port))
	if err != nil {
		return false, ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false, ""
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return false, ""
	}
	if out.Code != 0 {
		return false, ""
	}
	return true, out.Data.Version
}

func backupOld(job *Job, backupDir string) error {
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return err
	}
	if fi, err := os.Stat(job.BinaryPath); err == nil && !fi.IsDir() {
		if err := copyFile(job.BinaryPath, filepath.Join(backupDir, "binary.bak"), fi.Mode().Perm()); err != nil {
			return fmt.Errorf("备份当前可执行文件失败: %w", err)
		}
	}
	// 备份 cloudpan.meta（更新成功后写入新 VERSION；失败/回滚时一并还原）
	metaSrc := filepath.Join(job.Root, "cloudpan.meta")
	if fileExists(metaSrc) {
		if err := copyFile(metaSrc, filepath.Join(backupDir, "cloudpan.meta.bak"), 0o644); err != nil {
			return fmt.Errorf("备份 cloudpan.meta 失败: %w", err)
		}
	}
	if job.Mode == ModeSource {
		// 备份源码程序文件（不包含 env.local/数据/日志/私有目录/node_modules/构建缓存）
		if dirExists(job.Root) {
			if err := copyTree(job.Root, filepath.Join(backupDir, "source"), skipSourceBackup); err != nil {
				return fmt.Errorf("备份当前源码失败: %w", err)
			}
		}
	}
	if job.Mode == ModeBinary {
		deploySrc := filepath.Join(job.Root, "deploy")
		if dirExists(deploySrc) {
			if err := copyTree(deploySrc, filepath.Join(backupDir, "deploy"), nil); err != nil {
				return err
			}
		}
		for _, name := range rootScriptNames() {
			src := filepath.Join(job.Root, name)
			if fileExists(src) {
				_ = copyFile(src, filepath.Join(backupDir, "root", name), 0o755)
			}
		}
	}
	return nil
}

func restoreBackup(job *Job, backupDir string) error {
	bak := filepath.Join(backupDir, "binary.bak")
	if !fileExists(bak) {
		return fmt.Errorf("未找到旧版本备份 %s", bak)
	}
	if err := copyFile(bak, job.BinaryPath, 0o755); err != nil {
		return err
	}
	_ = os.Chmod(job.BinaryPath, 0o755)
	if metaBak := filepath.Join(backupDir, "cloudpan.meta.bak"); fileExists(metaBak) {
		_ = copyFile(metaBak, filepath.Join(job.Root, "cloudpan.meta"), 0o644)
	}
	if job.Mode == ModeSource {
		if dirExists(filepath.Join(backupDir, "source")) {
			_ = copyTree(filepath.Join(backupDir, "source"), job.Root, skipSourceBackup)
		}
		return nil
	}
	if dirExists(filepath.Join(backupDir, "deploy")) {
		_ = os.RemoveAll(filepath.Join(job.Root, "deploy"))
		_ = copyTree(filepath.Join(backupDir, "deploy"), filepath.Join(job.Root, "deploy"), nil)
	}
	for _, name := range rootScriptNames() {
		b := filepath.Join(backupDir, "root", name)
		if fileExists(b) {
			_ = copyFile(b, filepath.Join(job.Root, name), 0o755)
		}
	}
	return nil
}

// skipSourceBackup 源码备份/恢复时排除运行数据、依赖与构建缓存，防止误覆盖用户数据。
func skipSourceBackup(rel string, isDir bool) bool {
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == "" {
		return false
	}
	base := filepath.Base(rel)
	switch base {
	case "env.local", "cloudpan.meta", "cloudpan.pid", "AGENTS.md":
		return true
	}
	for _, p := range []string{"data", "logs", "backups", "private", ".git", "release-artifacts", "update",
		"server/data", "web/node_modules", "web/dist", "server/internal/web/dist"} {
		if rel == p || strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	if strings.HasSuffix(rel, ".new") || strings.Contains(rel, ".new.") {
		return true
	}
	return false
}

// updateMetaVersion 更新安装元数据 cloudpan.meta 的 VERSION 字段，保留 MODE/LOG 等其它行。
func updateMetaVersion(root, tag string) error {
	metaPath := filepath.Join(root, "cloudpan.meta")
	raw, _ := os.ReadFile(metaPath)
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	found := false
	out := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "VERSION=") {
			out = append(out, "VERSION="+tag)
			found = true
		} else if trim != "" {
			out = append(out, line)
		}
	}
	if !found {
		out = append(out, "VERSION="+tag)
	}
	data := []byte(strings.Join(out, "\n") + "\n")
	tmp := metaPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, metaPath); err != nil {
		_ = os.Remove(tmp)
		if werr := os.WriteFile(metaPath, data, 0o644); werr != nil {
			return werr
		}
	}
	return nil
}

func rootScriptNames() []string {
	if isWindows() {
		return []string{"cloudpanctl.ps1", "start.bat", "stop.bat", "restart.bat", "status.bat", "logs.bat", "upgrade.bat", "upgrade.ps1", "install.bat", "install.ps1", "README-install.txt"}
	}
	return []string{"cloudpanctl", "start.sh", "stop.sh", "restart.sh", "status.sh", "logs.sh", "upgrade.sh", "install.sh", "README-install.txt", "env.example", "LICENSE"}
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func applyStaged(job *Job, stageDir, srcRoot string) error {
	if job.Mode == ModeSource {
		return applySource(job, srcRoot)
	}
	binName := filepath.Base(job.BinaryPath)
	srcBin := filepath.Join(stageDir, binName)
	if !fileExists(srcBin) {
		if job.OS == "windows" {
			srcBin = filepath.Join(stageDir, "cloudpan.exe")
		} else {
			srcBin = filepath.Join(stageDir, "cloudpan")
		}
	}
	if !fileExists(srcBin) {
		return fmt.Errorf("解包目录缺少可执行文件 %s", binName)
	}
	if err := os.MkdirAll(filepath.Dir(job.BinaryPath), 0o755); err != nil {
		return err
	}
	tmp := job.BinaryPath + ".new"
	if err := copyFile(srcBin, tmp, 0o755); err != nil {
		return fmt.Errorf("写入新可执行文件失败: %w", err)
	}
	if err := os.Rename(tmp, job.BinaryPath); err != nil {
		// Windows 下目标存在时 rename 可能失败，回退为覆盖复制
		if cerr := copyFile(srcBin, job.BinaryPath, 0o755); cerr != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("替换可执行文件失败: %w", cerr)
		}
		_ = os.Remove(tmp)
	}
	_ = os.Chmod(job.BinaryPath, 0o755)

	// 同步随包发布的公开管理脚本与 deploy 目录（不触碰 env.local / data / logs）
	if dirExists(filepath.Join(stageDir, "deploy")) {
		_ = os.RemoveAll(filepath.Join(job.Root, "deploy"))
		if err := copyTree(filepath.Join(stageDir, "deploy"), filepath.Join(job.Root, "deploy"), nil); err != nil {
			return fmt.Errorf("同步 deploy 失败: %w", err)
		}
	}
	for _, name := range rootScriptNames() {
		src := filepath.Join(stageDir, name)
		if fileExists(src) {
			if err := copyFile(src, filepath.Join(job.Root, name), 0o755); err != nil {
				return fmt.Errorf("同步 %s 失败: %w", name, err)
			}
		}
	}
	return nil
}

// skipSourceCopy 源码版覆盖同步时排除的运行时/数据目录，保护 env.local、数据库、上传目录、私有覆盖等。
func skipSourceCopy(rel string, isDir bool) bool {
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == "" {
		return false
	}
	base := filepath.Base(rel)
	switch base {
	case "env.local", "cloudpan.meta", "cloudpan.pid", "AGENTS.md":
		return true
	}
	for _, p := range []string{"data", "logs", "backups", "private", ".git", "release-artifacts", "server/data", "storage", "web/node_modules", "web/dist"} {
		if rel == p || strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	// 官方母程序私有下载中心/商店不在公开源码包内；不主动删除，仅跳过覆盖
	if rel == "web/public/downloads" || strings.HasPrefix(rel, "web/public/downloads/") {
		return true
	}
	return false
}

func applySource(job *Job, srcRoot string) error {
	// 清掉旧前端嵌入产物，避免旧 hash 资源残留
	_ = os.RemoveAll(filepath.Join(job.Root, "server", "internal", "web", "dist"))
	if err := copyTree(srcRoot, job.Root, skipSourceCopy); err != nil {
		return fmt.Errorf("覆盖源码目录失败: %w", err)
	}
	// 保证可执行位
	_ = os.Chmod(job.BinaryPath, 0o755)
	for _, name := range []string{"cloudpanctl", "start.sh", "stop.sh", "restart.sh", "status.sh", "logs.sh", "upgrade.sh", "build.sh"} {
		p := filepath.Join(job.Root, name)
		if fileExists(p) {
			_ = os.Chmod(p, 0o755)
		}
	}
	if !fileExists(job.BinaryPath) {
		return fmt.Errorf("源码覆盖后未找到可执行文件 %s", job.BinaryPath)
	}
	return nil
}

func copyTree(src, dst string, skip func(rel string, isDir bool) bool) error {
	src = filepath.Clean(src)
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, path)
		if rerr != nil {
			return rerr
		}
		if rel != "." && skip != nil && skip(filepath.ToSlash(rel), info.IsDir()) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		perm := info.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return copyFile(path, target, perm)
	})
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// 先写临时文件再原子替换：Linux/macOS 下覆盖正在运行的旧可执行文件不会 ETXTBSY（旧进程继续用旧 inode），
	// 也避免中途失败留下半截二进制。Windows 目标被占用等场景回退为直接覆盖。
	tmp := fmt.Sprintf("%s.new.%d", dst, os.Getpid())
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, in)
	closeErr := out.Close()
	if cerr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if cerr != nil {
			return cerr
		}
		return closeErr
	}
	_ = os.Chmod(tmp, perm)
	if err := os.Rename(tmp, dst); err == nil {
		return nil
	}
	_ = os.Remove(tmp)
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return err
	}
	out, err = os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	_ = os.Chmod(dst, perm)
	return nil
}
