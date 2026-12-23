package plugin

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestEmbeddedStudio(t *testing.T) {
	if err := fstest.TestFS(Assets, "plugin.json", "mcp_config.json", "skills/moonagy/SKILL.md", "sidecars/moonagy_studio/main.mjs", "sidecars/moonagy_studio/sidecar.json", "rules/AGENTS.md"); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"sidecars/*", "skills/*"} {
		matches, err := fs.Glob(Assets, pattern)
		if err != nil || len(matches) != 1 {
			t.Fatalf("unexpected assets %s: %v, %v", pattern, matches, err)
		}
	}
}
