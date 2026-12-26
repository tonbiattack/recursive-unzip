//go:build windows

package aggregate

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

type helperResult struct {
	Leader bool     `json:"leader"`
	Paths  []string `json:"paths"`
}

// TestGatherHelper は、TestGather から子プロセスとして実行する補助テスト。
func TestGatherHelper(t *testing.T) {
	if os.Getenv("RU_AGGREGATE_HELPER") != "1" {
		t.Skip("helper process only")
	}
	readyPath := os.Getenv("RU_AGGREGATE_READY")
	goPath := os.Getenv("RU_AGGREGATE_GO")
	outputPath := os.Getenv("RU_AGGREGATE_OUTPUT")
	scope := os.Getenv("RU_AGGREGATE_SCOPE")

	var paths []string
	if err := json.Unmarshal([]byte(os.Getenv("RU_AGGREGATE_PATHS")), &paths); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(readyPath, []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(goPath); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	merged, leader := Gather(scope, paths)
	result := helperResult{Leader: leader, Paths: merged}
	body, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outputPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestGather は、同時に起動された複数インスタンスのパスが1つへ集約されることを確認する。
func TestGather(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.Join(dir, "go")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	const count = 4
	inputPaths := [][]string{
		{filepath.Join(dir, "a.zip")},
		{filepath.Join(dir, "b.zip")},
		{filepath.Join(dir, "a.zip"), filepath.Join(dir, "c.zip")},
		{filepath.Join(dir, "d.zip")},
	}

	type child struct {
		cmd        *exec.Cmd
		outputPath string
	}
	children := make([]child, 0, count)
	for i := 0; i < count; i++ {
		readyPath := filepath.Join(dir, "ready-"+string(rune('0'+i)))
		outputPath := filepath.Join(dir, "out-"+string(rune('0'+i)))
		pathsJSON, err := json.Marshal(inputPaths[i])
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGatherHelper$")
		cmd.Env = append(os.Environ(),
			"RU_AGGREGATE_HELPER=1",
			"RU_AGGREGATE_READY="+readyPath,
			"RU_AGGREGATE_GO="+goPath,
			"RU_AGGREGATE_OUTPUT="+outputPath,
			"RU_AGGREGATE_SCOPE=test-"+filepath.Base(dir),
			"RU_AGGREGATE_PATHS="+string(pathsJSON),
		)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		children = append(children, child{cmd: cmd, outputPath: outputPath})
	}

	// 全子プロセスがGatherを呼ぶ直前で待機するまで待ち、ほぼ同時に開始する。
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		ready := 0
		for i := range children {
			if _, err := os.Stat(filepath.Join(dir, "ready-"+string(rune('0'+i)))); err == nil {
				ready++
			}
		}
		if ready == count {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := os.WriteFile(goPath, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, c := range children {
		if err := c.cmd.Wait(); err != nil {
			t.Fatalf("helper failed: %v", err)
		}
	}

	var leaderPaths []string
	leaderCount := 0
	for _, c := range children {
		body, err := os.ReadFile(c.outputPath)
		if err != nil {
			t.Fatal(err)
		}
		var result helperResult
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		if result.Leader {
			leaderCount++
			leaderPaths = result.Paths
		} else if len(result.Paths) != 0 {
			t.Fatalf("follower returned paths: %v", result.Paths)
		}
	}
	if leaderCount != 1 {
		t.Fatalf("leader count = %d, want 1", leaderCount)
	}

	expected := map[string]struct{}{}
	for _, group := range inputPaths {
		for _, path := range group {
			expected[path] = struct{}{}
		}
	}
	got := make([]string, 0, len(leaderPaths))
	gotSet := map[string]struct{}{}
	for _, path := range leaderPaths {
		if _, ok := gotSet[path]; ok {
			t.Fatalf("duplicate path in leader result: %s", path)
		}
		gotSet[path] = struct{}{}
		got = append(got, path)
	}
	if len(got) != len(expected) {
		t.Fatalf("leader paths = %v, want %d unique paths", got, len(expected))
	}
	for path := range expected {
		if _, ok := gotSet[path]; !ok {
			t.Fatalf("missing path in leader result: %s", path)
		}
	}
	sort.Strings(got)
}
