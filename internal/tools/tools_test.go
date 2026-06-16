package tools

import "testing"

func TestResolveInWorkspace(t *testing.T) {
	ws := "/runs/x/worktree"
	ok := []struct{ in, want string }{
		{"a.txt", "/runs/x/worktree/a.txt"},
		{"dir/b.go", "/runs/x/worktree/dir/b.go"},
		{"./c", "/runs/x/worktree/c"},
		{"dir/../d", "/runs/x/worktree/d"},
	}
	for _, tc := range ok {
		got, err := resolveInWorkspace(ws, tc.in)
		if err != nil {
			t.Errorf("resolveInWorkspace(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("resolveInWorkspace(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	bad := []string{"", "/etc/passwd", "../escape", "../../x", "dir/../../escape"}
	for _, in := range bad {
		if _, err := resolveInWorkspace(ws, in); err == nil {
			t.Errorf("resolveInWorkspace(%q) expected error, got none", in)
		}
	}
}

func TestForbiddenFlag(t *testing.T) {
	forbidden := []string{
		"--output_base", "--output_base=/tmp/x", "--run_under",
		"--run_under=sudo", "--script_path=/tmp/s", "--bazelrc=/tmp/rc",
	}
	for _, f := range forbidden {
		if !forbiddenFlag(f) {
			t.Errorf("forbiddenFlag(%q) = false, want true", f)
		}
	}
	allowed := []string{"//:hello", "--test_output=errors", "-c", "opt", "--keep_going"}
	for _, f := range allowed {
		if forbiddenFlag(f) {
			t.Errorf("forbiddenFlag(%q) = true, want false", f)
		}
	}
}
