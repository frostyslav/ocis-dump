package dump

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// prune removes files that are not in keep from each space root in keep, then
// removes the directories this leaves empty. keep maps a space root (for
// example <outdir>/personal/jdoe) to the output paths of every file that
// exists in OCIS.
//
// Pruning never runs after an incomplete read of the storage, because a
// missing entry would then look like a deleted file. It never touches
// directories outside the space roots seen in this run, and it leaves a root
// alone when OCIS reported no files for it.
func prune(keep map[string]map[string]struct{}, dryRun bool, stats *Stats, log *logger) {
	if len(keep) == 0 {
		return
	}
	if stats.Errors > 0 || log.warnings > 0 {
		log.warn("Prune skipped: this run had errors or warnings, so the OCIS read may be incomplete")
		return
	}
	roots := make([]string, 0, len(keep))
	for r := range keep {
		roots = append(roots, r)
	}
	sort.Strings(roots)
	for _, root := range roots {
		if len(keep[root]) == 0 {
			log.warn("Prune skipped for %s: OCIS reported no files, refusing to empty it", root)
			continue
		}
		pruneRoot(root, keep[root], dryRun, stats, log)
	}
}

// pruneRoot deletes the files under root that are not in keep. Every removal
// goes through an os.Root, so a symlink swapped in during the walk can't make
// it delete anything outside root.
func pruneRoot(root string, keep map[string]struct{}, dryRun bool, stats *Stats, log *logger) {
	r, err := os.OpenRoot(root)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.error("    prune: cannot open %s: %v", root, err)
			stats.Errors++
		}
		return
	}
	defer func() { _ = r.Close() }()

	var dirs []string
	err = fs.WalkDir(r.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel != "." {
				dirs = append(dirs, rel)
			}
			return nil
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		if _, ok := keep[full]; ok {
			return nil
		}
		if dryRun {
			log.info("    would prune %s", full)
			stats.Pruned++
			return nil
		}
		if err := r.Remove(filepath.FromSlash(rel)); err != nil {
			log.error("    FAILED to prune %s: %v", full, err)
			stats.Errors++
			return nil
		}
		stats.Pruned++
		log.debug("    Pruned %s", full)
		return nil
	})
	if err != nil {
		log.error("    prune walk of %s: %v", root, err)
		stats.Errors++
	}
	if dryRun {
		return
	}
	// WalkDir visits parents before children, so reverse order removes the
	// deepest directories first. Remove only succeeds on empty directories.
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = r.Remove(filepath.FromSlash(dirs[i]))
	}
}
