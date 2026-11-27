package dump

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// pruneFixture dumps the long-ID space (one file, hello.txt) once and returns
// the OCIS root, the output directory and the space directory in the output.
func pruneFixture(t *testing.T) (top, out, spaceOut string) {
	t.Helper()
	top = t.TempDir()
	longSpace(t, top, true)
	out = filepath.Join(top, "out")
	if _, _, err := runDump(Options{TopDir: top, OutDir: out, Quiet: true}); err != nil {
		t.Fatal(err)
	}
	return top, out, filepath.Join(out, "personal", "testuser")
}

func TestPrune(t *testing.T) {
	t.Run("removes files and empty dirs that left OCIS", func(t *testing.T) {
		top, out, space := pruneFixture(t)
		writeFile(t, filepath.Join(space, "gone", "deep", "old.txt"), "old")
		writeFile(t, filepath.Join(space, "stale.txt"), "stale")

		so, _, err := runDump(Options{TopDir: top, OutDir: out, Prune: true})
		if err != nil {
			t.Fatal(err)
		}
		if exists(filepath.Join(space, "stale.txt")) || exists(filepath.Join(space, "gone")) {
			t.Error("stale file or empty directory survived")
		}
		if !exists(filepath.Join(space, "hello.txt")) {
			t.Error("file that is still in OCIS was removed")
		}
		if !strings.Contains(so, "Pruned:  2") {
			t.Errorf("summary:\n%s", so)
		}
	})

	t.Run("off by default", func(t *testing.T) {
		top, out, space := pruneFixture(t)
		writeFile(t, filepath.Join(space, "stale.txt"), "stale")
		so, _, _ := runDump(Options{TopDir: top, OutDir: out})
		if !exists(filepath.Join(space, "stale.txt")) {
			t.Error("file removed without --prune")
		}
		if strings.Contains(so, "Pruned:") {
			t.Errorf("summary mentions pruning:\n%s", so)
		}
	})

	t.Run("dry run reports and keeps files", func(t *testing.T) {
		top, out, space := pruneFixture(t)
		writeFile(t, filepath.Join(space, "stale.txt"), "stale")
		so, _, _ := runDump(Options{TopDir: top, OutDir: out, Prune: true, DryRun: true})
		if !exists(filepath.Join(space, "stale.txt")) {
			t.Error("dry run removed a file")
		}
		if !strings.Contains(so, "would prune") || !strings.Contains(so, "Pruned:  1") {
			t.Errorf("output:\n%s", so)
		}
	})

	t.Run("leaves other spaces alone", func(t *testing.T) {
		top, out, _ := pruneFixture(t)
		other := filepath.Join(out, "personal", "someoneelse", "keep.txt")
		writeFile(t, other, "x")
		_, _, _ = runDump(Options{TopDir: top, OutDir: out, Prune: true})
		if !exists(other) {
			t.Error("pruned a space that was not part of this run")
		}
	})

	t.Run("user filter does not prune other users", func(t *testing.T) {
		top, out, space := pruneFixture(t)
		writeFile(t, filepath.Join(space, "stale.txt"), "stale")
		_, _, _ = runDump(Options{TopDir: top, OutDir: out, Prune: true, User: "nobody"})
		if !exists(filepath.Join(space, "stale.txt")) {
			t.Error("pruned a space excluded by the user filter")
		}
	})

	t.Run("skipped after a warning", func(t *testing.T) {
		top, out, space := pruneFixture(t)
		writeFile(t, filepath.Join(space, "stale.txt"), "stale")
		spaceDir := filepath.Join(top, "storage/users/spaces", longSpaceID[:16], longSpaceID[16:])
		// A node whose parent cannot be resolved makes the read incomplete.
		writeMPK(t, filepath.Join(spaceDir, "nodes"), "1111111122222222333333334444444b", map[string]string{
			"user.ocis.parentid": "ffffffff00000000ffffffff00000000", "user.ocis.blobid": "bbbbbbbb11111111bbbbbbbb22222222", "user.ocis.name": "lost.txt",
		})
		_, se, _ := runDump(Options{TopDir: top, OutDir: out, Prune: true})
		if !exists(filepath.Join(space, "stale.txt")) {
			t.Error("pruned after an incomplete read")
		}
		if !strings.Contains(se, "Prune skipped") {
			t.Errorf("stderr:\n%s", se)
		}
	})

	t.Run("refuses to empty a space", func(t *testing.T) {
		top := t.TempDir()
		longSpace(t, top, false)
		out := filepath.Join(top, "out")
		keepMe := filepath.Join(out, "personal", "testuser", "important.txt")
		writeFile(t, keepMe, "x")
		_, se, _ := runDump(Options{TopDir: top, OutDir: out, Prune: true})
		if !exists(keepMe) {
			t.Error("emptied a space that OCIS reported as having no files")
		}
		if !strings.Contains(se, "refusing to empty") {
			t.Errorf("stderr:\n%s", se)
		}
	})

	t.Run("info and list never prune", func(t *testing.T) {
		top, out, space := pruneFixture(t)
		writeFile(t, filepath.Join(space, "stale.txt"), "stale")
		_, _, _ = runDump(Options{TopDir: top, OutDir: out, Prune: true, Info: true})
		_, _, _ = runDump(Options{TopDir: top, OutDir: out, Prune: true, List: true})
		if !exists(filepath.Join(space, "stale.txt")) {
			t.Error("info or list mode pruned")
		}
	})

	t.Run("does not touch the changes dir", func(t *testing.T) {
		top, out, space := pruneFixture(t)
		changes := filepath.Join(top, "changes")
		queued := filepath.Join(changes, "personal", "testuser", "queued.txt")
		writeFile(t, queued, "q")
		writeFile(t, filepath.Join(space, "stale.txt"), "stale")
		_, _, _ = runDump(Options{TopDir: top, OutDir: out, ChangesDir: changes, Prune: true})
		if !exists(queued) {
			t.Error("prune removed a file from the changes dir")
		}
	})

	t.Run("removes a stale symlink without following it", func(t *testing.T) {
		top, out, space := pruneFixture(t)
		target := filepath.Join(t.TempDir(), "target.txt")
		writeFile(t, target, "t")
		if err := os.Symlink(target, filepath.Join(space, "link")); err != nil {
			t.Skip("symlinks unavailable:", err)
		}
		_, _, _ = runDump(Options{TopDir: top, OutDir: out, Prune: true})
		if exists(filepath.Join(space, "link")) {
			t.Error("symlink survived")
		}
		if !exists(target) {
			t.Error("symlink target was removed")
		}
	})
}
