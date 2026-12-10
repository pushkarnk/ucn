package runner

import "testing"

func TestWatchIgnoreRules(t *testing.T) {
	for _, name := range []string{"", ".git", "main.go~", "main.tmp", "4919", "target"} {
		if !shouldIgnore(name, []string{"target"}) {
			t.Errorf("shouldIgnore(%q) = false", name)
		}
	}
	for _, name := range []string{"main.go", "v1", "src"} {
		if shouldIgnore(name, []string{"target"}) {
			t.Errorf("shouldIgnore(%q) = true", name)
		}
	}
	for _, name := range []string{".git", "__pycache__", "vendor", "deps", "obj", "bin", "demo.egg-info", "build"} {
		if !shouldIgnoreDir(name, []string{"build"}) {
			t.Errorf("shouldIgnoreDir(%q) = false", name)
		}
	}
	if shouldIgnoreDir("src", []string{"build"}) {
		t.Error("shouldIgnoreDir(src) = true")
	}
}
