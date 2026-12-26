package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"
)

// ErrNoUpdate 当前已是最新版本（或无更高版本）
var ErrNoUpdate = errors.New("当前已是最新版本")

// ReleaseURL 返回公开核心仓库地址（去除任何用户信息）
func ReleaseURL() string { return "https://github.com/" + repoName() }

func apiBase() string {
	if v := strings.TrimSpace(os.Getenv("CP_UPDATE_API_BASE")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://api.github.com"
}

func repoName() string {
	if v := strings.TrimSpace(os.Getenv("CP_UPDATE_REPO")); v != "" {
		return v
	}
	return DefaultRepo
}

// GitHub 访问令牌可选：仅用于避免 API 限流，不落盘、不写入日志
func githubToken() string {
	for _, k := range []string{"CP_GH_TOKEN", "GH_TOKEN", "GITHUB_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

type ghRelease struct {
	TagName     string         `json:"tag_name"`
	Name        string         `json:"name"`
	Body        string         `json:"body"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	HTMLURL     string         `json:"html_url"`
	PublishedAt string         `json:"published_at"`
	Assets      []ReleaseAsset `json:"assets"`
}

func ghGet(ctx context.Context, path string) ([]byte, error) {
	u := apiBase() + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "cloudpan-updater")
	if tok := githubToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法访问 GitHub API：%w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == 404 {
		return nil, fmt.Errorf("公开仓库 %s 不存在或无对应 Release", repoName())
	}
	if resp.StatusCode == 403 || resp.StatusCode == 429 {
		return nil, fmt.Errorf("GitHub API 限流或拒绝访问（HTTP %d）", resp.StatusCode)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub API 返回 HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// CoreReleases 拉取公开仓库的核心 Release（vX.Y.Z），跳过 draft 与非核心标签。
func CoreReleases(ctx context.Context) ([]ghRelease, error) {
	body, err := ghGet(ctx, "/repos/"+repoName()+"/releases?per_page=50")
	if err != nil {
		return nil, err
	}
	var all []ghRelease
	if err := json.Unmarshal(body, &all); err != nil {
		return nil, fmt.Errorf("解析 Release 列表失败: %w", err)
	}
	out := make([]ghRelease, 0, len(all))
	for _, r := range all {
		if r.Draft || !IsCoreTag(strings.TrimSpace(r.TagName)) {
			continue
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("仓库 %s 暂无核心版本 Release（vX.Y.Z）", repoName())
	}
	return out, nil
}

func applyProxy(raw, proxy string) string {
	proxy = strings.TrimRight(strings.TrimSpace(proxy), "/")
	if proxy == "" {
		return raw
	}
	return proxy + "/" + raw
}

func selectAsset(r ghRelease, mode, goos, goarch, proxy string) (ReleaseInfo, error) {
	tag := strings.TrimSpace(r.TagName)
	mode = strings.ToLower(strings.TrimSpace(mode))
	goos = strings.ToLower(strings.TrimSpace(goos))
	goarch = strings.ToLower(strings.TrimSpace(goarch))
	var want string
	switch mode {
	case ModeSource:
		want = "cloudpan-source-" + tag + ".tar.gz"
	case ModeBinary:
		switch goos {
		case "windows":
			if goarch != "amd64" {
				return ReleaseInfo{}, fmt.Errorf("Windows 目前仅提供 amd64 二进制包（当前 %s）", goarch)
			}
			want = fmt.Sprintf("cloudpan-windows-amd64-%s.zip", tag)
		default:
			if goarch != "amd64" && goarch != "arm64" {
				return ReleaseInfo{}, fmt.Errorf("当前平台 %s/%s 暂无可用的二进制发布包", goos, goarch)
			}
			want = fmt.Sprintf("cloudpan-%s-%s-%s.tar.gz", goos, goarch, tag)
		}
	default:
		return ReleaseInfo{}, fmt.Errorf("未知部署形态: %s", mode)
	}
	var asset, sums *ReleaseAsset
	for i := range r.Assets {
		n := r.Assets[i].Name
		if n == want {
			a := r.Assets[i]
			asset = &a
		}
		if n == "SHA256SUMS" {
			a := r.Assets[i]
			sums = &a
		}
	}
	if asset == nil {
		names := make([]string, 0, len(r.Assets))
		for _, a := range r.Assets {
			names = append(names, a.Name)
		}
		return ReleaseInfo{}, fmt.Errorf("Release %s 缺少当前平台资产 %s（现有：%s）", tag, want, strings.Join(names, ", "))
	}
	if sums == nil {
		return ReleaseInfo{}, fmt.Errorf("Release %s 缺少 SHA256SUMS，无法校验，已拒绝更新", tag)
	}
	ver := stripV(tag)
	return ReleaseInfo{
		Tag:         tag,
		Version:     ver,
		Name:        r.Name,
		Notes:       r.Body,
		PublishedAt: r.PublishedAt,
		HTMLURL:     r.HTMLURL,
		AssetName:   want,
		AssetURL:    applyProxy(asset.URL, proxy),
		SumsURL:     applyProxy(sums.URL, proxy),
		Size:        asset.Size,
	}, nil
}

func latestStable(ctx context.Context) (ghRelease, error) {
	rels, err := CoreReleases(ctx)
	if err != nil {
		return ghRelease{}, err
	}
	var best *ghRelease
	for i := range rels {
		r := rels[i]
		if r.Prerelease || strings.Contains(stripV(r.TagName), "-") {
			continue
		}
		if best == nil || CompareVersion(stripV(r.TagName), stripV(best.TagName)) > 0 {
			best = &rels[i]
		}
	}
	if best == nil {
		return ghRelease{}, fmt.Errorf("仓库 %s 暂无稳定版核心 Release", repoName())
	}
	return *best, nil
}

func releaseByTag(ctx context.Context, tag string) (ghRelease, error) {
	tag = strings.TrimSpace(tag)
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	if !IsCoreTag(tag) {
		return ghRelease{}, fmt.Errorf("版本号格式无效（需要 vX.Y.Z）: %s", tag)
	}
	body, err := ghGet(ctx, "/repos/"+repoName()+"/releases/tags/"+url.PathEscape(tag))
	if err != nil {
		return ghRelease{}, err
	}
	var r ghRelease
	if err := json.Unmarshal(body, &r); err != nil {
		return ghRelease{}, fmt.Errorf("解析 Release %s 失败: %w", tag, err)
	}
	if r.Draft || !IsCoreTag(r.TagName) {
		return ghRelease{}, fmt.Errorf("Release %s 不是公开核心版本", tag)
	}
	return r, nil
}

// ResolveRelease 解析待更新版本：tag 为空取最新稳定核心版，否则取指定核心版。
// 仅允许升级到高于 current 的版本。
func ResolveRelease(ctx context.Context, current, tag, mode, goos, goarch, proxy string) (ReleaseInfo, error) {
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	var r ghRelease
	var err error
	if strings.TrimSpace(tag) == "" {
		r, err = latestStable(ctx)
	} else {
		r, err = releaseByTag(ctx, tag)
	}
	if err != nil {
		return ReleaseInfo{}, err
	}
	info, err := selectAsset(r, mode, goos, goarch, proxy)
	if err != nil {
		return ReleaseInfo{}, err
	}
	if CompareVersion(info.Version, current) <= 0 {
		return ReleaseInfo{}, ErrNoUpdate
	}
	return info, nil
}

// LatestInfo 返回当前部署形态可用的最新核心版本（即使不高于 current 也返回用于展示）。
func LatestInfo(ctx context.Context, mode, goos, goarch, proxy string) (ReleaseInfo, error) {
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	r, err := latestStable(ctx)
	if err != nil {
		return ReleaseInfo{}, err
	}
	return selectAsset(r, mode, goos, goarch, proxy)
}
