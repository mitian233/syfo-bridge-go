package update

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// ApplyOptions configures a fresh release check and installation.
type ApplyOptions struct {
	CheckOptions
	Force           bool
	BinDir          string
	SkillsDir       string
	DownloadTimeout time.Duration
}

type ApplyResult struct {
	CurrentVersion   string        `json:"currentVersion"`
	LatestVersion    string        `json:"latestVersion"`
	Updated          bool          `json:"updated"`
	Forced           bool          `json:"forced"`
	AssetName        string        `json:"assetName,omitempty"`
	AssetURL         string        `json:"assetUrl,omitempty"`
	ChecksumVerified bool          `json:"checksumVerified"`
	BinDir           string        `json:"binDir,omitempty"`
	BinariesUpdated  []string      `json:"binariesUpdated,omitempty"`
	SkillsDir        string        `json:"skillsDir,omitempty"`
	Skills           []SkillResult `json:"skills,omitempty"`
	ReleaseURL       string        `json:"releaseUrl,omitempty"`
}

type SkillResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Target string `json:"target,omitempty"`
}

// Apply installs the latest matching release, bypassing the passive check cache.
func Apply(ctx context.Context, opts ApplyOptions) (*ApplyResult, error) {
	check := opts.CheckOptions
	check.UseCache = false
	check.CachePath = "" // Never publish a new cache entry for a failed installation.
	res, err := Check(ctx, check)
	if err != nil {
		return nil, err
	}
	result := &ApplyResult{CurrentVersion: res.CurrentVersion, LatestVersion: res.LatestVersion, Forced: opts.Force, AssetName: res.AssetName, AssetURL: res.AssetURL, ReleaseURL: res.ReleaseURL}
	if !res.UpdateAvailable && !opts.Force {
		return result, nil
	}
	if res.AssetURL == "" {
		return nil, fmt.Errorf("no matching release archive for this platform in %s", res.LatestVersion)
	}
	work, err := os.MkdirTemp("", "syfo-update-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	archive := filepath.Join(work, "archive")
	if err := fetchArchive(ctx, opts, res, archive); err != nil {
		return nil, err
	}
	result.ChecksumVerified = res.ChecksumsURL != ""
	windows := opts.GOOS == "windows" || (opts.GOOS == "" && runtime.GOOS == "windows")
	root := filepath.Join(work, "release")
	if err := extractArchive(archive, root, windows); err != nil {
		return nil, fmt.Errorf("extract %s: %w", res.AssetName, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	if len(entries) == 1 && entries[0].IsDir() {
		root = filepath.Join(root, entries[0].Name())
	}
	result.BinDir = opts.BinDir
	if result.BinDir == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		exe, err = filepath.EvalSymlinks(exe)
		if err != nil {
			return nil, err
		}
		result.BinDir = filepath.Dir(exe)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := result.install(root, opts.SkillsDir, windows); err != nil {
		return nil, err
	}
	result.Updated = true
	if opts.CachePath != "" {
		res.CurrentVersion = res.LatestVersion
		res.UpdateAvailable = false
		_ = saveCache(opts.CachePath, res)
	}
	return result, nil
}

func (result *ApplyResult) install(root, skillsDir string, windows bool) (err error) {
	if err := os.MkdirAll(result.BinDir, 0755); err != nil {
		return err
	}
	// Each replacement owns a temporary directory on the destination filesystem.
	// Unwind in reverse order, including when a later skill cannot be installed.
	var changes []*replacement
	defer func() {
		for i := len(changes) - 1; i >= 0; i-- {
			change := changes[i]
			if err != nil {
				if undoErr := change.undo(); undoErr != nil {
					err = fmt.Errorf("%w; restoring %s failed (saved in %s): %v", err, change.dst, change.work, undoErr)
					continue
				}
			}
			os.RemoveAll(change.work)
		}
	}()
	for _, name := range []string{"syfo-bridge", "syfo-bridge-mcp"} {
		if windows {
			name += ".exe"
		}
		dst := filepath.Join(result.BinDir, name)
		info, err := os.Lstat(dst)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if info != nil && !info.Mode().IsRegular() {
			return fmt.Errorf("expected regular binary at %s", dst)
		}
		change := &replacement{dst: dst}
		changes = append(changes, change)
		if err := change.replace(filepath.Join(root, name), info != nil, false, windows); err != nil {
			return err
		}
		result.BinariesUpdated = append(result.BinariesUpdated, name)
	}
	src := filepath.Join(root, "skills")
	entries, err := os.ReadDir(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if skillsDir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			skillsDir = filepath.Join(home, ".agents", "skills")
		}
		result.SkillsDir = skillsDir
		if err := os.MkdirAll(skillsDir, 0755); err != nil {
			return err
		}
		skill := SkillResult{Name: entry.Name(), Status: "installed"}
		dst := filepath.Join(skillsDir, skill.Name)
		info, err := os.Lstat(dst)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if info != nil && info.Mode()&os.ModeSymlink != 0 {
			skill.Status = "skipped_symlink"
			skill.Target, err = os.Readlink(dst)
			if err != nil {
				return err
			}
		} else {
			if info != nil {
				if !info.IsDir() {
					return fmt.Errorf("expected skill directory at %s", dst)
				}
				skill.Status = "updated"
			}
			change := &replacement{dst: dst}
			changes = append(changes, change)
			if err := change.replace(filepath.Join(src, skill.Name), info != nil, true, windows); err != nil {
				return err
			}
		}
		result.Skills = append(result.Skills, skill)
	}
	return nil
}

type replacement struct {
	dst, work, old string
	installed      bool
}

func (c *replacement) replace(src string, exists, skill, windows bool) error {
	work, err := os.MkdirTemp(filepath.Dir(c.dst), ".syfo-update-*")
	if err != nil {
		return err
	}
	c.work = work
	next := filepath.Join(work, "new")
	if skill {
		err = copySkill(src, next)
	} else {
		info, statErr := os.Stat(src)
		if statErr != nil {
			return statErr
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("invalid executable: %s", src)
		}
		err = copyFile(src, next, 0755)
	}
	if err != nil {
		return err
	}
	if exists {
		old := filepath.Join(work, filepath.Base(c.dst)+".old")
		if windows || skill {
			err = os.Rename(c.dst, old)
		} else {
			// Keep the live Unix executable in place until the atomic rename.
			err = os.Link(c.dst, old)
		}
		if err != nil {
			return err
		}
		c.old = old
	}
	if err := os.Rename(next, c.dst); err != nil {
		return err
	}
	c.installed = true
	return nil
}

func (c *replacement) undo() error {
	if c.installed {
		if err := os.Rename(c.dst, filepath.Join(c.work, "new")); err != nil {
			return err
		}
	}
	if c.old != "" {
		return os.Rename(c.old, c.dst)
	}
	return nil
}

func copySkill(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.Mkdir(target, 0755)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(mode)
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}
