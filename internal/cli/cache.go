package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yanickxia/agent-env/internal/config"
	"github.com/yanickxia/agent-env/internal/sourcecache"
)

func newCacheCmd() *cobra.Command {
	c := &cobra.Command{
		Use: "cache", Short: "Manage shared per-repository skill caches",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	var dryRun bool
	u := &cobra.Command{
		Use: "update [SOURCE...]", Short: "Refresh cached skills without installing them",
		Long: "Install fresh skill copies into the shared cache. Without SOURCE, refresh\n" +
			"all previously cached repositories; explicit sources also populate an empty cache.\n" +
			"Only the current skills are retained; temporary repositories are removed.\n" +
			"The next apply installs the new content. Local sources are used directly and\n" +
			"are never copied into the cache. This does not upgrade the agent-env binary.",
		RunE: func(cmd *cobra.Command, args []string) error {
			home := config.DefaultHome()
			root, err := filepath.Abs(config.CachePath(os.Getenv, home))
			if err != nil {
				return err
			}
			cache := sourcecache.Cache{Root: root, Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr()}
			var sources []sourcecache.Source
			if len(args) == 0 {
				sources, err = cache.Sources()
				if err != nil {
					return err
				}
			} else {
				cwd, err := os.Getwd()
				if err != nil {
					return err
				}
				for _, arg := range args {
					s, err := sourcecache.Parse(config.ExpandSource(home, arg), cwd)
					if err != nil {
						return err
					}
					if s.Local {
						fmt.Fprintf(cmd.OutOrStdout(), "# local source (not cached): %s\n", arg)
						continue
					}
					sources = append(sources, s)
				}
			}
			seen := map[string]bool{}
			var failures []string
			for _, s := range sources {
				if seen[s.ID()] {
					continue
				}
				seen[s.ID()] = true
				if dryRun {
					fmt.Fprintf(cmd.OutOrStdout(), "# would update cache: %s\n", s.String())
					continue
				}
				updated, err := cache.Ensure(s, nil, true)
				if err != nil {
					failures = append(failures, fmt.Sprintf("%s: %v", s.String(), err))
					continue
				}
				if updated.Refreshed {
					fmt.Fprintf(cmd.OutOrStdout(), "# cache updated: %s\n", s.String())
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "# cache unchanged: %s\n", s.String())
				}
			}
			if len(sources) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "# no cached remote sources; nothing to update")
			}
			if len(failures) > 0 {
				return &ExitError{Code: 1, Msg: "agent-env: cache update failed:\n" + strings.Join(failures, "\n")}
			}
			return nil
		},
	}
	u.Flags().BoolVar(&dryRun, "dry-run", false, "print sources without downloading or writing")
	c.AddCommand(u)
	c.AddCommand(&cobra.Command{
		Use: "clean", Short: "Convert old caches locally and remove abandoned downloads",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := filepath.Abs(config.CachePath(os.Getenv, config.DefaultHome()))
			if err != nil {
				return err
			}
			cache := sourcecache.Cache{Root: root, Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr()}
			if err := cache.Clean(); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "# cache cleaned: only current skills retained")
			return nil
		},
	})
	return c
}
