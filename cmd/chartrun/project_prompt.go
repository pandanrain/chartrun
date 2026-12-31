package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/workspace"
)

func isInteractiveTTY() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// ensureProjectExists guarantees projectID exists in SQLite and its workspace directory is bootstrapped.
func ensureProjectExists(ctx context.Context, st contract.Store, workspaceDir, rawID string) string {
	proj := contract.NormalizeProjectID(rawID)
	if st != nil {
		if _, err := st.Projects().GetByID(ctx, proj); err != nil {
			display := strings.TrimSpace(rawID)
			if display == "" {
				display = proj
			}
			_ = st.Projects().Create(ctx, contract.Project{
				ID:   proj,
				Name: display,
			})
		}
	}
	if strings.TrimSpace(workspaceDir) != "" && proj != contract.DefaultProjectID {
		_, _ = workspace.BootstrapProject(workspaceDir, proj, false)
	}
	return proj
}

// promptProject resolves the target business project ID:
//  1. Explicit --project flag
//  2. CHARTRUN_PROJECT environment variable
//  3. Interactive TTY prompt (when alwaysPrompt is true, or when multiple projects exist)
//  4. Fallback to "default" in non-TTY / single-project environments
func promptProject(ctx context.Context, st contract.Store, workspaceDir, flagVal string, allowCreate, alwaysPrompt bool) string {
	if v := strings.TrimSpace(flagVal); v != "" {
		if allowCreate {
			return ensureProjectExists(ctx, st, workspaceDir, v)
		}
		return contract.NormalizeProjectID(v)
	}
	if env := strings.TrimSpace(os.Getenv("CHARTRUN_PROJECT")); env != "" {
		if allowCreate {
			return ensureProjectExists(ctx, st, workspaceDir, env)
		}
		return contract.NormalizeProjectID(env)
	}
	if !isInteractiveTTY() {
		return contract.DefaultProjectID
	}

	var projects []contract.Project
	if st != nil {
		if list, err := st.Projects().List(ctx); err == nil {
			projects = list
		}
	}
	if len(projects) == 0 {
		projects = []contract.Project{{ID: contract.DefaultProjectID, Name: "Default"}}
	}

	if !alwaysPrompt && len(projects) <= 1 {
		return projects[0].ID
	}

	reader := bufio.NewReader(os.Stdin)
	if len(projects) == 1 {
		fmt.Printf("Project ID [%s] (Enter to keep, or type a new project ID e.g. ecommerce): ", projects[0].ID)
	} else {
		fmt.Println("Select project:")
		for i, p := range projects {
			if p.Name != "" && !strings.EqualFold(p.Name, p.ID) {
				fmt.Printf("  %d) %s (%s)\n", i+1, p.ID, p.Name)
			} else {
				fmt.Printf("  %d) %s\n", i+1, p.ID)
			}
		}
		if allowCreate {
			fmt.Printf("Enter number or new project ID [1]: ")
		} else {
			fmt.Printf("Enter number or project ID [1]: ")
		}
	}

	line, _ := reader.ReadString('\n')
	input := strings.TrimSpace(line)
	if input == "" {
		return projects[0].ID
	}
	if idx, err := strconv.Atoi(input); err == nil && idx >= 1 && idx <= len(projects) {
		return projects[idx-1].ID
	}

	chosen := contract.NormalizeProjectID(input)
	for _, p := range projects {
		if p.ID == chosen {
			return p.ID
		}
	}
	if allowCreate {
		ensureProjectExists(ctx, st, workspaceDir, input)
		fmt.Printf("  -> Created project %q\n", chosen)
	}
	return chosen
}
