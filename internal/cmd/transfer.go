package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The tools answer with text for people and AIs: wr takes the links out of it.
var (
	uploadURLRE   = regexp.MustCompile(`curl -fsS -T \S+ ('[^']+'|\S+)`)
	downloadURLRE = regexp.MustCompile(`(?m)^url \(valid[^)]*\): (\S+)`)
)

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return s
}

func uploadURL(text string) (string, error) {
	m := uploadURLRE.FindStringSubmatch(text)
	if m == nil {
		return "", errors.New("the server gave no upload link: " + strings.TrimSpace(text))
	}
	return unquote(m[1]), nil
}

func downloadURL(text string) (string, error) {
	m := downloadURLRE.FindStringSubmatch(text)
	if m == nil {
		return "", errors.New("the server gave no download link: " + strings.TrimSpace(text))
	}
	return unquote(m[1]), nil
}

var transferClient = &http.Client{Timeout: 2 * time.Hour}

// putFile sends a local file to a signed upload link.
func putFile(ctx context.Context, url, local string) error {
	f, err := os.Open(local)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.IsDir() {
		return fmt.Errorf("%s is a folder: upload its files one by one", local)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, f)
	if err != nil {
		return err
	}
	req.ContentLength = st.Size()
	resp, err := transferClient.Do(req)
	if err != nil {
		return fmt.Errorf("upload failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("upload failed: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// getFile saves a signed download link to a local path ("-" for stdout); it does not replace a file unless force.
func getFile(ctx context.Context, url, local string, force bool, stdout io.Writer) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := transferClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	if local == "-" {
		return io.Copy(stdout, resp.Body)
	}
	if dir := filepath.Dir(local); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return 0, err
		}
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(local, flags, 0o644)
	if errors.Is(err, os.ErrExist) {
		return 0, fmt.Errorf("%s already exists: pass --force to replace it", local)
	}
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(local)
		return 0, err
	}
	return n, nil
}

// destPath joins a remote destination and a local file name: "" or a folder ending in "/" take the name.
func destPath(dest, local string) string {
	name := filepath.Base(local)
	if dest == "" {
		return name
	}
	if strings.HasSuffix(dest, "/") {
		return dest + name
	}
	return dest
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// copiedPaths reads the "- path (size)" lines of project_pull.
var copiedRE = regexp.MustCompile(`(?m)^- (.+) \([0-9.]+ ?[KMGT]?B\)`)

func copiedPaths(text string) []string {
	var out []string
	for _, m := range copiedRE.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}
