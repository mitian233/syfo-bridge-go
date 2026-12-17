package cli

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/update"
	"github.com/mitian233/syfo-bridge-go/internal/version"
)

func handleVersion(flags *parsedArgs, ioStreams IO) (int, error) {
	if flags.bools["json"] {
		return 0, emitJSON(ioStreams.Stdout, map[string]any{
			"name":    "syfo-bridge",
			"version": version.Display(version.Version),
		})
	}
	fmt.Fprintf(ioStreams.Stdout, "syfo-bridge %s\n", version.Display(version.Version))
	return 0, nil
}

func handleUpdate(ctx context.Context, flags *parsedArgs, ioStreams IO) (int, error) {
	sub := ""
	if len(flags.positionals) > 1 {
		sub = flags.positionals[1]
	}
	if sub != "" && sub != "check" && sub != "enable" && sub != "disable" && sub != "status" {
		return 1, fmt.Errorf("Unknown update subcommand: %s", sub)
	}
	sessionPath := resolveSessionPath(flags)
	configPath := update.ConfigPathForSession(sessionPath)
	if sub == "enable" || sub == "disable" {
		enabled := sub == "enable"
		st, err := update.SetAutoUpdate(configPath, enabled)
		if err != nil {
			return 1, err
		}
		if flags.bools["json"] {
			return 0, emitJSON(ioStreams.Stdout, st)
		}
		if enabled {
			fmt.Fprintf(ioStreams.Stdout, "Auto-update checks enabled (saved to %s).\n", st.ConfigPath)
			if st.EnvDisabled {
				fmt.Fprintln(ioStreams.Stdout, "Note: SYFO_BRIDGE_NO_UPDATE_CHECK is currently set, so passive checks remain disabled in this environment.")
			}
		} else {
			fmt.Fprintf(ioStreams.Stdout, "Auto-update checks disabled (saved to %s).\n", st.ConfigPath)
		}
		return 0, nil
	}
	if sub == "status" {
		st, err := update.GetAutoUpdateStatus(configPath)
		if err != nil {
			return 1, err
		}
		if flags.bools["json"] {
			return 0, emitJSON(ioStreams.Stdout, st)
		}
		state := "enabled"
		if !st.AutoUpdate {
			state = "disabled"
		}
		effective := "enabled"
		if !st.Effective {
			effective = "disabled"
		}
		fmt.Fprintf(ioStreams.Stdout, "Auto-update (config):    %s\n", state)
		fmt.Fprintf(ioStreams.Stdout, "Auto-update (effective): %s\n", effective)
		if st.EnvDisabled {
			fmt.Fprintln(ioStreams.Stdout, "Env override:            SYFO_BRIDGE_NO_UPDATE_CHECK is set")
		}
		if st.ConfigPath != "" {
			fmt.Fprintf(ioStreams.Stdout, "Config file:             %s\n", st.ConfigPath)
		}
		return 0, nil
	}
	check := update.CheckOptions{CachePath: update.CachePathForSession(sessionPath)}
	if sub == "" {
		result, err := update.Apply(ctx, update.ApplyOptions{
			CheckOptions: check,
			Force:        flags.bools["force"],
			BinDir:       os.Getenv("SYFO_BRIDGE_BIN_DIR"),
			SkillsDir:    os.Getenv("SYFO_BRIDGE_SKILLS_DIR"),
		})
		if err != nil {
			return 1, err
		}
		if flags.bools["json"] {
			return 0, emitJSON(ioStreams.Stdout, result)
		}
		if !result.Updated {
			fmt.Fprintf(ioStreams.Stdout, "No update available (current %s, latest %s).\n", version.Display(result.CurrentVersion), version.Display(result.LatestVersion))
			return 0, nil
		}
		fmt.Fprintf(ioStreams.Stdout, "Updated syfo-bridge and syfo-bridge-mcp: %s -> %s in %s\n", version.Display(result.CurrentVersion), version.Display(result.LatestVersion), result.BinDir)
		if !result.ChecksumVerified {
			fmt.Fprintln(ioStreams.Stderr, "Warning: release had no checksums.txt. SHA256 was not verified.")
		}
		for _, skill := range result.Skills {
			fmt.Fprintf(ioStreams.Stdout, "Skill %s: %s\n", skill.Name, skill.Status)
		}
		return 0, nil
	}
	res, err := update.Check(ctx, check)
	if err != nil {
		return 1, err
	}
	if flags.bools["json"] {
		return 0, emitJSON(ioStreams.Stdout, res)
	}
	fmt.Fprintf(ioStreams.Stdout, "Current version: %s\n", version.Display(res.CurrentVersion))
	fmt.Fprintf(ioStreams.Stdout, "Latest version:  %s\n", version.Display(res.LatestVersion))
	if res.UpdateAvailable {
		fmt.Fprintln(ioStreams.Stdout, "Status:          update available")
		if res.ReleaseURL != "" {
			fmt.Fprintf(ioStreams.Stdout, "Release page:    %s\n", res.ReleaseURL)
		}
		if res.AssetURL != "" {
			fmt.Fprintf(ioStreams.Stdout, "Download asset:  %s\n", res.AssetURL)
		}
	} else {
		fmt.Fprintln(ioStreams.Stdout, "Status:          up to date")
	}
	return 0, nil
}

func shouldPassiveUpdateCheck(cmd, sub string, flags *parsedArgs, ioStreams IO) bool {
	if flags == nil || flags.bools["json"] || flags.bools["help"] || flags.bools["version"] {
		return false
	}
	if cmd == "" || cmd == "version" || cmd == "update" || cmd == "watch" {
		return false
	}
	if cmd == "subagent" && (sub == "watch" || flags.bools["watch"]) {
		return false
	}
	if !update.IsAutoUpdateEnabled(update.ConfigPathForSession(resolveSessionPath(flags))) {
		return false
	}
	stderrFile, ok := ioStreams.Stderr.(*os.File)
	return ok && isTerminal(stderrFile)
}

func startPassiveUpdateCheck(ctx context.Context, cmd, sub string, flags *parsedArgs, ioStreams IO) func() {
	if !shouldPassiveUpdateCheck(cmd, sub, flags, ioStreams) {
		return func() {}
	}
	sessionPath := resolveSessionPath(flags)
	ch := make(chan *update.Result, 1)
	go func() {
		ch <- update.CheckPassive(ctx, sessionPath)
	}()
	return func() {
		select {
		case res := <-ch:
			if notice := update.FormatNotice(res); notice != "" {
				fmt.Fprintf(ioStreams.Stderr, "\n%s\n", notice)
			}
		case <-time.After(200 * time.Millisecond):
		}
	}
}
