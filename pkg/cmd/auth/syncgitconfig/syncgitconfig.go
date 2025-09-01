package syncgitconfig

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/MakeNowJust/heredoc"
	"github.com/cli/cli/v2/api"
	"github.com/cli/cli/v2/git"
	"github.com/cli/cli/v2/internal/gh"
	"github.com/cli/cli/v2/internal/ghinstance"
	"github.com/cli/cli/v2/pkg/cmdutil"
	"github.com/cli/cli/v2/pkg/iostreams"
	"github.com/spf13/cobra"
)

type SyncGitConfigOptions struct {
	HttpClient func() (*http.Client, error)
	IO         *iostreams.IOStreams
	Config     func() (gh.Config, error)
	GitClient  *git.Client

	Hostname string
	Global   bool
}

func NewCmdSyncGitConfig(f *cmdutil.Factory, runF func(*SyncGitConfigOptions) error) *cobra.Command {
	opts := &SyncGitConfigOptions{
		HttpClient: f.HttpClient,
		IO:         f.IOStreams,
		Config:     f.Config,
		GitClient:  f.GitClient,
		Global:     true,
	}

	cmd := &cobra.Command{
		Use:   "sync-gitconfig",
		Short: "Sync Git configuration with GitHub account information",
		Long: heredoc.Docf(`
			Sync your Git configuration with your authenticated GitHub account information.

			This command will update your Git configuration's user.name and user.email
			settings to match your GitHub account's name and email address.

			By default, it updates the global Git configuration. Use %[1]s--local%[1]s
			to update only the repository-specific configuration.
		`, "`"),
		Example: heredoc.Doc(`
			# Sync global Git configuration with GitHub account
			$ gh auth sync-gitconfig

			# Sync local repository Git configuration
			$ gh auth sync-gitconfig --local

			# Sync for a specific GitHub host
			$ gh auth sync-gitconfig --hostname enterprise.example.com
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			if runF != nil {
				return runF(opts)
			}

			return syncGitConfigRun(opts)
		},
	}

	cmd.Flags().StringVarP(&opts.Hostname, "hostname", "h", "", "The hostname of the GitHub instance to sync from")
	cmd.Flags().BoolVarP(&opts.Global, "global", "g", true, "Update global Git configuration")
	localFlag := cmd.Flags().BoolP("local", "l", false, "Update local repository Git configuration")
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if *localFlag {
			opts.Global = false
		}
		if opts.Hostname != "" {
			if err := ghinstance.HostnameValidator(opts.Hostname); err != nil {
				return fmt.Errorf("error validating hostname %q: %w", opts.Hostname, err)
			}
		}
		return nil
	}
	cmd.MarkFlagsMutuallyExclusive("global", "local")

	return cmd
}

func syncGitConfigRun(opts *SyncGitConfigOptions) error {
	cfg, err := opts.Config()
	if err != nil {
		return err
	}

	hostname := opts.Hostname
	if hostname == "" {
		hostname, _ = cfg.Authentication().DefaultHost()
	}

	if hostname == "" {
		cs := opts.IO.ColorScheme()
		fmt.Fprintf(
			opts.IO.ErrOut,
			"You are not logged into any GitHub hosts. Run %s to authenticate.\n",
			cs.Bold("gh auth login"),
		)
		return cmdutil.SilentError
	}

	httpClient, err := opts.HttpClient()
	if err != nil {
		return err
	}

	apiClient := api.NewClientFromHTTP(httpClient)
	
	// Get user's name and email from GitHub
	var name, email string
	name, email, err = api.CurrentUserNameAndEmail(apiClient, hostname)
	if err != nil {
		// Check if the error is due to missing email scope
		if strings.Contains(err.Error(), "email") || strings.Contains(err.Error(), "scope") {
			// Try to get just the login name
			login, loginErr := api.CurrentLoginName(apiClient, hostname)
			if loginErr != nil {
				return fmt.Errorf("failed to get user information from GitHub: please check authentication")
			}
			name = login
			email = ""
		} else {
			return fmt.Errorf("failed to get user information from GitHub: please check authentication and network connectivity")
		}
	}

	// If name is empty, fallback to login name
	if name == "" {
		login, err := api.CurrentLoginName(apiClient, hostname)
		if err != nil {
			return fmt.Errorf("failed to get user login from GitHub: please check authentication")
		}
		name = login
	}

	// Validate and sanitize input values
	if err := validateGitConfigValue(name); err != nil {
		return fmt.Errorf("invalid name from GitHub profile: %w", err)
	}
	if email != "" {
		if err := validateGitConfigValue(email); err != nil {
			return fmt.Errorf("invalid email from GitHub profile: %w", err)
		}
	}

	cs := opts.IO.ColorScheme()

	// Determine scope flag
	scopeFlag := "--global"
	scopeDesc := "global"
	if !opts.Global {
		scopeFlag = "--local"
		scopeDesc = "local"
	}

	// Update Git configuration using secure Git client
	ctx := context.Background()
	if name != "" {
		args := []string{"config", scopeFlag, "user.name", name}
		cmd, err := opts.GitClient.Command(ctx, args...)
		if err != nil {
			return fmt.Errorf("failed to create git command: %w", err)
		}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to set git user.name: %w", err)
		}
		fmt.Fprintf(opts.IO.ErrOut, "%s Set %s Git config user.name to %s\n", 
			cs.SuccessIcon(), scopeDesc, cs.Bold(name))
	} else {
		fmt.Fprintf(opts.IO.ErrOut, "%s No name found in GitHub profile, skipping user.name\n", 
			cs.WarningIcon())
	}

	if email != "" {
		args := []string{"config", scopeFlag, "user.email", email}
		cmd, err := opts.GitClient.Command(ctx, args...)
		if err != nil {
			return fmt.Errorf("failed to create git command: %w", err)
		}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to set git user.email: %w", err)
		}
		fmt.Fprintf(opts.IO.ErrOut, "%s Set %s Git config user.email to %s\n", 
			cs.SuccessIcon(), scopeDesc, cs.Bold(email))
	} else {
		fmt.Fprintf(opts.IO.ErrOut, "%s No email found. To sync email, run: gh auth refresh -s user:email\n", 
			cs.WarningIcon())
	}

	// Show current configuration
	fmt.Fprintf(opts.IO.ErrOut, "\n%s Current Git configuration:\n", cs.Bold("Summary"))
	
	// Get current configuration using secure Git client
	nameArgs := []string{"config", scopeFlag, "user.name"}
	nameCmd, err := opts.GitClient.Command(ctx, nameArgs...)
	if err == nil {
		currentName, _ := nameCmd.Output()
		if len(currentName) > 0 {
			fmt.Fprintf(opts.IO.ErrOut, "  user.name:  %s\n", cs.Cyan(string(currentName[:len(currentName)-1])))
		}
	}
	
	emailArgs := []string{"config", scopeFlag, "user.email"}
	emailCmd, err := opts.GitClient.Command(ctx, emailArgs...)
	if err == nil {
		currentEmail, _ := emailCmd.Output()
		if len(currentEmail) > 0 {
			fmt.Fprintf(opts.IO.ErrOut, "  user.email: %s\n", cs.Cyan(string(currentEmail[:len(currentEmail)-1])))
		}
	}

	return nil
}

// validateGitConfigValue validates that a value is safe to use in git config
// This prevents command injection and other security issues
func validateGitConfigValue(value string) error {
	if value == "" {
		return nil // Empty values are acceptable
	}
	
	// Check for potentially dangerous characters that could be used for command injection
	dangerousChars := []string{
		"\n", "\r", "\t", // Control characters (newlines, carriage return, tabs)
		"\x00",           // Null bytes
		";", "&", "|",    // Command separators
		"`", "$",         // Command substitution
		"\\",             // Escape sequences
	}
	
	for _, char := range dangerousChars {
		if strings.Contains(value, char) {
			return fmt.Errorf("contains unsafe character: %q", char)
		}
	}
	
	// Check for other control characters (except tab which is handled above)
	if strings.ContainsFunc(value, func(r rune) bool {
		return r < 32 && r != 9 // Allow tab but block other control chars
	}) {
		return fmt.Errorf("contains control characters")
	}
	
	// Additional validation: ensure reasonable length (git config values should be reasonable)
	if len(value) > 256 {
		return fmt.Errorf("value too long (max 256 characters)")
	}
	
	// Validate email format if it looks like an email
	if strings.Contains(value, "@") {
		emailRegex := regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)
		if !emailRegex.MatchString(value) {
			return fmt.Errorf("invalid email format")
		}
	}
	
	return nil
}