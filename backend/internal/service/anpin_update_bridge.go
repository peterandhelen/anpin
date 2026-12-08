package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var customTagPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)-anpin\.(\d+)$`)

// AnpinUpdateEnabled uses only a local Unix socket; no Docker socket or shell access.
func AnpinUpdateEnabled() bool { return os.Getenv("ANPIN_UPDATE_SOCKET") != "" }

func anpinRequest(ctx context.Context, method, path string, out any) error {
	socket := os.Getenv("ANPIN_UPDATE_SOCKET")
	if socket == "" {
		return fmt.Errorf("定制镜像更新服务未配置，禁止容器内二进制更新")
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 75 * time.Second}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("定制更新服务连接失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &problem)
		return fmt.Errorf("定制更新服务: %s", problem.Error)
	}
	return json.Unmarshal(body, out)
}

func newerCustom(current, latest string) bool {
	a, b := customTagPattern.FindStringSubmatch(current), customTagPattern.FindStringSubmatch(latest)
	if len(a) != 5 || len(b) != 5 {
		return false
	}
	for i := 1; i <= 4; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return y > x
		}
	}
	return false
}

func (s *UpdateService) anpinCheck(ctx context.Context, force bool) (*UpdateInfo, error) {
	var reply struct {
		Candidate *struct {
			Release GitHubRelease `json:"release"`
		} `json:"candidate"`
		Deployment map[string]any `json:"deployment"`
	}
	path := "/check"
	if force {
		path += "?force=true"
	}
	info := &UpdateInfo{CurrentVersion: s.currentVersion, LatestVersion: s.currentVersion, BuildType: s.buildType}
	if err := anpinRequest(ctx, http.MethodGet, path, &reply); err != nil {
		info.Warning = err.Error()
		return info, nil
	}
	if reply.Candidate == nil {
		info.Warning = "定制仓库尚未发布通过验证的安装版本"
		return info, nil
	}
	r := reply.Candidate.Release
	if !customTagPattern.MatchString(r.TagName) {
		info.Warning = "定制版本标签无效"
		return info, nil
	}
	info.LatestVersion = strings.TrimPrefix(r.TagName, "v")
	info.HasUpdate = newerCustom(s.currentVersion, info.LatestVersion)
	info.ReleaseInfo = &ReleaseInfo{Name: r.Name, Body: r.Body, PublishedAt: r.PublishedAt, HTMLURL: r.HTMLURL}
	return info, nil
}

// AnpinDeploymentStatus is exposed only through the existing administrator-authenticated route.
func AnpinDeploymentStatus(ctx context.Context) (map[string]any, error) {
	var result map[string]any
	err := anpinRequest(ctx, http.MethodGet, "/status", &result)
	return result, err
}
